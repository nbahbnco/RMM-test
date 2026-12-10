# Module: `internal/agent/updater` — signed A/B self-update with rollback

## Why this module exists

An RMM that can update endpoints but not *itself* eventually loses its
fleet to version drift. Self-update is the most dangerous operation an agent
can perform: done badly, one bad binary permanently bricks every endpoint
(it can't fetch a fix if it can't run). This module is built so that
**the update mechanism assumes nothing**: the new binary is cryptographically
proven before download, the swap happens from *outside* the process being
replaced, and "success" means the new build *re-connected over mTLS* —
anything less auto-rolls-back.

## What it is

Two cooperating halves + a supervision layer:

- `updater.go` — the in-agent half (`StageAndTriggerUpdate`,
  `RecordHealthy`/`ReadHealthy`).
- `updater_windows.go` — the detached-half (`ApplyUpdate`) + watchdog.
- `updater_other.go` — Unix: staging refuses ("Windows endpoints"),
  watchdog functions are no-ops.

## Trust chain before any swap

1. Platform match: job's OS/arch must equal the host's.
2. Same-version no-op (unless `Force`) → `already_installed`.
3. **`pki.VerifyAgentRelease`**: Ed25519 signature over the release manifest
   (version|os|arch|sha256) against the *pinned enrollment key* — the binary
   itself is never trusted from filename or URL.
4. Download from SeaweedFS (presigned URL) to
   `rmm-agent.exe.slot_b` via `.part` + rename, and **SHA-256 must equal the
   signed manifest's hash**. (Two independent proofs: the manifest is signed,
   the artifact matches the manifest.)

## The A/B swap

```mermaid
sequenceDiagram
    participant A as RMMAgent service (vOld)
    participant H as rmm-updater.exe (detached)
    participant SCM as Windows SCM
    A->>A: verify sig + SHA-256, stage slot_b
    A->>H: copy of slot_b, spawned DETACHED + BREAKAWAY
    A->>A: sends job.result, exits with service stop
    H->>H: sleep 2 s (let job.result leave)
    H->>SCM: Stop RMMAgent (wait ≤25 s)
    H->>H: copy active exe → slot_a (rollback backup)
    H->>H: copy slot_b → active exe (15 retries × 500 ms)
    H->>SCM: Start RMMAgent
    loop ≤45 s, every 1.5 s
        H->>H: read healthy.json == vNew & fresh? service still running?
    end
    alt healthy
        H->>H: remove slot_b, exit (updater.log)
    else timeout / service died
        H->>SCM: stop, restore slot_a (10 retries), start — rolled back
    end
```

Key design decisions:

- **The updater is the new binary itself** (`rmm-agent.exe.slot_b` copied to
  `staging\rmm-updater.exe`, re-invoked as `apply-update …`): no separate
  helper to ship or trust, and the swap happens by a process that is *not*
  the file being overwritten. Spawned with `DETACHED_PROCESS +
  CREATE_BREAKAWAY_FROM_JOB` (graceful fallback if breakaway is denied) so
  the dying service can't take it down.
- **Health = `healthy.json`**: the agent writes this marker (atomic
  tmp+rename) on **mTLS connect** and every **successful heartbeat**, with
  `{version, pid, updated_at}`. The helper only accepts a marker whose
  version matches *and* whose timestamp is after the swap — "process started"
  is never enough; "re-connected to the control plane" is.
- **Rollback is automatic and bounded**: 45 s window, service-died shortcut,
  then restore slot A (with retries for AV/file locks) and restart. Worst
  case an endpoint flap-reverts, it never stays bricked.
- Everything the helper does is logged to `<state>\updater.log` (the detached
  process has no WS to talk on).

## The supervision layer (why the agent stays alive)

`EnsureWatchdog()` (run on every successful connect, so it survives image
rebuilds and config resets):

1. SCM **recovery actions** — restart at 5/15/30 s, 24 h reset, *including
   non-crash failures*.
2. `schtasks` task **`RMMAgentWatchdog`** — every **5 min**, SYSTEM, highest
   privilege, runs `rmm-agent watchdog --dir …`.

`RunWatchdogCheck()` (the task's body) is deliberately paranoid:

| Condition | Action |
|---|---|
| service `StartDisabled` | leave alone (admin intent respected) |
| active binary missing, `slot_a` exists | restore slot A (corruption/virus-kill recovery) |
| service stopped | start it |
| running but `healthy.json` **> 20 min stale** | restart (a wedged/deadlocked process that's "Running" per SCM) |

The healthy-marker is thus load-bearing twice: update confirmation *and*
hang detection.

## Gotchas & notes

- Slots live next to the active exe (`rmm-agent.exe.slot_a/.slot_b`), helper
  in `<state>\staging` — all 0755/0600 owned by SYSTEM.
- The agent *wins* its update race by answering the `agent_update` job
  **before** the helper stops it (hence the helper's 2 s grace).
- A rollback means the server still thinks the update job "succeeded" (the
  result was sent pre-swap) — fleet version truth comes from the next
  hello/heartbeat, not the job.
- `--force` re-flashes the same version; that's the repair path for a
  suspected-corrupt install.

## See also

`docs/shared/pki` (VerifyAgentRelease canonical form),
`docs/server/storage` (release artifact + presigned URLs),
`docs/agent/client` (the `agent_update` handler, `RecordHealthy` calls),
`docs/agent/service` (SCM primitives the helper reuses),
`docs/shared/entrypoints` (`apply-update`/`watchdog` subcommands).
