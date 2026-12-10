# Module: `internal/agent/backstage` — live troubleshooting actions (request/response)

## Why this module exists

Half of endpoint support isn't scripts — it's a human poking: "what's eating
memory right now?", "restart that service and watch", "grab that log file",
"drop a config file in". Doing that via job dispatch would pollute the job
history with 200 micro-operations and add queue latency to every click.
`backstage` answers **transient, interactive** actions over the same mTLS
WebSocket with plain request/response frames — running as the SYSTEM service,
*behind* the logged-in user's desktop (hence the name), never disturbing the
person using the machine.

## What it is

One entry point — `HandleRequest(ctx, BackstageRequest) BackstageResponse` —
dispatched by the client with a **30 s context** per request
(`docs/agent/client`). No sessions, no state, no DB: every action answers
itself, and errors come back as `resp.Error` strings, never exceptions.
Windows mechanisms are native Win32 (`backstage_windows.go`);
`backstage_other.go` gives reduced Unix parity.

## The action menu

| Group | Actions |
|---|---|
| Processes | `process_list`, `process_kill` |
| Services | `service_list`, `service_action` (`start`/`stop`/`restart`) |
| Filesystem | `fs_list`, `fs_read`, `fs_write`, `fs_mkdir`, `fs_delete` |

## Process & service mechanics (Windows)

- **`process_list`**: `CreateToolhelp32Snapshot` for the process walk, then
  per-process (PID>4): PSAPI working set (MB), `QueryFullProcessImageName`
  (full exe path), and **the owning account** (token SID →
  `LookupAccount` → `DOMAIN\user`) + session ID. Sorted by memory desc —
  the list arrives ready for the console's "hungry processes first" table.
- **`process_kill`**: refuses `PID ≤ 4` (System/idle) and **its own PID** —
  an operator clicking the wrong row must not be able to decapitate the
  fleet's connection to that machine.
- **Services**: native SCM; start/stop/restart **wait for the target state**
  (300 ms polling, 15–20 s) so the console's spinner corresponds to reality;
  idempotent ("already running/stopped" is an OK message, not an error);
  and **refuses stop/restart of `RMMAgent` itself** — killing your own
  telemetry mid-session is the classic RMM footgun.

## Filesystem mechanics (OS-neutral `backstage.go`)

- `fs_list`: empty path → **drive roots** (with free/total space); entries
  get size/mtime/mode; dirs first, then case-insensitive alpha; `parent_path`
  computed for the breadcrumb bar.
- `fs_read`: cap **8 MiB** (`maxFileTransferBytes`), `LimitReader(limit+1)`
  to *detect* overflow and answer honestly with `truncated: true` + real
  `size_bytes`; base64 over the wire.
- `fs_write`: base64 in (hard 8 MiB reject), staged to `.rmm-upload-*`
  temp + atomic rename (Windows path: on rename-over-existing failure,
  remove-then-retry once), parent dirs auto-created.
- `fs_delete`: deliberately `os.Remove` (single file / empty dir), **not**
  `RemoveAll` — a stray click in the pane can't recursively eat a folder —
  and `isProtectedPath` refuses drive roots, `C:\Windows`, `System32`,
  `Program Files (x86)`, `C:\Users`, and both **RMMAgent install/state
  dirs** (self-preservation again).
- Paths are normalized/absolutized per-OS (`normalizePath`), and the file
  view is the *agent's* view: as SYSTEM it sees everything — which is
  exactly why this rides an authZ'd console session, not a public endpoint.

## Gotchas & notes

- **No job row, no queue, no signature**: backstage frames are live ops on
  an already-authenticated mTLS session; the server side (`docs/server/hub`
  relay + `docs/server/api` RBAC) decides *who* may poke, and the console
  audit trail logs at that layer — the agent trusts its own connection
  (established per `docs/agent/config`/`client`).
- The 30 s client-side timeout means slow actions (listing a huge dir) fail
  visibly rather than hanging the pane; retry patterns are the console's
  problem, not the agent's.
- 8 MiB is a *troubleshooting* cap (logs, configs, small binaries), chosen so
  base64 frames stay well under the 16 MiB WS read limit; bulk file moves
  belong in script jobs + presigned S3 (`docs/agent/installer` pattern).

## See also

`docs/shared/protocol` (`BackstageRequest`/`BackstageResponse`),
`docs/agent/client` (dispatch + timeout), `docs/server/hub` (console↔agent
relay), `docs/agent/terminal` (the interactive counterpart).
