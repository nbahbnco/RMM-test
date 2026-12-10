# Module: `internal/server/db` — PostgreSQL: The Source of Truth

**Location:** `internal/server/db/` — `schema.sql` (embedded) + `store.go` + one Go file
per feature domain · **Driver:** `pgx/v5` connection pool

## Why this module exists

Every durable fact in the platform lives here: identities, tenant structure, job state
machines, desired-state assignments, inventories, governance records — and the PKI
secrets. The package wraps a `pgxpool.Pool` in a `Store` type whose methods are the
*only* SQL in the codebase; API and hub layers never write queries.

### Migrations: one idempotent script, no migration tool

The entire schema is a single `schema.sql` embedded with `//go:embed` and executed on
**every** boot (`db.New` → `pool.Exec(schemaSQL)`). Everything is written idempotently —
`CREATE TABLE IF NOT EXISTS`, `CREATE INDEX IF NOT EXISTS`, and guarded `ALTER`/data
upgrade blocks for pre-existing databases (e.g. the legacy JSONB group-arrays → junction
tables migration). Trade-off accepted for single-binary simplicity: no versioned
migration ladder, no down-migrations; schema evolves by appending to the script.

## Schema design principles (from `schema.sql`'s own header)

These five rules shape every table and are worth internalizing before reading SQL:

1. **Strict 1NF/3NF for relationships** — junction tables (`agent_group_memberships`,
   `enrollment_token_groups`, …) instead of UUID arrays in JSONB.
2. **Database-enforced tenancy** — composite `UNIQUE (id, org_id)` keys and composite
   `FOREIGN KEY (…, org_id)` constraints. Crucially, agent-owned tables FK against
   `agents(id, org_id)` with `ON UPDATE CASCADE`, so moving an endpoint between
   organizations propagates automatically and *transitive org_id drift is impossible*.
3. **Shared vs tenant-scoped catalog** — catalog entities (`scripts`,
   `deployment_templates`, `packages`, `admx_templates`, `registry_policies`) use
   **nullable `org_id`**: `NULL` = MSP-global asset, UUID = tenant-scoped, with
   `ON DELETE SET NULL` so deleting a tenant never destroys shared assets.
4. **Exclusive-arc CHECKs** — `jobs` may reference at most one parent deployment
   (`deployment_id` / `wudeployment_id` / `regdeployment_id`), enforced by constraint;
   state machines and numeric bounds are domain-CHECKed in the DB, not just in Go.
5. **JSONB only where documents belong** — immutable execution snapshots
   (`jobs.payload`), cohesive report documents (WUA scans, package parameter schemas,
   AD directory snapshots), never for queryable relationships.

## Table catalog (grouped by phase)

**Identity & tenancy**
| Table | Purpose |
| :--- | :--- |
| `system_pki` | Single row (`id=1`): Root CA + server cert/key PEMs + Ed25519 signing key hex. The platform's crown jewels. |
| `organizations` | Tenants (individual businesses). Every agent belongs to exactly one. |
| `computer_groups` / `org_groups` | Cross-org computer *types* vs org-scoped types (`UNIQUE(org_id,name)`). |
| `enrollment_tokens` (+ `enrollment_token_groups`, `enrollment_token_org_groups`) | One-time/multi-use bootstrap tokens with default org/group bindings applied at enrollment. |
| `agents` | Endpoint registry: hostname/OS/versions, cert fingerprint, RustDesk ID, org + membership junctions. |

