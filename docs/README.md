# RMM — Human Documentation

Documentation for the RMM platform (agent + control plane) written for
**humans who need to understand or extend it**: not API references, but
*"why this module exists and how it actually works"*, grounded in the code as
it stands today.

> **Convention.** Every doc follows the same shape: *Why this module exists →
> What it is → key flows → Gotchas & notes → See also*. Where a doc and the
> code disagree, the code wins (module paths are given so you can check).
> Server code lives in `internal/server`, `pkg/`, `cmd/`; agent code in
> `internal/agent` — none of it is touched by this folder.

## The system at a glance

```mermaid
flowchart TD
    BROWSER["Admin console (browser)"]
    subgraph SRV["rmm-server (one Go binary)"]
        API["api — :8090<br/>console REST + SSE<br/>(auth, RBAC, 4-eyes)"]
        HUB["hub — :8443<br/>agent mTLS WebSocket<br/>(hub, jobs, presence)"]
        GEN["generators:<br/>ad · bitlocker · localusers<br/>catalog · admx"]
        API --> HUB
        GEN --> API
    end
    subgraph AG["rmm-agent (Windows service, one Go binary)"]
        CLIENT["client (mTLS WSS)<br/>→ executor · installer · winupdate<br/>winreg · inventory · terminal<br/>backstage · updater"]
    end
    PG[("PostgreSQL<br/>durable state")]
    VK[("Valkey<br/>presence · queues · ephemeral secrets")]
    S3[("SeaweedFS S3<br/>packages · releases · logs<br/>presigned transfers")]

    BROWSER --> API
    CLIENT <-- "signed envelopes, mTLS" --> HUB
    API --> PG
    HUB --> PG
    API --> VK
    HUB --> VK
    API --> S3
    CLIENT -. "presigned GET/PUT<br/>(installers, agent releases)" .-> S3
```

Two trust boundaries define the design: **agents trust only their pinned
enrollment CA + the pinned Ed25519 script-signing key** (every job is
signature-verified before anything touches disk), and **the console trusts
only OIDC/local users behind RBAC** (secrets are sealed at rest, revealed
once through audited endpoints, never stored in plaintext).

## Console tour

Every section of the IBM Carbon v11 technician console (`web/src/views/`) is
explained in detail in the **[Tab-by-Tab Functional Guide](shared/console-tabs.md)**.
The screenshots below were captured against the throwaway lab stack
(`.lab/`, see `shared/operations.md`). Each caption names the module docs
that explain the machinery behind the panel.

### Fleet & Tenancy

**Endpoints & Fleet** — the agent roster: online status, OS/build, last
check-in, compliance badges, and the per-endpoint action drawer
(`server/hub`, `agent/client`, `agent/inventory`):

![Endpoints & Fleet](images/01-endpoints-fleet.png)

**Organizations & Groups** — MSP org tree, dynamic computer groups, and
enrollment-token management (`server/db`, `agent/config` enrollment flow,
`shared/pki`):

![Organizations & Groups](images/02-organizations-groups.png)

### Automation & Software

**Remote Scripting** — the saved signed-script library and dispatch-to-
targets flow (`server/api`, `shared/protocol` signing, `agent/executor`):

![Remote Scripting](images/03-remote-scripting.png)

**Software & Deployments** — the application catalog, package upload via
presigned S3, and per-endpoint deploy tracking (`server/catalog`,
`agent/installer`, `server/storage`):

![Software & Deployments](images/04-software-deployments.png)

**YAML Template Studio** — live-authoring/editing of catalog and policy
templates with validation and preview (`server/catalog`, `server/admx`):

![YAML Template Studio](images/05-yaml-template-studio.png)

### Security & Compliance

**Security & ADMX Policies** — the ADMX/ADML policy browser, custom
registry operations, and policy-to-group assignment (`server/admx`,
`agent/winreg`):

![Security & ADMX Policies](images/06-security-admx-policies.png)

**Endpoint Security & AD Mgmt** — BitLocker state + AD escrow, local
users/groups, and the Local LAPS rotate/reveal panel (`server/bitlocker`,
`server/localusers`):

![Endpoint Security & AD Mgmt](images/07-endpoint-security-ad-mgmt.png)

**Active Directory & JIT** — AD configurations, directory sync, and
just-in-time access sessions (`server/ad`, `shared/pki` bootstrap tokens):

![Active Directory & JIT](images/08-active-directory-jit.png)

