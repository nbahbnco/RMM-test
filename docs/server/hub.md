# Module: `internal/server/hub` — The Agent Gateway & Desired-State Engine

**Location:** `internal/server/hub/` — `hub.go`, `live.go`, `monitor.go`, `jit_ad.go`,
`local_users.go`, `ad_mgmt.go`

## Why this module exists

The hub is the beating heart of the control plane. It owns every live agent WebSocket
connection and is the single place where the server *pushes*. Two jobs define it:

1. **Connection broker** — accept mTLS agent sessions, track who's online, route server
   commands down and agent reports up, and bridge live technician interactions
   (terminal, backstage) onto the agent channel.
2. **Desired-state reconciler** — the offline-resilient engine that makes "assign it,
   it eventually happens" true for packages, Windows Updates, registry policies, agent
   updates, and JIT/LAPS lifecycles.

## Connection lifecycle (`hub.go`)

- **`ServeAgentWS`** (mounted at `:8443 /agent/ws`) — first line of defense is raw TLS:
  no `VerifiedChains` → 401. The agent's identity is taken from the client cert's
  **CN (= agentID)** and cross-checked against the `agents` table. A stolen token can't
  connect; you need the issued private key.
- **`register`** supersedes any previous connection for the same agent (a second
  endpoint reusing an identity gets the *old* socket killed) and runs disconnect
  recovery on the superseded session.
- **`unregister`** (only for the current connection object — races are safe) marks
  Valkey presence offline, tears down live sessions, and calls
  `HandleAgentDisconnect*Deployments` which flips that agent's `in_progress`
  deployment rows back to `pending` so work isn't stranded on a dead link.
- **On every inbound message** presence TTL (90 s) is refreshed — no separate ping
  protocol needed.
- **On connect** a goroutine clears all four retry-backoff timers, flushes queued plain
  jobs (`ListQueuedJobsForAgent` → `DispatchJob`), and runs the four stateful
  reconcilers for that agent.

## The reconciler: how "offline-resilient" actually works

`StartReconciler` does two things at boot: recovers stale `in_progress` rows globally
(what if the *server* restarted mid-deployment?) and starts a **3-second tick loop**
that, for each *connected* agent with due work, dispatches **one next attempt**:

```
for each due-and-online agent:
  NextEligibleXDeploymentForAgent   ← oldest pending, attempts < 3
  StartXAttemptTx                   ← one transaction: attempts++ AND insert job row
                                        (compare-and-set on expected attempts value)
  DispatchJob                       ← push over WS; on failure RevertUnstartedAttempt
```

Key properties:

- **Serialized** by a single `reconcileMu` — deliberately coarse: one install attempt in
  flight per reconciliation avoids `msiexec 1618` collisions and thundering herds.
- **Attempt accounting is transactional** (`Start…AttemptTx` + `Revert…`), so a crashed
  dispatch never burns an attempt.
- **Retry pacing:** failures set a backoff (`retry_after`); a fresh connection *clears*
  the backoff — an endpoint that just woke up should catch up immediately.
- **Chaining:** when a `job.result` arrives, the result handler records it on the
  deployment and immediately re-runs that agent's reconciler in a goroutine — so the
  next pending package starts without waiting for the next tick.

## Job dataflow through the hub

- **`DispatchJob`** — hot path: connected → `hydrateDispatch` → send; offline → no-op,
  the job row just stays `queued` in PostgreSQL until reconnect-flush.
- **`hydrateDispatch`** — a subtle but crucial step: the stored `jobs.payload` never
  contains presigned URLs; they're stamped *at send time* (GET for the artifact, PUT for
  the failure log, 45 min TTL). A job queued for a week offline still gets fresh URLs
  the moment it's delivered.
- **`MsgJobOutput`** — chunks are appended to an in-memory `jobBuffers` (capped at
  512 KiB/stream — what will be persisted to PostgreSQL) *and* published to Valkey for
  live SSE, **unless** the job is registered in `secretJobs` (see secret hygiene below).
