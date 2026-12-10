# Module: `internal/server/localusers` — local-account management & Local LAPS

## Why this module exists

Not every fleet is domain-joined, and even domain fleets keep local breaks-glass
accounts. SMB admins constantly need: "create a support account on this box",
"disable the old contractor's local login", and above all **"what's the local
admin password?"** — which in a world without Windows LAPS/Intune is usually a
shared secret pasted in a spreadsheet. This module implements a server-side
LAPS (Local Administrator Password Solution): a dedicated managed local admin
per machine whose password is rotated, sealed at rest, and revealed only
through an audited endpoint.

Like `ad` and `bitlocker`, it is a **pure script-generator** — no DB, no HTTP;
the api/hub layers dispatch its scripts and persist what comes back.

## The script surface (`scripts.go`)

| Builder | Purpose |
|---|---|
| `BuildScanLocalUsersScript()` | enumerate all local users + group memberships (marker `RMM_LOCAL_USERS_JSON`) — read-only, safe as a scheduled inventory job |
| `BuildCreateLocalUserScript(CreateUserSpec)` | create user (full name, description, `PasswordNeverExpires`, group list); password arrives via `$env:RMM_LOCAL_PASS`, never in script text |
| `BuildManageLocalUserScript(ManageUserSpec)` | one action per job: `enable` \| `disable` \| `unlock` \| `reset_password` \| `delete` \| `add_group` \| `remove_group` (reset_password also reads `RMM_LOCAL_PASS`) |
| `BuildRotateLocalLAPSScript(RotateLAPSSpec)` | set/rotate the managed admin's password from `$env:RMM_LAPS_PASS`; with `CreateIfMissing` it provisions the account and ensures **S-1-5-32-544** (Administrators) membership; reports via `RMM_LOCAL_LAPS_JSON` (marker only — no password in output) |

`ParseScanOutput` / `ParseLAPSOutput` use the shared marked-JSON pattern
(see `docs/server/ad` notes: it returns the **first** successfully-parsed
marker line).

## Input rails

- `ValidateLocalUsername` — ≤20 chars, `A-Z 0-9 . _ -` (also the injection
  guard, since names land inside quoted PowerShell strings alongside
  `psQuote`-style escaping).
- `ValidateLocalGroup` — same idea for group names.
- `IsProtectedLocalAccount` — case-insensitive deny-list of built-ins
  (`administrator`, `guest`, `defaultaccount`, …): the API refuses to
  **delete** these, so an agent job can never strand you out of a machine.

## The Local LAPS lifecycle (design intent)

One row per agent in **`agent_local_laps`** (`schema.sql`) drives it:

```mermaid
stateDiagram-v2
    [*] --> never_rotated
    never_rotated --> rotating: operator clicks Rotate
    rotating --> active: job ok, sealed pw stored
    rotating --> failed: job failed
    failed --> rotating: retry
    active --> rotating: rotate again / expiry
```

Sequence for a rotation:

1. Server `GeneratePassword(length)` (min 14, complexity-mix) — Windows-
   compliant password generated **server-side**.
2. Password goes to the agent **only as job env** (`RMM_LAPS_PASS`); the
   persisted `jobs.payload` is redacted by `hub.DispatchSignedScript`.
3. Resulting plaintext is **sealed** for storage:
   `DeriveLAPSKey(ed25519.PrivateKey)` → a 32-byte AES key (server-identity
   derived), `SealSecret` = AES-256-GCM → base64 into
   `pending_password_enc`; on job-success it becomes `password_enc`.
   `OpenSecret` is the only way back to plaintext, server-side.
4. For *reveal*, the plaintext lives only **ephemerally in Valkey** (TTL'd
   reveal entry) and is returned once to an authorized operator;
   `reveal_count` / `last_revealed_by` / `last_revealed_at` audit it.
   `expires_at` + the partial index back "password due for rotation" views.

Status enum: `never_rotated | rotating | active | failed`
(`chk_agent_local_laps_status`).

## Secrets posture (summary)

- Never in script text, never in `jobs.payload` (redacted), never in agent
  stdout (markers carry metadata only).
- At rest in PG: AES-256-GCM sealed ciphertext, keyed from the server's
  Ed25519 identity — a PG dump alone yields nothing.
- In transit to the operator: one-time reveal through the API + Valkey TTL.

## Gotchas & notes

- `managed_username` defaults to `rmm-laps-admin` — deleting it by hand on
  the box desyncs state until the next scan/rotation (`account_sid` is
  captured to survive renames).
- The scan/`delete`/`disable` actions apply to *arbitrary* local accounts;
  the protected-account check guards only deletes — disabling `guest` is
  allowed and sensible, disabling `administrator` is your problem to own.
- Sealing derives from the **server Ed25519 identity**: rotating that PKI
  identity invalidates stored `password_enc` (rotate LAPS everywhere after,
  or keep the key). Worth remembering during PKI surgery.

## See also

`docs/shared/pki` (the Ed25519 identity the LAPS key derives from),
`docs/server/hub` (env injection + payload redaction),
`docs/server/api` (rotate/reveal endpoints), `docs/server/db`
(`agent_local_user_snapshots`, `agent_local_laps`).