**Windows Updates** — patch compliance per endpoint: pending counts,
security/critical breakdowns, and install actions (`server/api`,
`agent/winupdate`):

![Windows Updates](images/09-windows-updates.png)

### Remote Support & Observability

**Live Troubleshooting** — ConPTY interactive shell plus Task Manager,
Services and File Browser panels, shown here with the endpoint picker
still unset (`agent/terminal`, `agent/backstage`, `server/hub` relay):

![Live Troubleshooting](images/10-live-troubleshooting.png)

**Inventory & Monitoring** — fleet telemetry table (CPU/RAM/disk), the
alert stream, and monitor/auto-remediation rules (`agent/inventory`,
`server/db`, `server/valkey`):

![Inventory & Monitoring](images/11-inventory-monitoring.png)

**Jobs & Activity** — the job ledger: every dispatch with kind, status,
exit code and output, backed by the live SSE stream (`server/hub`,
`server/api`, `agent/client`):

![Jobs & Activity](images/12-jobs-activity.png)

**Auth, OIDC & Governance** — provider setup, users/roles, RBAC group
mapping and the audit trail (`server/auth`, `server/api` middleware):

![Auth, OIDC & Governance](images/13-auth-oidc-governance.png)

## Read in this order

1. **Start here**: `shared/pki.md`, `shared/protocol.md` — the two
   handshakes everything else rides on.
2. Then pick a side: the **server** docs (control plane) or the **agent**
   docs (endpoint), following `server/hub.md` ↔ `agent/client.md` as the
   spine of the conversation.
3. `shared/operations.md` for build/run/smoke; `shared/entrypoints.md` for
   every flag, env var and subcommand.

## Shared foundations (`docs/shared/`)

| Doc | Module | One-liner |
|---|---|---|
| [pki.md](shared/pki.md) | `pkg/pki` | CAs, agent certs, Ed25519 signing of scripts & agent releases |
| [protocol.md](shared/protocol.md) | `pkg/protocol` | WebSocket envelope + payload contracts between agent and hub |
| [versionutil.md](shared/versionutil.md) | `pkg/versionutil` | version parsing/comparison & "does target satisfy?" rules |
| [entrypoints.md](shared/entrypoints.md) | `cmd/rmm-server`, `cmd/rmm-agent` | mains, subcommands, env vars, startup wiring |
| [operations.md](shared/operations.md) | `Makefile`, `deploy/`, `ci/` | build matrix, compose stack, S3 config, Windows smoke harness |
| [deployment.md](shared/deployment.md) | Docker / OCI, Podman, Kubernetes, Swarm | production deployment guide, GHCR registry, env vars, reverse proxy, URL migration, backups |
| [rustdesk.md](shared/rustdesk.md) | `catalog/builtin/rustdesk.yaml`, `api/handlers.go`, `agent/sysinfo` | managed RustDesk MSI deployment, 25s Peer ID discovery, and Ed25519-signed JIT OTP brokering |
| [console-tabs.md](shared/console-tabs.md) | `web/src/views/*` | tab-by-tab guide explaining how every view, sub-tab, and key action works end-to-end |

## Control plane (`docs/server/`)

| Doc | Module | One-liner |
|---|---|---|
| [db.md](server/db.md) | `internal/server/db` | embedded `schema.sql` + migrations + all queries |
| [valkey.md](server/valkey.md) | `internal/server/valkey` | presence, cross-instance pub/sub, ephemeral secret reveals |
| [storage.md](server/storage.md) | `internal/server/storage` | SeaweedFS S3 client, buckets, presigned upload/download URLs |
| [hub.md](server/hub.md) | `internal/server/hub` | the mTLS WS server: sessions, job dispatch, results, relays |
| [api.md](server/api.md) | `internal/server/api` | console REST + SSE, RBAC, 4-eyes gates, enrollment endpoints |
| [auth.md](server/auth.md) | `internal/server/auth` | OIDC engine, local users/passwords, sessions |
| [catalog.md](server/catalog.md) | `internal/server/catalog` | app packages + agent releases (builtin YAML + upstream sync) |
| [admx.md](server/admx.md) | `internal/server/admx` | ADMX/ADML parser + policy compiler + presets |
| [ad.md](server/ad.md) | `internal/server/ad` | AD-JIT accounts + directory mgmt script generators |
| [bitlocker.md](server/bitlocker.md) | `internal/server/bitlocker` | BitLocker enable/scan/AD-escrow/key-rotation generators |
| [localusers.md](server/localusers.md) | `internal/server/localusers` | local account mgmt + Local-LAPS sealing/rotation generators |

