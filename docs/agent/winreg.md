# Module: `internal/agent/winreg` — native registry & ADMX policy application

## Why this module exists

The server-side ADMX pipeline (`docs/server/admx`) turns policy definitions
into concrete registry operations — but *applying* them on an endpoint has a
cluster of Windows-specific traps: 32/64-bit registry views, HKCU meaning
nothing to a Session-0 service, "successful" `reg.exe` runs that didn't
actually stick, and partial batch failures. Doing this natively (no
`reg.exe` text-munging) with per-operation verification is what makes
"policy applied" a fact rather than a hope.

## What it is

`winreg.Execute(ctx, RegistryJobPayload)` → `Outcome{ExitCode,
AppliedCount, FailedCount}`. Pure native `x/sys/windows/registry` calls on
Windows; Unix build refuses outright. Serialized agent-wide behind the
client's `regMu` (`docs/agent/client`) — two policy bundles never interleave.

## The operation batch

Each `RegistryOperation` from the server carries
`action | hive | key_path | value_name | value_type | value | wow6432 |
clear_key | source_label`. The module applies them **in order, per-op
error-collecting** (one bad value doesn't abandon the other 40 writes; any
failure → job-level exit code 1 with `failed=N` reported).

| Action | Semantics |
|---|---|
| `create_key` | CreateKey (idempotent); optional `ClearKey` wipes existing values first ("this key is now exactly ours") |
| `set_value` | `CreateKey` + typed setter: `REG_SZ`, `REG_EXPAND_SZ`, `REG_DWORD` (base-0 parse: `0x…`/octal work; signed fallback), `REG_QWORD`, `REG_MULTI_SZ` (array or line-split), `REG_BINARY` (hex with spaces/commas/colons/dashes tolerated) |
| `delete_value` | idempotent — `ErrNotExist` reports `[already absent]`, not an error |
| `delete_key` | recursive children-first delete, likewise idempotent |

Two honesty mechanisms stand out:

- **Read-back verification**: `REG_SZ` and `REG_DWORD` sets re-read the value
  and fail the op if it doesn't match (permissions/virtualization can make a
  "successful" write not stick) — only then does the log line say
  `[verified]`.
- **`source_label` + `emit`**: every line streams to the operator's live job
  output tagged with which policy/value the op came from — the audit trail
  for "why did this machine get this key".

## The two Windows gotchas this module exists to solve

**1. 32/64 views.** Every open passes `WOW64_64KEY` or `WOW64_32KEY` per
`op.Wow6432` — a 32-bit app's policy key under `SOFTWARE\OEM` would otherwise
silently land in (or read from) `WOW6432Node` depending on who compiled what.

**2. HKCU from a service.** The agent runs as SYSTEM in Session 0;
`HKEY_CURRENT_USER` there is *the service's own hive*, not any human's.
`resolveHiveAndPath` detects Session 0 and remaps `HKCU`/`HKU_ACTIVE` to
**`HKEY_USERS\<ActiveUserSID>`**, resolving the SID via:

1. `WTSEnumerateSessionsW` → active (non-0) session → `WTSQueryUserToken` →
   token SID — *and* the hive must actually be loaded under HKU;
2. fallback: first loaded `S-1-5-21-*` user hive (skipping `…_classes`).

Resolved once per job and cached; if nobody is logged in, HKCU ops fail
honestly rather than writing into SYSTEM's hive (where they'd "succeed"
and do nothing — the worst failure mode).

## Gotchas & notes

- No GPO semantics: this writes the *policy registry values* ADMX maps to
  (Admin Templates → `SOFTWARE\Policies\…`). Apps cache policy; some need
  restart/re-login to notice — the server side of ADMX notes cover intent.
- `clear_key` on `set_value` deletes *all* existing values in the key before
  writing — intended for list-style keys an admin wants owned wholesale.
- Deletions are the only destructive ops and both are idempotent — replaying
  a policy bundle is always safe.
- `key_path` normalization accepts `/` as `\` and trims leading/trailing
  separators (server-generated paths are already clean; this keeps hand-made
  custom ops working).

## See also

`docs/server/admx` (compiler that produces these operations),
`docs/server/api` (policy assignment → registry_apply jobs),
`docs/agent/client` (`regMu` serialization), `docs/shared/protocol`
(`RegistryJobPayload`).
