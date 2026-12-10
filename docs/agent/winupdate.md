# Module: `internal/agent/winupdate` — Windows Update scanning & patching

## Why this module exists

Patch compliance is the #1 security metric an SMB lacks tooling for.
Windows' own update API (WUA) is a legacy **COM** interface — no Go binding,
awkward from a service, and its "install everything" default is dangerous.
This module embeds a carefully-written PowerShell runner (the one sane WUA
client) and drives it with a JSON contract, turning WUA into a structured,
filtered, auditable scan/install service with compliance reports — no
agent-side COM interop, no third-party patch engine.

## What it is

- `Execute(ctx, jobID, WinUpdateJobPayload)` — `action: scan | install`
  (default scan; timeouts default **5 min** scan / **45 min** install).
- `BackgroundScan()` — the read-only scan the client's 6-hour compliance
  loop calls (`docs/agent/client`).
- `IsSupported()` — true only on Windows; the client skips the periodic
  loop where false (`winupdate_other.go` refuses jobs).
- Serialized fleet-of-one by the client's `wuaMu`: WUA itself only runs one
  searcher/installer usefully at a time, and an install must never overlap
  a scan from the timer.

## The Go ↔ PowerShell contract

```mermaid
flowchart LR
    A["Go: Execute"] -->|"config.json<br/>(the job payload)"| B["wua_runner.ps1<br/>via RunIsolatedCommand<br/>(job-object kill-tree)"]
    B -->|"stdout [wua] lines"| A2["job.output stream"]
    B -->|"report.json"| C["Go: parse → WinUpdateReportPayload"]
    C --> D["MsgAgentWinUpdateReport → hub"]
```

Go stages `config.json` + `wua_runner.ps1` (UTF-8 BOM for PS 5.1) under
`%ProgramData%\RMMAgent\staging\rmm-wua-*`, runs it as SYSTEM with
`-ExecutionPolicy Bypass` through the **same isolated-command path as
scripts** (`docs/agent/executor`), then reads `report.json` (BOM-stripped).
A timeout kills the whole tree — a hung WUA call can't leak a PowerShell
forever. (Notably, the runner script is *agent-baked*, not server-sent — it
is trusted code, not a job payload.)

## Scan semantics (what "pending" means here)

- WUA search `IsInstalled=0 and IsHidden=0` (plus `Type='Software'` unless
  `include_drivers`/`include_optional`/a driver category was asked for).
- Each update normalized: **KB IDs** (from `KBArticleIDs`, regex-extracted
  from title as fallback), categories mapped via **language-independent
  Microsoft CategoryID GUIDs** → canonical English names (a Spanish-language
  Windows still reports "Security Updates"), MSRC severity, driver flag,
  reboot behavior, download size, publish date (epoch-zero dates nulled).
- Report also carries: pending/security/critical/driver **counts**, WUA
  history (last 40 queried, ≤25 kept), `last_install_at`, **`au_options`**
  summary read from `HKLM\...\WindowsUpdate\AU` (`NoAutoUpdate=1` → "GPO:
  Automatic Updates Disabled (RMM Managed)" — i.e. "you're the patch
  manager now"), and `wu_service_status`. `wuauserv` **Disabled** is a hard
  error rather than a fake "0 pending".
- **Reboot state** is the union of three sources: `Microsoft.Update.SystemInfo`,
  CBS `RebootPending` key, AU `RebootRequired` key — with `pending_reasons`
  naming which fired, because any single one lies alone.

## Install semantics (the safety valves)

Selection modes, in order: `exclude_kb_ids` always win; **explicit mode**
(when `update_ids`/`kb_ids` given) installs *only* those; otherwise category
tokens (`security|critical|definition|rollup|drivers|updates|all`, with
Spanish regexes) + `severities` filters + `include_optional` controlling
`BrowseOnly` updates. Then universally:

- **`CanRequestUserInput` updates are skipped** — headless automation must
  never hang on a UI prompt.
- EULAs are auto-accepted (`AcceptEula()`) — the operator's console action
  *is* the acceptance.
- Download phase → install phase, per-update `ResultCode` mapped
  (Succeeded/SucceededWithErrors = installed), per-update HResults in the
  report.
- Exit code is **0 unless nothing succeeded and something failed (2)** — a
  partial success stays "succeeded" with `failed_count` telling the truth,
  so a fleet job doesn't turn red because 1 of 30 KBs failed.
- `AlreadyUpToDate` when install matched 0 pending with clean exit.
- `auto_reboot` (+pending reboot, exit 0): `shutdown /r /t <delay>`
  (default 60 s) with a named comment — a scheduled reboot, not an instant
  surprise.
- Post-install the runner **re-scans** so the report reflects the new truth.

## Gotchas & notes

- Server-side storage keeps this report per-agent (patch dashboards); the
  periodic 6 h scan + post-install refresh keeps it current without console
  polls.
- The runner is *not* signature-checked because it never crosses the wire —
  if you're auditing "what can execute as SYSTEM", it's baked into the
  (also signed, see `docs/agent/updater`) agent binary.
- WUA searchers are slow and stateful; that's why both the 240 s background
  budget and the 6 h/4 h staleness dance exist in the client loop.

## See also

`docs/agent/client` (wuaMu + periodic loop + eager report-on-job),
`docs/agent/executor` (isolated process machinery), `docs/server/api`
(win_update job creation), `docs/shared/protocol`
(`WinUpdateJobPayload`/`WinUpdateReportPayload`).