## Endpoint agent (`docs/agent/`)

Pattern everywhere: `x.go` (OS-neutral) + `x_windows.go` + `x_unix|other.go`
stubs so the Windows-first product still cross-compiles from Linux.

| Doc | Module | One-liner |
|---|---|---|
| [config.md](agent/config.md) | `internal/agent/config` | on-disk identity (state/certs/CA), `AgentVersion`, dirs |
| [sysinfo.md](agent/sysinfo.md) | `internal/agent/sysinfo` | hostname/OS/RAM/active-user/RustDesk facts for hello+heartbeat |
| [client.md](agent/client.md) | `internal/agent/client` | enrollment + persistent WSS + the job state machine |
| [service.md](agent/service.md) | `internal/agent/service` | Windows SCM: install/start/stop + run-as-service adapter |
| [executor.md](agent/executor.md) | `internal/agent/executor` | verify-then-run scripts: staging, shells, Job Object kill-tree, run-as user |
| [installer.md](agent/installer.md) | `internal/agent/installer` | app deploys: detect→download(SHA-256)→msi/exe/zip/winget→verify |
| [winupdate.md](agent/winupdate.md) | `internal/agent/winupdate` | WUA scan/install via embedded PS runner + compliance reports |
| [winreg.md](agent/winreg.md) | `internal/agent/winreg` | native registry/ADMX ops: WOW64 views, HKCU-from-Session-0, read-back verify |
| [inventory.md](agent/inventory.md) | `internal/agent/inventory` | 30 s telemetry vs 6 h deep scans + event watchlist |
| [backstage.md](agent/backstage.md) | `internal/agent/backstage` | live processes/services/filesystem ops (request-response) |
| [terminal.md](agent/terminal.md) | `internal/agent/terminal` | ConPTY interactive shell bridged to the WS |
| [updater.md](agent/updater.md) | `internal/agent/updater` | signed A/B self-update with health-gated rollback + watchdog |

## Designs & proposals (`docs/design/`)

| Doc | Status | One-liner |
|---|---|---|
| [branding-carbon.md](design/branding-carbon.md) | accepted (Phase 1 active) | IBM Carbon Design System v11 branding spec (`g10` Light + `g100` Dark), UI Shell & component tokens, interface framework evaluation (`@carbon/react` + Vite + `@xterm/xterm` recommendation), and phased migration plan |
| [ci-cd-vm-lab.md](design/ci-cd-vm-lab.md) | implemented (local-only + GitHub-side layer) | Local-only CI/CD protocol around the `qemu:///session` ephemeral Windows VM lab (`vmexec`), isolated `rmmci` stack, app deployment tests, and RustDesk JIT verification; plus the complementary GitHub Actions release pipeline (tag-driven, GHCR image, upstream RustDesk MSI) and weekly security scanning |
| [dependency-security-lifecycle.md](design/dependency-security-lifecycle.md) | implemented (local-first) | Dependency update cadence (`renovate.json`), image pinning, layered vulnerability scanning (`ci/security-scan.sh`), SBOM generation, and remediation SLAs |
| [translations.md](design/translations.md) | implemented (incremental) | Console i18n (`web/src/i18n` en+es catalogs, server-resolved locale chain, `useI18n()`/`t()` across all views); first extraction slice done (shared table/button/label strings); interior copy, `error.*` codes and pseudo-locale gate remain |

## Cross-cutting mental models

- **Jobs**: everything the server asks an endpoint to do is a signed envelope
  (`shared/protocol.md`) dispatched by `server/hub` and executed by
  `agent/client` → capability module; results are structured, never parsed
  from stdout (marked-JSON is only for *scans*).
- **Secrets**: generated server-side, delivered *only* via job-message env
  (redacted in `jobs.payload`), sealed at rest (AES-GCM, `server/localusers`
  + `server/ad` + `server/bitlocker` docs), revealed once via Valkey-ephemeral
  audited endpoints (`server/valkey.md`).
- **Trust**: TOFU enrollment pins CA + signing key (`agent/config.md`);
  `pkg/pki` verification gates every script/release before execution
  (`agent/executor.md`, `agent/updater.md`).
- **Idempotency**: detection rules, policy re-applies, A/B slots, resume
  downloads — every endpoint-side action is built to be replayed.
