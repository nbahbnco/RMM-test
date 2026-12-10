# Module: `internal/server/bitlocker` — BitLocker provisioning, AD backup & key rotation

## Why this module exists

Drive encryption is table-stakes compliance work (CIS, Cyber Essentials, insurer
questionnaires), and SMBs without a full Intune stack have no cheap way to:
turn BitLocker on across a fleet, prove it's on, or recover a lockout. AD-
backed recovery keys solve recovery, but Microsoft's tooling for it is scatter-
ed PowerShell. This module packages the whole lifecycle into four idempotent
PowerShell scripts the server dispatches, plus the parser for what agents
report back into `agent_bitlocker_states`.

## What it is

Pure script-generator package: **no DB, no HTTP** — same shape as
`internal/server/ad`. Each builder returns a PowerShell text with an
`RMM_*`-marked JSON block the agent's stdout carries back for parsing.

## The script surface (`scripts.go`)

| Builder | Purpose |
|---|---|
| `ScanOutput` / `VolumeInfo` / `KeyProtectorInfo` / `FVEPolicyState` | the report model: every volume, its protection status, its protectors (TPM/PIN/Password/RecoveryPassword/AutoUnlock…), and the machine's FVE policy state read from `HKLM\SOFTWARE\Policies\Microsoft\FVE` |
| `BuildScanBitLockerScript()` | the inventory probe — runs everywhere, reads only; marker `RMM_BITLOCKER_SCAN_JSON` |
| `BuildSetupBitLockerScript(SetupSpec)` | the provisioning flow, described below |
| `BuildBackupBitLockerToADScript(mountPoint)` | re-run `Backup-BitLockerKeyProtector` for a volume whose protector exists but never reached AD |
| `BuildRotateRecoveryKeyScript(mountPoint, backupToAD)` | disable the old recovery-password protector, create a fresh 48-digit key, (optionally) back it up to AD immediately |

The scan fragment (`psScanSnippet`) is shared between the scan and setup
scripts so both report in exactly the same shape.

## The setup flow (design intent in script order)

   `SetupSpec` carries the choices: `ApplyFVEADPolicy` (policy keys),
   `EncryptionMethod` (`XtsAes256` default | `XtsAes128`), `UsedSpaceOnly`,
   `RequireADBackup` (hard-fail if not domain-joined / backup fails),
   `BackupToADIfJoined`.
1. **Policy alignment first** (`ApplyFVEADPolicy`): ensure the machine's FVE
   policy permits what we're about to do — write the
   `SOFTWARE\Policies\Microsoft\FVE` AD-backup keys if missing, so the later
   escrow step can't fail for policy reasons.
2. **TPM readiness gate**: `Get-Tpm` must be present+ready or the script
   aborts before touching BitLocker (a machine without a usable TPM needs a
   human decision, not a half-encrypted volume).
3. **`Enable-BitLocker` with `-TpmProtector`**, then
   `Add-BitLockerKeyProtector -RecoveryPasswordProtector` — the recovery key
   is created in the same run as enabling, never as an afterthought.
4. **`Backup-BitLockerKeyProtector`** to AD (the recovery info lands as an
   `msFVE-RecoveryInformation` child object of the computer), for every
   encrypted volume — this also re-escrows pre-existing volumes that skipped
   AD earlier.
5. Resume-capable: every step checks current state first — running setup on
   an already-encrypted machine converges (adds missing protectors/backups)
   rather than erroring.

## Secrets posture

The recovery password is a **48-digit secret that never transit through
script text**. Scan output includes protector *metadata* (IDs, types) but is
explicitly built to **never include the plaintext recovery password**. The
rotation script creates the new key and (with `backupToAD`) deposits it in AD
in the same script — the server sees success/failure, and the human gets the
the key from AD, not from job logs. A companion table,
**`ad_bitlocker_escrow`**, mirrors the *non-secret* metadata of AD's
`msFVE-RecoveryInformation` objects; the plaintext recovery password is
never stored in PostgreSQL — it is fetched live from the DC and served
through the same ephemeral Valkey-reveal pattern as Local LAPS.

## Parsing & safety rails

- `ParseScanOutput` extracts `RMM_BITLOCKER_SCAN_JSON` (the marked-JSON
  pattern shared with `ad`/`localusers` — scan script never touches AD,
  so it's safe as a scheduled background job).
- `NormalizeMountPoint` canonicalizes user input (`c:` → `C:\`) so script
  text can't smuggle quoting; `psQuote` does PowerShell-safe single-quote
  doubling for every interpolated value — an injection guard tested at the
  unit level.

## Wiring (who uses it)

The `api` package's BitLocker endpoints compose these builders into signed
script jobs (same `hub.DispatchScript` path as everything else); scan results
are parsed and upserted (via `db/ad_bitlocker.go`) into
**`agent_bitlocker_states`** — last job/action/scan-status per agent, joined
against `agents` for the fleet compliance list.

## Gotchas & notes

- Setup requires **AD Joined** machines for the backup step (the server
  enforces); workgroup machines can still enable, keys just aren't AD-
  backed — worth remembering before promising recovery.
- OS edition matters: Home SKUs lack full BitLocker; scan reports it honestly
  rather than the job failing weirdly.
- `--rotate` semantics: rotation invalidates the previous key. Until the new
  one lands in AD, a lockout would be unrecoverable — which is why
  `backupToAD` defaults true and the script does them back-to-back.

## See also

`internal/server/ad` (the JIT/mgmt machinery AD backup depends on),
`internal/server/api` (endpoints + dispatch), `docs/shared/protocol`
(script job + redaction).
