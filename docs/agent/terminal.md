# Module: `internal/agent/terminal` — interactive remote shell (ConPTY)

## Why this module exists

Scripts are batch; sometimes an admin needs to *be* at the machine — type
`ipconfig`, watch `Get-Process` update live, resize the window. This module
gives the web console a real interactive shell on the endpoint without any
invented terminal protocol: it bridges a genuine Windows **ConPTY**
(pseudoconsole) to the WebSocket byte streams, so the browser xterm.js
terminal renders the same VT output it would render locally.

## What it is

OS-neutral `Manager` (session registry + lifecycle) + `startPlatformPTY`
per OS. On Windows: raw kernel32 ConPTY via `x/sys/windows` (no cgo). The
client owns the wire: `term.open → Manager.Open`, `term.input →
WriteBase64`, `term.resize → Resize`, `term.close → Close`, and forwards
`onOutput`/`onClosed` back as `term.output`/`term.closed` base64 frames
(`docs/agent/client`).

## The ConPTY pipeline (`terminal_windows.go`)

```mermaid
flowchart LR
    WS["WebSocket<br/>term.input (b64)"] --> IW["inWrite pipe →"]
    IW --> CONPTY["ConPTY<br/>(CreatePseudoConsole)"]
    CONPTY --> OR["outRead pipe ←"]
    OR --> RD["reader goroutine<br/>8 KiB chunks"] --> OUT["term.output (b64)"]
    CONPTY --- P["shell process<br/>powershell/cmd/pwsh<br/>C:\\ workdir, SYSTEM"]
    P --> WT["waiter goroutine<br/>WaitForSingleObject"] --> CL["term.closed<br/>(exit code)"]
```

Steps worth knowing:

1. Two anonymous pipes → `CreatePseudoConsole(cols, rows, in, out)`;
   **immediately closing the agent's copies** of the ConPTY-side ends so EOF
   propagates when the console dies (a classic handle-leak trap).
2. The shell is launched with `EXTENDED_STARTUPINFO_PRESENT` +
   `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE` — and the Win32 quirk this code
   notes the hard way: the attribute takes the **HPCON value directly**, not
   `&hPC`.
3. Reader goroutine pumps raw VT output to the wire (no interpretation —
   terminal emulators want the escape codes, not text).
4. Waiter goroutine: process exit → `GetExitCodeProcess` → `Close()` →
   `onClosed(code)`; close is `sync.Once`-guarded and idempotent everywhere
   (manager Close, connection death, process exit — any order).
5. `packCoord` clamps to 20–400 × 5–160: ConPTY asserts aggressively on
   silly sizes; better to clamp than to crash the session.
6. `CreatePseudoConsole` is probed (`Find()`) first: honest "ConPTY
   unavailable on this Windows build" (pre-1809) instead of a DLL-load
   panic.

The shells are the same set as executor's (`powershell` default,
`cmd`, `pwsh` discovery chain) run **as SYSTEM** from `C:\` — the service
context is the whole point of remote support here.

## Manager guarantees

- Re-`Open` with an existing `session_id` **replaces** the old session
  (close-then-start) rather than erroring.
- `CloseAll()` runs when the WS session tears down — shells never orphan
  across reconnects (contrast with jobs, which deliberately survive;
  `docs/agent/client`).
- Unknown session IDs on input/resize are no-ops/errors, never panics —
  terminal traffic races close frames by nature.
- Defaults 120×34 when the console doesn't say yet.

## Gotchas & notes

- **Security posture**: terminal bytes are un-audited streaming (only
  session open/close + exit land in DB — see `docs/server/hub`); whoever
  holds the console session effectively holds a SYSTEM shell, which is why
  the RBAC gate lives server-side (`docs/server/api`).
- Output backpressure: if the WS write blocks, the reader goroutine blocks
  on `onOutput` (client's `sendMsg` 15 s timeout), then output stalls —
  deliberate: dropping terminal bytes corrupts what xterm.js renders; a
  stalled pane is honest, and a dead socket kills the session via `sessCtx`.
- Unix builds (`terminal_other.go`) are honestly degraded: `/bin/bash`
  (or `sh`) over **plain pipes** — no PTY, `Resize` is a no-op, output is
  merged stdout+stderr. Fine for dev; the ConPTY path is the product.

## See also

`docs/agent/client` (term.* envelope switch), `docs/server/hub` (console
WS relay + session lifecycle), `docs/shared/protocol` (term payloads).
