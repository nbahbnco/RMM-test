# Module: `pkg/protocol` — The Agent ↔ Server Language

**Location:** `pkg/protocol/protocol.go` · **Used by:** every agent component and `internal/server/hub`

## Why this module exists

The control plane and every endpoint agent share one persistent, bidirectional,
mTLS-secured WebSocket connection. Both sides need to agree, byte-for-byte, on the shape
of every message they exchange. This module is that contract: it contains **only data
types and message-type constants** — no logic, no I/O. It is the single source of truth
for the wire format, imported unchanged by both `cmd/rmm-agent` and `cmd/rmm-server`,
which guarantees the two binaries can never drift apart.

Because the contract is one Go package, adding a new message kind means editing one
file; JSON field names, types, and constants stay synchronized automatically.

## The envelope

Every WebSocket frame is a JSON `Envelope`:

```json
{ "type": "job.dispatch", "timestamp": "...", "payload": { ...raw JSON... } }
```

`Payload` is `json.RawMessage`, so the hub can route an envelope by `type` without
deserializing the body, then hand the raw bytes to the right agent subsystem.

## Message catalog

**Agent → Server** (telemetry, results, replies):

| Type | Purpose |
| :--- | :--- |
| `agent.hello` | Sent the instant the mTLS WebSocket opens; re-declares hostname/OS/agent version/active user/RustDesk ID. Its receipt is what the self-updater counts as a "healthy" connection. |
| `agent.heartbeat` | Periodic keepalive carrying uptime + active user; server refreshes Valkey presence. |
| `agent.telemetry` | 30-second CPU/RAM/disk/`StoppedAutoServices`/`NewEvents` sample (Phase 2 monitoring). |
| `agent.inventory_report` | Full hardware/disks/security/software/services/events snapshot. |
| `agent.winupdate_report` | Windows Update posture report. |
| `job.ack` / `job.output` / `job.result` | Job accepted / streamed stdout-stderr chunk (with `Seq`) / final outcome. |
| `backstage.resp` | Reply to a live troubleshooting request (process list, file listing, etc.). |
| `term.output` / `term.closed` | ConPTY terminal keystroke-level output / session end. |

**Server → Agent** (commands):

| Type | Purpose |
| :--- | :--- |
| `server.welcome` | Acknowledges hello with the authoritative `agent_id`; queued jobs follow separately as `job.dispatch`. |
| `job.dispatch` / `job.cancel` | Push a job (one of six kinds below) or cancel a running one. |
| `backstage.req` | Synchronous-feeling request for Task Manager / Services / File Browser data. |
| `term.open` / `term.input` / `term.resize` / `term.close` | Drive a remote ConPTY shell session. |

## Job kinds — the payload dispatcher

`JobDispatch` is the central command object. Its `Kind` field selects which optional
payload is populated:

| `JobKind` | Payload | What it carries |
| :--- | :--- | :--- |
| `script` | `ScriptJobPayload` | shell, body, run-as context, env vars, timeout, **`SignatureHex`** (Ed25519). |
| `app_deploy` | `AppDeployJobPayload` | package metadata: download URL (presigned S3), SHA-256, installer type, silent args, detection rule, pinned-version flag, failure-log upload URL. |
| `win_update` | `WinUpdateJobPayload` | scan/install action, KB/category filters, auto-reboot policy. |
| `registry_apply` | `RegistryJobPayload` | ordered list of `RegistryOperation` (hive, key path, value type, WOW6432 flag…). |
| `inventory_scan` | `InventoryJobPayload` | which inventory sections to collect. |
| `agent_update` | `AgentUpdateJobPayload` | release version, download URL, SHA-256, **Ed25519 signature** for the A/B self-updater. |

Every dispatch has `JobID`, `IssuedAt`, `ExpiresAt` — the agent refuses expired jobs,
which prevents replay of stale commands after a long offline period.

## Other payload families worth knowing

- **Enrollment** (`EnrollRequest`/`EnrollResponse`): bootstrap token + CSR in; agent ID,
  issued client cert, CA cert, pinned script-signing public key, and WebSocket URL out.
- **Inventory types** (`HardwareInfo`, `DiskInventory`, `SecurityPosture`,
  `InstalledSoftware`, `ServiceInfo`, `EventLogEntry`): the normalized asset model that
  lands in the `agent_inventories` table. Note `HardwareInfo` includes AD fields
  (`IsDomainController`, `ADDomainDN`, `ADSiteName`) — that is how the server
  auto-discovers Domain Connectors for the AD/JIT feature.
- **Telemetry** (`TelemetryPayload`, `DiskTelemetry`): compact 30s samples designed to
  live in a Valkey ring buffer, not the relational DB.
- **Windows Update** (`WinUpdateItem`, `WinUpdateHistoryItem`, `WinUpdateReportPayload`):
  WUA COM results marshalled as JSON; drives `agent_update_states`.
- **Backstage** (`BackstageRequest`/`BackstageResponse`, `ProcessInfo`, `FileEntry`):
  one request type covers processes, services, and file browsing via an `Action`
  discriminator; file data is base64 in `DataBase64`.
- **Terminal** (`Term*Payload`): terminal bytes are base64-encoded so they survive the
  JSON envelope cleanly; a `SessionID` correlates multiplexed sessions.

## Design principles

1. **JSON over WebSocket, never protobuf** — trivially debuggable with `wscat`, zero codegen.
2. **Outbound-only** — every connection is initiated by the agent; no message ever
   requires the server to dial into a client network.
3. **Binary-safe-by-encoding** — all binary payloads (terminal bytes, file contents) are
   base64 strings, keeping the transport pure JSON.
4. **Security payloads travel inline** — signatures ride inside the job payloads they
   protect, so verification needs no extra round-trip.