**Execution & desired state**
| Table | Purpose |
| :--- | :--- |
| `scripts` | Stored PowerShell/cmd/bash bodies + current Ed25519 signature + version. |
| `deployment_templates` | Custom YAML templates (`yaml_source` TEXT) authored in the Template Studio. |
| `packages` | Instantiated artifacts: S3 key, SHA-256, size, silent args, detection rule, `version_mode`/`pinned_version`/`upstream_latest_version`/`update_available`. |
| `jobs` | Every dispatched execution: kind, status machine, JSONB payload snapshot, exit code, persisted stdout/stderr, failure-log S3 key, parent deployment arcs, `expires_at`. |
| `agent_deployments` | Desired-state assignments `UNIQUE(agent_id, package_id)` with `target_version`/`installed_version`, `attempts x/3`. |
| `agent_update_states` / `windows_update_deployments` | Per-host WUA posture + stateful patch rollouts. |
| `admx_templates` / `registry_policies` / `registry_deployments` | Uploaded custom ADMX XML, reusable profile blobs, stateful registry rollouts. |
| `agent_releases` / `agent_update_deployments` | Signed agent binaries + A/B update rollout state machines. |
| `agent_inventories` | Normalized per-host asset/security snapshot (hardware, disks+BitLocker, Defender/firewall/TPM/local admins, software/services/events JSONB). |
| `monitor_rules` / `monitor_alerts` | Scoped alert rules with cooldowns + remediation outcomes (`dispatched → succeeded/failed`). |

**Governance (Phase 5)**
| Table | Purpose |
| :--- | :--- |
| `auth_settings` | Singleton: `enforce_auth`, `require_script_approval`, `script_approval_min_targets`. |
| `oidc_providers` / `users` | SSO configs (claim→role mapping) + JIT-provisioned & break-glass local users (PBKDF2 hashes). |
| `script_approval_requests` | 4-eyes queue: SHA-256 script fingerprint, requester, separate approver, decision. |
| `audit_logs` | **Append-only** governance trail (logins, dispatches, approvals, enrollments…). |

**Active Directory & BitLocker (Phases 5B/6)**
| Table | Purpose |
| :--- | :--- |
| `tenant_ad_configs` | Per-org DC-connector agent, JIT OU, TTL policy, discovered forest/domain/OU/site. |
| `jit_ad_sessions` | Ephemeral AD account lifecycle: groups, expiration, target workstations, 4-eyes state, revoke state. *(Password columns: none — by design.)* |
| `agent_local_user_snapshots`, `local_laps_policies`, `agent_local_laps` | Phase 5C local endpoint users & LAPS. |
| `agent_bitlocker_states` | Per-host TPM/FVE policy/volumes/encryption posture (`scan_status` machine). |
| `ad_bitlocker_escrow` | Non-secret metadata mirrored from AD `msFVE-RecoveryInformation` — the plaintext recovery password is explicitly never stored (live DC fetch → Valkey reveal only). |
| `ad_directory_snapshots` | Per-org cached AD view (users/groups/OUs/computers/GPOs/health/recycle-bin as JSONB documents). |
| `ad_gpo_backups` | GPO backup artifacts in S3 with checksums. |

## Key flows implemented here

- **`ConsumeEnrollmentTokenAndRegisterAgent`** — one transaction: validate+consume token
  (max uses/expiry/revoked), insert agent row, apply the token's default org/group/org-
  group memberships. Two endpoints racing on one token can't both win.
- **`LoadOrCreatePKI`** — load or generate + persist the PKI bundle; rewrites the row if
  `pki.ParseBundle` reissued the server cert (new SANs).
- **`computePackageUpdateAvailable`** — `update_available` is derived by comparing
  `version` vs `upstream_latest_version` with `versionutil.Compare` at read time.
- **Job lifecycle** — `CreateJob` (queued) → `MarkJobRunning` → `CompleteJob` (persists
  output/exit code); `ListQueuedJobsForAgent` is what the hub replays on reconnect.
- **`WriteAudit`** — the single funnel for all audit entries.

## File layout convention

`store.go` holds connection/bootstrapping + core entities (orgs, tokens, agents,
scripts, templates, packages, jobs, audit); each larger feature gets its own file that
adds methods to the same `Store` (`auth.go`, `monitoring.go`, `orgs_groups.go`,
`deployments.go`, `winupdates.go`, `registry.go`, `agent_updates.go`, `jit_ad.go`,
`local_users.go`, `ad_bitlocker.go`), each mirrored by a `_test.go`.

## Gotchas & notes

- Tests (`*_test.go`) spin against the same `schemaSQL`; keep new SQL idempotent or
  startup on existing databases fails.
- Nullable `org_id` on catalog tables means API handlers must treat NULL as "visible to
  all tenants but MSP-admin-managed" — check handlers before assuming tenancy.
