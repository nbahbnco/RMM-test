# Module: `internal/agent/client` — enrollment + the persistent mTLS session

## Why this module exists

This is the agent's heart: the thing that converts "a signed job arrived for
agent `a1b2…`" into "a PowerShell process ran as SYSTEM and its output is
streaming back", and the thing that keeps the server's view of the endpoint
alive when nothing is happening. One place owns the connection lifecycle,
the message switch, and the job-execution state machine, so every other
agent package (`executor`, `installer`, `inventory`, `terminal`, `updater`,
`backstage`, `winreg`, `winupdate`) stays a pure capability with no notion
of the wire.

## What it is

Two responsibilities:

1. `Enroll(...)` — the one-time bootstrap (CLI `enroll` subcommand).
2. `Agent` — the long-running session (`run` / the Windows service).

## Enrollment (`Enroll`)

```mermaid
sequenceDiagram
    participant A as rmm-agent enroll
    participant S as server :8443
    A->>S: GET /api/v1/ca.pem (bootstrap TLS, InsecureSkipVerify)
    S-->>A: CA PEM  → pinned into local trust from here on
    A->>A: ECDSA P-256 keypair + CSR (CN=hostname) generated locally
    A->>S: POST /api/v1/enroll {token, CSR, hello facts} over CA-pinned TLS 1.3
    S-->>A: agent_id, org_id, ws URL, client cert, signing pubkey
    A->>A: config.SaveState → state.json + agent.crt/key + ca.crt (0600)
```

Design points:

- **TOFU bootstrap**: the CA fetch is deliberately `InsecureSkipVerify` +
  TLS ≥1.3 — the *token* is the real authentication; everything after the
  first response is CA-pinned (a MITM on the enroll call yields only a
  fake CA the operator would notice, and jobs are signed anyway).
- The **private key never leaves the machine** (CSR in, cert out).
- The response's `ScriptSignPubKeyHex` is pinned into `state.json` — from
  now on every job must carry a valid Ed25519 signature by that key (the
  runner verifies before exec; see `docs/agent/executor`).
- `sysinfo.CollectHello()` facts ride along so the server row is born
  populated (hostname, OS, RustDesk ID).

## The session (`Run` → `connectAndServe`)

`Run` is only a supervisor: dial → serve → on error, exponential backoff
1 s doubling to **15 s cap**, reset to 1 s once a connection has survived
**30 s** (so a flapping network doesn't pin the agent at 15 s waits, and a
healthy fleet doesn't stampede the server on restart).

Per connection:

1. mTLS WSS dial (`coder/websocket`, 15 s dial timeout, **16 MiB read
   limit**, TLS 1.3 + pinned CA + client cert from `config.Paths`).
2. Send `agent.hello` immediately; record updater "healthy" marker and
   re-assert the watchdog task (see `docs/agent/updater`).
3. Spawn per-session loops, all bound to one `sessCtx` that dies with the
   connection:
   - **heartbeat** every **25 s** (server presence TTL is 90 s — 3×
     headroom); a successful beat also records updater health.
   - **telemetry** at +4 s then every **30 s** (CPU/RAM/disk samples +
     critical Event Log; `docs/agent/inventory`).
   - **asset inventory** at +8 s then every **6 h** (skip if last scan
     < 4 h old; `TryLock` so overlaps never queue).
   - **Windows Update compliance** at +12 s then every **6 h**, same
     staleness rule, only when `winupdate.IsSupported()`.
4. `sendMsg` serializes all writes behind one mutex — every sender (job
   chunks, terminal output, heartbeats) shares it, so the WS writer is never
   concurrently used.

## The message switch (server → agent)

| Envelope | Handling |
|---|---|
| `job.dispatch` | `go executeJob(...)` (concurrency allowed, per-kind mutexes serialize the dangerous kinds) |
| `job.cancel` | `cancelJob(jobID)` → cancels the in-flight job's context |
| `backstage.request` | `backstage.HandleRequest` with 30 s timeout → `backstage.response` |
| `term.open/input/resize/close` | `terminal.Manager` per-session PTY ops (`docs/agent/terminal`) |

Unknown/garbage frames are ignored (forward-compat: newer servers don't
brick older agents).

## Job execution state machine (`executeJob`)

Per job: **TTL gate** (`expires_at` passed before execution → report
`failed: job TTL expired` rather than running stale orders) → register a
canceller in `inFlight` → send `job.ack` → stream `job.output` chunks
(seq-numbered) → send `job.result` with a status from
`succeeded | failed | timed_out`.

| Kind | Executor | Serialization |
|---|---|---|
| `script` | `executor.Runner.ExecuteScript` (signature-verified) | none — scripts may overlap |
| `app_deploy` | `installer.Deploy` (incl. `already_installed`, `reboot_required`) | none |
| `win_update` | `winupdate.Execute` | `wuaMu` — one WU operation at a time, machine-wide |
| `registry_apply` | `winreg.Execute` | `regMu` — registry policies never interleave |
| `inventory_scan` | `inventory.ExecuteScanJob` | `invMu`, shared with the periodic loop |
| `agent_update` | `updater.StageAndTriggerUpdate` (verifies signature w/ pinned key) | self-terminating (supervisor handoff) |

The **shared mutexes between periodic loops and dispatch jobs** are the
subtle part: a manual "scan now" from the console and the 6-hour timer
cannot both be running, and a fresh scan result (also reported eagerly as
`*.report`) resets the staleness clock so the timer won't redo it.

## Gotchas & notes

- Jobs live on `parentCtx` (process), not `sessCtx` — **a WS drop does not
  kill a running script**; its result is simply lost when it finishes
  (server times it out / redelivers per `docs/server/hub`). Deliberate:
  installs shouldn't die with a network blip.
- `job.cancel` only reaches jobs in `inFlight`; cancelled-after-finished is
  a no-op.
- Terminal sessions, by contrast, are bound to `sessCtx` — drop the socket
  and the PTY dies. Interactive sessions should not orphan.
- `res.AlreadyInstalled` / `RebootRequired` / `InstalledCount` are how
  idempotency and compliance reach the DB without parsing stdout.

## See also

`docs/shared/protocol` (envelope + payload shapes), `docs/shared/pki`
(signature + cert semantics), `docs/agent/executor`, `docs/agent/config`,
`docs/server/hub` (the server side of this conversation).
