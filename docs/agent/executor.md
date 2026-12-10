# Module: `internal/agent/executor` — verified execution of remote code

## Why this module exists

The whole product is "run this code on that machine, remotely". That sentence
contains the two scariest failure modes in the domain: executing something the
server didn't actually send (supply-chain/MITM), and losing control of a
started process (orphaned children, runaway installs). This module is the
single choke point where code becomes a process on an endpoint, engineered so
that *verification precedes contact with disk* and *every process dies with
its job*.

## What it is

`Runner.ExecuteScript` (OS-neutral pipeline in `executor.go`) +
`RunIsolatedCommand` per platform (`executor_windows.go` /
`executor_unix.go`). `internal/agent/client` hands it a verified-transport
`ScriptJobPayload`; it returns exit code / timeout / error and streams output
chunks as they happen.

## The pipeline (in strict order)

1. **Cryptographic gate**: `pki.VerifyScript(pinnedKey, shell, body, sig)` —
   Ed25519 over `shell\nbody` against the key pinned at enrollment
   (`docs/agent/config`). A bad signature means **nothing was written to disk
   and no process spawned**. This is the answer to "the server is compromised
   or impersonated".
2. **Staging**: the script goes into a fresh `MkdirTemp` dir
   (`rmm-script-*`), mode 0755 file, `defer RemoveAll` — never `os.TempDir()`
   shared with other software, and never left behind.
3. **Shell normalization** (`formatScriptFile`): PowerShell gets **UTF-8 BOM +
   CRLF** (Windows PowerShell 5.1 misdetects BOM-less UTF-8 — silent mojibake
   otherwise); `cmd` gets `@echo off` + CRLF; `sh` gets LF.
4. **Invocation** (`resolveShellInvocation`): `pwsh` → PATH, then
   `Program Files\PowerShell\7*`, then the newest WindowsApps install;
   `powershell` → System32 v1.0; both with
   `-NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -File …`.
   `cmd` → `/d /c`. Unix: `bash`/`sh`/`pwsh`.
5. **Isolated run** with per-job `Env` (this is where `RMM_JIT_PASS`,
   `RMM_LAPS_PASS` etc. from `docs/server/ad`/`localusers` arrive — job
   env, never script text) and a **timeout** (payload's, else 5 min).
6. Result classified into exit code + `timedOut` + error for the client's
   `job.result`.

## Windows isolation mechanics

```mermaid
flowchart TD
    A["CreateJobObject<br/>KILL_ON_CLOSE"] --> B["CreatePipe pair(s)<br/>(write ends inheritable,<br/>read ends NOT)"]
    B --> C["CreateProcess<br/>CREATE_SUSPENDED + NO_WINDOW"]
    C --> D["AssignProcessToJobObject"]
    D --> E["ResumeThread"]
    E --> F{"ctx done first?"}
    F -->|yes| G["CloseHandle(job)<br/>→ kernel kills entire tree"]
    F -->|no| H["GetExitCodeProcess"]
```

Details that matter:

- **CREATE_SUSPENDED → assign → resume**: the child can never execute a
  single instruction outside the Job Object, so *its* children are
  job-contained too — a timeout kills PowerShell **and** anything it spawned
  (msiexec, child cmd's…). The Unix twin is `Setpgid` +
  `Kill(-pgid, SIGKILL)`.
- **`spawnMu`**: pipe creation + CreateProcess are serialized globally —
  Windows inheritable handles leak into *every* concurrent CreateProcess, so
  two jobs spawning in parallel could hand each other's pipe ends. Boring
  mutex, real bug class.
- **Hidden window station flags** (`CREATE_NO_WINDOW`, `SW_HIDE`): no console
  windows flashing on the user's screen from a service.
- **`run_as: active_user`** (`spawnAsActiveUser`): find the active user
  session via `WTSEnumerateSessionsW` → `WTSQueryUserToken` →
  `DuplicateTokenEx` → `CreateProcessAsUser` on `winsta0\default`, with
  **`CreateEnvironmentBlock`** so the script sees the *user's* real
  environment (HKCU runs!). Staging moves to
  `%ProgramData%\RMMAgent\work` + `icacls … *S-1-5-32-545:(OI)(CI)(RX)`
  (Builtin-Users read) because a SYSTEM temp dir is invisible to the user
  token. MSIX `WindowsApps` exe paths get remapped to the user's
  `LOCALAPPDATA\Microsoft\WindowsApps` alias. If the agent is *itself*
  running in that session (dev mode), it degrades to a plain CreateProcess.
- **`buildCmdLine`** special-cases `msiexec` public properties
  (`KEY=value`) into MSI's own `KEY="value"` quoting (else msiexec error
  1639 on spaced values) — everything else goes through `syscall.EscapeArg`.
- **`buildUnicodeEnvBlock`**: job env overrides base env case-insensitively,
  encoded as the double-null-terminated Unicode block `CREATE_UNICODE_ENVIRONMENT`
  expects.

## Gotchas & notes

- `ExecutionPolicy Bypass` is safe *here* only because the script is
  signature-verified and file-staged; it bypasses machine policy which would
  otherwise block enterprise-hardened endpoints.
- Output is **not** captured to disk — chunks stream straight to the WS
  (4 KiB reads; the hub caps stored logs — `docs/server/hub`).
- Timeout kills the tree *ungracefully* (SIGKILL/job-close): scripts that
  need cleanup must handle their own cancellation — cancellation from
  `job.cancel` is the same kill path via context.
- `run_as` default is `system` (LocalSystem service → SYSTEM scripts);
  HKCU-targeted policies must use `active_user`, and fail honestly if nobody
  is logged in (`no active logged-in Windows user session found`).
- Unix path exists for dev/parity; `run_as active_user` is Windows-only.

## See also

`docs/shared/pki` (VerifyScript canonical form + enrollment pinning),
`docs/agent/client` (job pipeline around this), `docs/agent/installer`
(reuses the same isolated-spawn machinery), `docs/server/api` (script job
creation + secret env injection).
