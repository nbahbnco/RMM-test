# Module: `internal/server/api` — The HTTP Surface: Enrollment, REST API & Console

**Location:** `internal/server/api/` — `handlers.go` (core + routes + embedded `ui.html`),
`auth.go`, `auth_middleware.go`, plus one file per feature domain (`upstream.go`,
`live.go`, `deployments.go`, `winupdates.go`, `registry.go`, `monitoring.go`,
`orgs_groups.go`, `agent_updates.go`, `jit_ad.go`, `local_users.go`, `ad_mgmt.go`)

## Why this module exists

Every way to talk to the control plane that isn't the agent WebSocket lives here. The
same `Server` struct serves two fundamentally different audiences from two routers:

| Router | Listener | Audience | Security model |
| :--- | :--- | :--- | :--- |
| `AgentMux()` | `:8443` (mTLS TLS) | Go endpoint agents | Bootstrap token (enroll) / client certificate (WS) |
| `AdminMux()` | `:8090` (plain HTTP) | Technician browser + `curl` | Valkey session cookie / Bearer token + RBAC |

Plus the web console itself: `ui.html` (a single-file, zero-CDN, ~12-view SPA) is baked
into the binary with `//go:embed` and served at `/`. The whole server stays one static
binary with no assets to deploy.

## Agent-side handlers (`:8443`)

- `GET /api/v1/ca.pem` — the Root CA for agents to pin.
- `POST /api/v1/enroll` — the trust bootstrap. Order of operations has a subtle detail:
  the CSR is first signed with `O=defaultOrg`, *then* `ConsumeEnrollmentTokenAndRegisterAgent`
  discovers the token's actual org, and if it differs the cert is **re-signed** with the
  correct `O=orgID` — so the agent's tenant is authoritative in its certificate subject.
  Response hands back: agent ID, client cert, CA PEM, **pinned Ed25519 script pubkey**,
  and the WS URL.
- `GET /agent/ws` — not implemented here; the route delegates straight to
  `hub.ServeAgentWS`.

## RBAC middleware (`auth_middleware.go`)

`AdminMux` wraps everything in `withAuthAndRBAC`:

1. Session lookup: `rmm_session` HttpOnly cookie **or** `Authorization: Bearer` — both
   resolve to a Valkey `SessionRecord` (user ID, email, role).
2. A tiny explicit allowlist of public routes (health, CA PEM, auth status/login/logout,
   OIDC login+callback).
3. No session + `enforce_auth` off (dev default) → allow through *unauthenticated*; no
   session + enforcement on → `401`.
4. With a session → role gate:
   - `admin` — everything.
   - `operator` — everything except an explicit `isAdminOnlyMutation` path list
     (OIDC providers/users/settings, enrollment tokens, organizations, agent releases,
     AD mutations, LAPS reveal). Note how AD Tier-0 operations and secret reveals are
     deliberately pulled out of operator reach.
   - `viewer` — GET/HEAD/OPTIONS only, and interactive terminal endpoints blocked.

This design means enforcement can be *disabled* for local development without touching a
single handler — handlers just ask `sessionFromCtx(ctx)` for the actor identity when
auditing.

## The REST surface at a glance

The full route table lives in `AdminMux` and mirrors the README's REST listings
endpoint-for-endpoint; conceptually it groups into: tenancy CRUD (orgs/groups/org-groups
/tokens), agent classification + detail reads, script save + dispatch, template/package/
upstream/upgrade, deployments (apps, Windows Updates, registry, agent updates — each
with the same `deploy / retry / delete` trio), ADMX + registry policies, inventory +
monitoring, jobs (list/get/cancel/stream/failure-log), auth/OIDC/approvals/audit,
JIT AD, local users + LAPS, and the Phase-6 BitLocker/AD-management block.

### Fleet targeting (`resolveTargetAgents` + `db.TargetSelector`)

One shared resolver implements the "any combination of `agent_ids`/`org_ids`/`group_ids`/
`org_group_ids`" semantics (orgs×groups intersect; agent/org-group lists union) used by
every fan-out endpoint. Feature files call it identically, which is why e.g. an inventory
scan and a registry deploy accept the same JSON target shape.