- **`MsgJobResult`** — the funnel: pop buffers, redact any intercepted secret from
  stdout, `CompleteJob`, then fan out to domain recorders (`RecordDeploymentAttemptResult`,
  WinUpdate/Registry/AgentUpdate recorders, alert remediation outcome, JIT/LAPS/AD-mgmt
  outcome hooks), publish `done` to Valkey, write audit rows, and chain the next attempt.
- **`CancelJob`** — pushes `job.cancel`; the agent kills the whole Windows Job Object.

## Secret hygiene (a hub-wide pattern)

Several features must extract plaintext secrets from *job stdout* (JIT AD passwords,
local LAPS rotations, BitLocker recovery keys). The hub's protocol for that:

1. Job is marked `secretJobs` → its live chunks are **never published to Valkey** and
   never shown in the SSE drawer.
2. On completion, `interceptADBitLockerSecret`-style parsers extract the secret line,
   **redact stdout before PostgreSQL persistence**, and park the secret in a
   short-lived Valkey key for one-time reveal/burn by the API.
3. Secrets sent *to* agents (`RMM_LAPS_PASS`, JIT `RMM_JIT_PASS`) ride in the live job
   message's env only — the persisted `jobs.payload` stores keys, not values.

## Live troubleshooting bridge (`live.go`)

- **`CallBackstage`** — synchronous-feeling RPC over the async socket: send
  `backstage.req` with a request ID, register `pendingBackstage`, await the matching
  `backstage.resp` on a context-with-timeout. Used by `api/live.go` for Task
  Manager / Services / File Browser REST endpoints.
- **`OpenTerminal`** — creates a `TermSession{agentID, sessionID}` registered in
  `termSessions`; browser WS keystrokes → `term.input`, agent `term.output` → the
  session's channel → browser. `cleanupLiveForAgent` on any disconnect kills terminal
  sessions and pending backstage calls, so no orphans survive a dropped agent.

## Monitoring engine (`monitor.go`)

Evaluates rules synchronously-asynchronously on each report:

- **`EvaluateTelemetryMonitors`** (every 30 s `agent.telemetry`) and
  **`EvaluateInventoryMonitors`** (each inventory report: Defender/BitLocker/disk
  posture). `ruleAppliesToAgent` implements rule scoping (global / org / group / org
  group / agent), `compareNumeric` handles threshold operators, `matchEventRule`
  matches event-log rules by source/ID.
- **`handleBreach`** — cooldown-aware: an open alert for the same rule+agent is
  *updated* rather than duplicated; new breaches open alerts and fire remediation when
  due; telemetry returning to healthy **auto-resolves** open alerts.
- **`ExecuteRemediation`** — three remediation kinds: SCM `restart_service`,
  **Ed25519-signed** remediation script (`dispatchSignedRemediationScript` — remediations
  obey the same signature gate as human scripts), or a stateful Phase 1B package
  deployment. The linked job ID is recorded on the alert so its outcome flows back via
  `RecordAlertRemediationJobResult`.

## AD/JIT/LAPS housekeeping (`jit_ad.go`, `local_users.go`, `ad_mgmt.go`)

These files extend the reconciler loop and result funnel with governance lifecycles:
expired JIT AD sessions get automatic signed revocation jobs on their tenant's DC
connector (passwords burned from Valkey immediately); due Local LAPS rotations are
dispatched with freshly generated passwords sealed via AES-256-GCM in
`agent_local_laps.pending_password_enc` and injected only via the `RMM_LAPS_PASS` env;
`DispatchSignedScript` is the reusable "run this signed PowerShell on agent X" primitive
everything AD/BitLocker-related rides on; `raiseTier0DriftAudit` flags privileged-group
changes discovered by AD directory syncs.

## Gotchas & notes

- The hub is **per-process state** (`conns` map): scaling to multiple server nodes would
  need a pub/sub relay for dispatch; today one node owns all sockets.
- `InsecureSkipVerify` on `websocket.Accept` is about the *browser-style* Origin
  handshake check — acceptable here because callers are Go agents authenticated at the
  TLS layer, not browsers.
- In-memory output buffers and pending backstage calls die with the process; that's why
  PostgreSQL completion, not buffer state, is the durable record.
