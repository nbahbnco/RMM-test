# Module: `internal/server/ad` — PowerShell Generators for JIT AD & Directory Management

**Location:** `internal/server/ad/` — `scripts.go` (JIT provisioning lifecycle),
`mgmt_scripts.go` (Phase 6 directory management) · **No DB, no HTTP:** pure script/payload builders consumed by `api` + `hub`

## Why this module exists

Phase 5B/6 let technicians provision ephemeral Active Directory accounts and manage AD
objects *through an outbound-only mTLS agent on a Domain Controller* — no LDAP ports
exposed, no domain admin creds stored. The mechanism that makes this work is the same
platform primitive as remote scripting: **an Ed25519-signed PowerShell job**. This
module is the library that *generates* those PowerShell programs safely from typed Go
specs, and *parses* their structured results.

Because these scripts run with real AD privileges on crown-jewel servers, the module's
reason for existing is as much **injection defense** as it is automation:

- **Never interpolation:** every attacker-influenced string (SAM names, DNs, GUIDs,
  group names, OU paths) passes a validator (`ValidateGUID`, `ValidateDN`,
  `ValidateADIdentifier`, `validateGroups`) and is embedded via `psSingleQuote`
  (PowerShell single-quote escaping) — never double-quoted expansion.
- **Secrets are never in the script body:** generated scripts read plaintext passwords
  exclusively from environment variables (`$env:RMM_JIT_PASS`, `$env:RMM_AD_PASS`)
  that the hub injects only into the live job message — the persisted `jobs.payload`
  contains no values (see `hub.DispatchSignedScript`).
- **Structured output, never scraping prose:** scripts end with a marked line —
  `RMM_JIT_RESULT_JSON=…`, `RMM_AD_*_JSON=…` — parsed by `ParseMarkedJSON`, so a
  chatty profile can't corrupt results.

## `scripts.go` — JIT session lifecycle

- **Role presets** (`BuiltinRolePresets`): curated group bundles — `server_admin_rdp_rpc`,
  `dns_dhcp_admin`, `backup_storage_admin`, `domain_admin_tier0` — mapping to real AD
  groups (`Remote Desktop Users`, `Server Operators`, `DNSAdmins`, …).
- **`IsTier0Groups`** detects membership requests for `Domain Admins`/`Enterprise
  Admins` — the API uses it to force Four-Eyes approval on Tier-0 grants.
- **Material generation:** `GenerateComplexPassword` (guarantees all four character
  classes for AD policy), `GenerateSAMAccountName` (SAM-safe ≤20 chars, e.g.
  `rmm-jit-a1b2c3`).
- **Script builders:**
  - `BuildDiscoverADScript` — enumerates Forest/Domain DN/Site/OUs/Security Groups
    (ActiveDirectory module with `.NET System.DirectoryServices` ADSI fallback, so plain
    member servers work too).
  - `BuildProvisionJITUserScript(ProvisionSpec)` — creates the account in the tenant's
    JIT OU, sets a strong password from env, **`AccountExpirationDate`** (AD KDC itself
    enforces expiry even if the RMM server dies), optional `LogonWorkstations` scoping,
    adds group memberships, returns the marked JSON result.
  - `BuildExtendJITUserScript` — pushes `AccountExpirationDate` out.
  - `BuildRevokeJITUserScript(RevokeSpec)` — strips memberships, scrambles the password,
    then deletes (or disables) the account. Deliberately multi-stage: even if deletion
    fails, the account is neutered.

## `mgmt_scripts.go` — Phase 6 directory administration

Typed entry models (`ADUserEntry`, `ADGroupEntry`, `ADComputerEntry`, `ADGPOEntry`,
`ADReplicationEntry`, `ADHealthSummary`, `ADDeletedObject`) define the *wire contract*
for what syncs into `ad_directory_snapshots` / `ad_bitlocker_escrow`.

- **`BuildSyncDirectoryScript`** — one big signed script producing the full tenant
  snapshot: users, groups (+direct members, feeding the Tier-0 drift check), OUs,
  computers (correlatable to agents), GPOs+links, FSMO/replication/SYSVOL/dcdiag health,
  and Recycle-Bin contents.
- **`BuildSyncADBitLockerMetadataScript`** — enumerates `msFVE-RecoveryInformation`
  *metadata only* (key ID, volume GUID, whenCreated) — never the password.
- **`BuildFetchADBitLockerKeyScript`** — the *only* path that reads a plaintext
  `msFVE-RecoveryPassword`; its output line (`RMM_AD_BITLOCKER_SECRET_JSON`) is
  intercepted by the hub, redacted from persisted logs, and parked in short-lived
  Valkey for one-time reveal.
- **Object mutations:** `BuildCreateADUserScript` (password via `$env:RMM_AD_PASS`),
  `BuildManageADUserScript` (enable/disable/unlock/reset/offboarding-style actions),
  `BuildManageADGroupMemberScript`, `BuildManageADComputerScript`
  (enable/disable/move/delete), `BuildRestoreADObjectScript` (Recycle Bin restore by
  ObjectGUID).
- **`BuildBackupGPOScript`** — `Backup-GPO` on the DC, zip, upload via a *presigned S3
  PUT URL* (the control plane never touches GPO zips; the storage pattern again).
- **`BuildEndpointRSOPScript`** — runs on *any* endpoint (not just DCs) to collect
  applied-GPO diagnostics.

## How it fits together

```
api/jit_ad.go, api/ad_mgmt.go ──Build* scripts──▶ pki.SignScript ("powershell", body)
                     └── specs with env secrets ──▶ hub.DispatchSignedScript
                                                   (env live-only, jobs.payload redacted)
DC connector agent ──signed PS, RunAs system──▶ marked JSON stdout
hub.handleADMgmtJobOutcome / handleJITADJobOutcome ──ParseMarkedJSON──▶ db snapshots/sessions
```

All of it dispatches to the tenant's designated **DC-connector agent** (the online
Domain Controller — or configured domain-joined server — chosen from inventory's
`IsDomainController`/`DomainRole` data), which is why no module here ever opens an LDAP
connection.

## Gotchas & notes

- Scripts assume the executing endpoint trusts the *server* to have composed them —
  which is exactly what the Ed25519 signature restores; do not template user input into
  these bodies outside the validated/quoting helpers.
- `ParseMarkedJSON` scans lines and returns on the *first* marker occurrence
  that successfully parses — scripts may echo progress before the final JSON.
- Tier-0 four-eyes and `LogonWorkstations` policy live in `api/jit_ad.go` +
  `db/jit_ad.go`; this module only reports group names and faithfully executes.