### Job dispatch & the 4-eyes gate (`handleDispatchScript`)

The most governance-heavy handler:

1. Resolve targets; build `ScriptJobPayload` either from a stored script (reusing its
   stored signature) or ad-hoc — in which case the server signs `(shell, body)` with the
   control-plane Ed25519 key **right here** (`pki.SignScript`).
2. **Approval gate:** if `require_script_approval` is on and the fan-out reaches
   `script_approval_min_targets` endpoints *or uses any bulk org/group selector* (or the
   request opts in explicitly), no job is created. Instead a `script_approval_requests`
   row captures the SHA-256 of the body + full payload + target list, and the response
   is `202 {approval_required: true}`. A *different* technician must approve via
   `/api/v1/approvals/{id}/approve` (self-approval rejected in `auth.go`), and only then
   are the jobs signed and dispatched.
3. Otherwise: one `jobs` row per agent, immediate `hub.DispatchJob` (offline agents just
   stay queued), audit row per dispatch, `201` with the job list.

`POST /api/v1/jobs/deploy` deliberately just delegates to `handleAssignDeployment` —
even "run it now" deployments are stateful assignments, never fire-and-forget.

### Live output (`handleStreamJob`) — the SSE pipeline

`GET /api/v1/jobs/{id}/stream` implements Server-Sent Events with a
replay-then-tail pattern and **sequence-deduplication**: subscribe to the Valkey job
channel *first*, then flush the buffered chunk list (tracking `maxSeq`), then forward
live messages while skipping any whose `seq <= maxSeq` (chunks published between
subscribe and replay). A terminal-status job replays and closes immediately; live
subscribers exit on the `{"done":true}` sentinel. Net effect: refresh the drawer
mid-stream and lose nothing, see nothing twice.

### Secrets in handlers

- `redactSensitiveParams` replaces any deployment/env param whose *key* contains
  `PSKVALUE`, `SECRET`, `PASSWORD`, or `TOKEN` with `***REDACTED***` before the payload
  is persisted/audited (key-name heuristic, not schema-driven).
- `POST /api/v1/agents/{id}/rustdesk-jit` is the reference JIT handler: generates a
  32-hex OTP, dispatches a **signed** PowerShell job that sets it
  (`rustdesk.exe --password $env:RMM_RD_OTP` — env-injected, never on the audit-visible
  command line) and echoes the Peer ID back; the browser then launches
  `rustdesk://<PeerID>` locally.
- Reveal endpoints (JIT AD password, LAPS, BitLocker keys) never read secrets from
  PostgreSQL — they fetch from Valkey (`GetJITPassword`/`GetEphemeralSecret`) and are
  audited; several are additionally gated to `admin` by the middleware.

## File layout convention

`handlers.go` = Server struct, both muxes, core (enroll/tokens/agents/scripts/templates/
packages/jobs/streaming/RustDesk). Feature files = `auth.go` (sessions, OIDC HTTP dance,
approvals, audit queries), `auth_middleware.go`, `live.go` (terminal WS bridge +
backstage REST), `upstream.go` (template/package upstream resolution + instantiation +
upgrade), `deployments/winupdates/registry/monitoring/orgs_groups/agent_updates` (CRUD +
fan-out endpoints per subsystem), `jit_ad/local_users/ad_mgmt` (governance-heavy Phase
5B/5C/6 endpoints). Tests exist for the security-critical ones (`auth_test.go`,
`jit_ad_test.go`).

## Gotchas & notes

- `:8090` is plain HTTP — production is expected to sit behind a TLS reverse proxy
  (handlers honor `X-Forwarded-Proto`/`X-Forwarded-Host` for OIDC redirect URLs).
- When `enforce_auth` is false, *all* admin endpoints are open on that port — fine on a
  dev laptop, dangerous anywhere else. Set `RMM_AUTH_ENFORCE=true`.
- `ui.html` being embedded means console changes require a rebuild; the planned React
  migration would break this but is not started.
