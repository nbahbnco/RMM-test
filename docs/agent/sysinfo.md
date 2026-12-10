# Module: `internal/agent/sysinfo` — the "who am I" facts in Hello & heartbeats

## Why this module exists

The server's inventory tables (`agents`, heartbeat freshness, console
"logged-in user" badges, RustDesk deep links) are only as truthful as what
the endpoint reports. This module is the *only* place that reads OS identity
— hostname, edition, RAM, who's sitting at the console — and packs it into
the protocol's `hello`/`heartbeat` envelopes. Keeping it separate from the
client lets the platform-specific syscalls stay isolated behind one tiny
interface.

## What it is

Two exported functions, one per envelope:

- `CollectHello()` → `protocol.HelloPayload` — hostname, GOOS/GOARCH,
  `OSVersion`, `AgentVersion`, `CPUCount`, `TotalRAMMB`, `ActiveUser`,
  `RustDeskID`. Sent once per WSS connection.
- `CollectHeartbeat(uptimeSec)` → `protocol.HeartbeatPayload` — just
  uptime + (re-)`ActiveUser` + RustDeskID, sent periodically so "who's logged
  in" stays current between reconnects.

Everything platform-specific hides in one `platformDetails()` per-OS file.

## Windows mechanism (`sysinfo_windows.go`)

| Fact | How |
|---|---|
| OS version | `RtlGetVersion` (not the lying shim API) + `ProductName` from `HKLM\...\CurrentVersion` — with the **Windows 11 fix**: build ≥ 22000 rewrites "Windows 10" → "Windows 11", since Microsoft kept the old ProductName for compat |
| Total RAM | `kernel32!GlobalMemoryStatusEx` via `golang.org/x/sys/windows` (no WMI) |
| Active user | `WTSGetActiveConsoleSessionId` + `WTSQuerySessionInformationW` → `DOMAIN\Username` of the *physical console* session (empty if none) — this is who the remote-control PIN/terminal will interact with |
| RustDesk ID | if `C:\Program Files\RustDesk\rustdesk.exe` exists, run it with `--get-id` (3 s timeout); "" otherwise — powers the "Remote control" button without the server knowing anything about RustDesk installs |

Deliberately all `x/sys` + one subprocess: **no WMI/CIM**, which keeps the
agent CGO-free, fast to start, and immune to WMI repository rot.

## Unix stub (`sysinfo_unix.go`)

Reads `/etc/os-release` for the pretty name, `user.Current()` for the user,
and reports `totalRAM=0`, `rustdesk=""`. Honest "unknown" rather than fake
precision — the Linux path is dev/parity, not a supported endpoint yet.

## Gotchas & notes

- `ActiveUser` is session-scoped truth: a service running as LocalSystem
  cannot see *names* of console users it doesn't have rights for — WTS query
  runs fine from services, but RDP-shadowed sessions report the console
  session only (active console, not all sessions).
- RustDesk detection runs at **every heartbeat** (cheap `os.Stat` when
  absent; a 3 s-bounded `--get-id` when present). If a RustDesk binary hangs,
  the timeout protects the heartbeat loop.
- Heartbeat payload re-reads `platformDetails()` each beat — keep it cheap;
  any future per-beat fact added here costs a syscall cycle fleet-wide.

## See also

`docs/shared/protocol` (HelloPayload/HeartbeatPayload fields),
`docs/server/hub` (presence TTL + what the server does with these),
`docs/agent/client` (where the envelopes are sent),
`docs/server/api` (RustDesk JIT flow that consumes `RustDeskID`).
