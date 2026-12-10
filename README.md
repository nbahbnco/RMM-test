# RMM Platform — Architecture, Project Status & Feature Roadmap

A full-featured Remote Monitoring and Management (RMM) platform built primarily in **Go**, targeting **Windows** endpoints first with **macOS** and **Linux** support designed into the architecture from day one.

---

## Current Project Status

| Subsystem | Status | Key Implementation Highlights |
| :--- | :--- | :--- |
| **Control Plane & Storage Triad** | **Implemented & Running** | Static Go server (`cmd/rmm-server`, `CGO_ENABLED=0`) backed by **PostgreSQL 17**, **Valkey 8**, and **SeaweedFS S3** (`deploy/docker-compose.yml`). Persistent Root CA, server TLS, mTLS agent WebSocket gateway (`:8443`), Ed25519 script signing, and zero-CDN 12-view sidebar Technician Web Console (`:8090`) with collapsible slide-up Live Job Output Drawer. |
| **Windows Endpoint Agent** | **Implemented & Live-Verified** | Static Go Windows service (`cmd/rmm-agent`, `v0.4.1`, `CGO_ENABLED=0`, `NT AUTHORITY\SYSTEM`, service `RMMAgent`) verified live on Windows 11 Pro (`DESKTOP-B9G14B3`) with signed A/B self-updater (45s health-check auto-rollback), Windows SCM Failure Recovery & `RMMAgentWatchdog` task, 30s Win32 telemetry, asset/security inventory, pure-Go ConPTY terminal, and Backstage tools. |
| **Organizations, Global Computer Groups & Org Groups** | **Implemented & Live-Verified** | Multi-tenant **Organizations** (individual businesses), cross-org **Global Computer Groups** (types of computer such as `Workstations`, `Laptops`, `Servers`, `Virtual Machines`, `Kiosks & POS`), and tenant-isolated **Org Groups** (types of computer inside an organization), with org/group-bound Enrollment Tokens, `PATCH /api/v1/agents/{id}` classification, and group/org targeting across scripts, app deployments, Windows Updates, and ADMX/Registry policies. |
| **Phase 1A: Remote Script Execution** | **Implemented & Live-Verified** | Ed25519-signed execution for PowerShell 5.1, PowerShell 7 (`pwsh`), `cmd.exe`, and `bash`; `SYSTEM` and `active_user` (`WTSQueryUserToken` + `CreateProcessAsUser`) context switching; Windows Job Object process-tree cleanup; ephemeral secret env vars; real-time Valkey Pub/Sub -> Browser SSE streaming; offline job queueing. |
| **Phase 1B: Stateful App Deployment, Upstream Discovery, Pinning & Upgrades** | **Implemented & Live-Verified** | Desired-state deployment state machine (`agent_deployments`, auto-deploy on connect, 3-attempt bounded retry); live **upstream version discovery** across all 22 built-in YAML package blueprints plus **automatic upstream inference** for custom YAML templates added later; **version pinning** (`version_mode: "pinned"`) with version-aware Registry `DisplayVersion` satisfaction checks; and one-click **stateful upgrade rollouts** (`POST /api/v1/packages/{id}/upgrade`) backed by SeaweedFS presigned S3 artifacts. |
| **Phase 3: Windows Update Management** | **Implemented & Live-Verified** | Native WUA COM (`Microsoft.Update.Session`) compliance monitoring & catalog scanning (`agent_update_states`), reboot-pending detection, and stateful 3-attempt patch rollouts (`windows_update_deployments`) by KB, UpdateID, or category with opt-in `auto_reboot`. |
| **Phase 2: Asset Inventory, Live Telemetry Monitoring & Auto-Remediation** | **Implemented & Live-Verified** | Pure-Go Win32 30s CPU/RAM/Disk/Service/Event telemetry streamed to a 60-sample Valkey ring buffer; full hardware, BitLocker, Defender, Firewall, TPM, Secure Boot, Local Admins (`S-1-5-32-544`), Entra/Domain, Registry software, SCM service, and Event Log inventory persisted in `agent_inventories`; scoped `monitor_rules` (4 built-in defaults) and cooldown-aware `monitor_alerts` with real-time auto-remediation (`restart_service`, Ed25519-signed `script`, or stateful `package` deployment) and automatic recovery resolution. |
| **Phase 3B: ADMX Security Baselines, Browser Policies & Arbitrary Registry** | **Implemented & Live-Verified** | Authentic `.admx`/`.adml` XML parser + built-in **Microsoft Windows Security Baseline** (`windows-security-baseline`, 61 policies across 10 SCT domains, per-policy `recommended_state`, and 3 one-click Baseline Presets via `GET /api/v1/admx/presets`) alongside **Chrome**, **Edge**, **Firefox**, and **Brave** bundles + custom `.admx`/`.adml` upload; arbitrary `HKLM`/`HKCU`/`HKCR`/`HKU` publishing via pure-Go `golang.org/x/sys/windows/registry` (with Session 0 -> active-user `HKEY_USERS\<SID>` resolution); `.reg` preview/export; stateful 3-attempt rollouts live-verified on `DESKTOP-B9G14B3`. |
| **Phase 4: Live Remote Troubleshooting (ConPTY, Backstage & RustDesk JIT)** | **Implemented & Live-Verified** | Pure-Go Windows ConPTY (`CreatePseudoConsole` / `ResizePseudoConsole` / `ClosePseudoConsole`, zero CGO) bridged via full-duplex WebSocket (`GET /api/v1/agents/{id}/terminal/ws`) for PowerShell 5.1, `cmd.exe`, PowerShell 7, and Bash; zero-interruption Backstage Task Manager (`CreateToolhelp32Snapshot` + `GetProcessMemoryInfo`), SCM Service Manager (`start`/`stop`/`restart` with `RMMAgent` safeguard), Remote File Browser (drives, list, preview, download, 8 MiB upload, mkdir, protected-path delete), and inline RustDesk Zero-Standing-Password JIT panel. |
| **Phase 0: Signed A/B Agent Self-Updater & Windows Watchdog** | **Implemented & Live-Verified** | Ed25519-signed Windows agent release catalog (`agent_releases`) stored in SeaweedFS S3 with stateful per-endpoint rollouts (`agent_update_deployments`), detached Slot A/B binary swap (`rmm-agent.exe apply-update`), 45-second live mTLS health-check confirmation (`healthy.json`) with automatic Slot A rollback, Windows SCM failure recovery (`5s/15s/30s`), and 5-minute SYSTEM `RMMAgentWatchdog` task. Live-verified `v0.4.0 -> v0.4.1` in 4s on `DESKTOP-B9G14B3`. |
| **Phase 5: Enterprise OIDC / SSO, RBAC, Four-Eyes Approvals & Audit Logs** | **Implemented & Live-Verified** | Pure-Go OIDC/SSO (`CGO_ENABLED=0`, zero new deps) with `/.well-known/openid-configuration` discovery, Authorization Code + PKCE `S256`, JWKS `RS256/RS384/RS512` & `ES256/ES384/ES512` verification with key-rotation retry, UserInfo enrichment, nested Group/Claim -> Role mapping (Keycloak `realm_access.roles`, Authentik, Entra ID, Okta), JIT user provisioning, Valkey `HttpOnly` sessions + Bearer API auth, PBKDF2-SHA256 break-glass local admin, 3-tier RBAC (`admin`/`operator`/`viewer`), Two-Person (4-Eyes) Script Approval Gate live-verified on `DESKTOP-B9G14B3`, and searchable Immutable Audit Log Viewer. *(Linux/macOS agent parity intentionally deferred.)* |
| **Phase 5B: Tenant Active Directory Integration & JIT AD User Provisioning** | **Implemented** | Per-tenant Active Directory connector via outbound mTLS DC/member-server agents (zero inbound LDAP ports, zero stored domain admin passwords); automatic DC/domain/OU/group discovery; ephemeral AD accounts for RDP & RPC Windows Server role management (`Server Operators`, `Remote Desktop Users`, `DNSAdmins`, `DHCP Administrators`, `Domain Admins`) with native AD `AccountExpirationDate`, optional `LogonWorkstations` scoping, Tier-0 4-Eyes approval, Valkey one-time password reveal/burn, and automatic expiry revocation. |
| **Phase 5C: Local Endpoint User & LAPS Management** | **Planned (Separate Feature)** | Dedicated standalone/workgroup local Windows user lifecycle management and LAPS local Administrator password rotation (kept intentionally separate from tenant Active Directory JIT provisioning). |
| **Phase 6: Active Directory Management Module & BitLocker AD Integration** | **Planned** | Full per-tenant Active Directory administration over the Phase 5B outbound-mTLS DC Connector (Users, Groups, OUs, Computers, GPOs, AD DS replication/FSMO health & Recycle Bin) tightly integrated with end-to-end **BitLocker Setup & AD DS Recovery Key Escrow (`msFVE-RecoveryInformation`)**, FVE AD-backup ADMX policies, escrow compliance auditing, and RBAC/4-Eyes-gated recovery key retrieval & rotation. |

---

## Table of Contents

1. [Architectural Principles](#1-architectural-principles)
2. [Data & Storage Architecture (PostgreSQL + Valkey + SeaweedFS)](#2-data--storage-architecture-postgresql--valkey--seaweedfs)
3. [Technology Stack & Polyglot Boundaries](#3-technology-stack--polyglot-boundaries)
4. [Phased Feature Roadmap](#4-phased-feature-roadmap)
   - [Phase 0: Core Agent Lifecycle, Watchdog & A/B Self-Updater (Implemented)](#phase-0-core-agent-lifecycle-watchdog--ab-self-updater-implemented)
   - [Phase 1A: Remote Script Execution Engine (Priority #1)](#phase-1a-remote-script-execution-engine-priority-1)
   - [Phase 1B: Application Deployment & Software Management (Priority #2)](#phase-1b-application-deployment--software-management-priority-2)
   - [Phase 2: Asset Inventory, Monitoring & Auto-Remediation (Implemented)](#phase-2-asset-inventory-monitoring--auto-remediation-implemented)
   - [Phase 3: Windows Patch Management](#phase-3-windows-patch-management-implemented)
   - [Phase 3B: ADMX Security Baselines, Browser Policies & Windows Registry Management](#phase-3b-admx-security-baselines-browser-policies--windows-registry-management-implemented)
   - [Phase 4: Live Remote Troubleshooting (Implemented)](#phase-4-live-remote-troubleshooting-implemented)
   - [Phase 5: Enterprise OIDC / SSO, RBAC & Governance (Implemented)](#phase-5-enterprise-oidc--sso-rbac--governance-implemented)
   - [Phase 5B: Tenant Active Directory Integration & JIT AD User Provisioning (Implemented)](#phase-5b-tenant-active-directory-integration--jit-ad-user-provisioning-implemented)
   - [Phase 5C: Local Endpoint User & LAPS Management (Planned — Separate Feature)](#phase-5c-local-endpoint-user--laps-management-planned--separate-feature)
   - [Phase 6: Active Directory Management Module & BitLocker AD Integration (Planned)](#phase-6-active-directory-management-module--bitlocker-ad-integration-planned)
5. [Remote Desktop Integration Blueprint (RustDesk)](#5-remote-desktop-integration-blueprint-rustdesk)
6. [YAML Template System, Upstream Discovery, Pinning & Upgrades](#6-yaml-template-system-upstream-discovery-pinning--upgrades)
7. [ADMX Security Baselines, Browser Policies & Registry Key Management](#7-admx-security-baselines-browser-policies--registry-key-management)
8. [Organizations, Global Computer Groups & Org Groups](#8-organizations-global-computer-groups--org-groups)
9. [Technician Web Console Layout](#9-technician-web-console-layout)
10. [Enterprise OIDC / SSO, RBAC & Four-Eyes Governance](#10-enterprise-oidc--sso-rbac--four-eyes-governance)

---

## 1. Architectural Principles

- **Cross-Platform Interfaces from Day 1:** Structure the Go agent around OS-agnostic interfaces (`Executor`, `Installer`, `ServiceManager`, `InventoryCollector`) backed by Go build tags (`//go:build windows`, `darwin`, `linux`) so adding macOS (`launchd`) and Linux (`systemd`) later requires zero control-plane or protocol changes.
- **Control Plane (Go):** Stateless, horizontally scalable Go API & gateway nodes backed by **PostgreSQL** (source of truth), **Valkey** (ephemeral state, queues, live streaming), and **SeaweedFS** via the S3 API (replicated binary/artifact storage).
- **Endpoint Agent (Go, `CGO_ENABLED=0`):** Compiled as a static binary with zero runtime dependencies. Runs on Windows as a native service (`golang.org/x/sys/windows/svc`) under `NT AUTHORITY\SYSTEM`.
- **Sidecar Isolation:** Keep `CGO_ENABLED=0` in the core Go agent. Any GUI, media capture, or specialized native helpers run as **separate sidecar executables** orchestrated over locked-down Windows Named Pipes (`\\.\pipe\...`) or `stdio`. A crash in a UI or remote desktop helper must never crash the core RMM agent.
- **Outbound-Only mTLS Transport:** Persistent bi-directional connection (**gRPC over HTTP/2** or **WebSockets**) secured with **mTLS**. Agents enroll using a one-time organization/site bootstrap token, submit a CSR, and receive a unique client certificate—requiring zero inbound firewall ports on client networks.
- **Control vs. Payload Separation:** Never push heavy installer binaries over the mTLS command channel or through PostgreSQL/Go API memory; offload binary transfers directly to SeaweedFS S3 via short-lived presigned URLs.

---

## 2. Data & Storage Architecture (PostgreSQL + Valkey + SeaweedFS)

Data is partitioned strictly by access pattern, size, and durability requirements:

| Data Domain | Engine | Stored Entities & Rationale |
| :--- | :--- | :--- |
| **Source of Truth (Relational & Text)** | **PostgreSQL** | **Organizations** (`organizations`), **Global Computer Groups** (`computer_groups`), **Org Groups** (`org_groups`), agent group memberships (`agent_group_memberships`, `agent_org_group_memberships`), org/group-bound enrollment tokens (`enrollment_tokens`, `enrollment_token_groups`, `enrollment_token_org_groups`), devices, job state machines, stateful desired-state application assignments (`agent_deployments` with `target_version` & `installed_version`), Windows Update compliance inventory (`agent_update_states`) & stateful patch rollouts (`windows_update_deployments`), custom vendor `.admx`/`.adml` XML bundles (`admx_templates`), reusable ADMX + Registry profiles (`registry_policies`), stateful registry rollouts (`registry_deployments`), normalized endpoint asset & security posture snapshots (`agent_inventories`), monitoring rules (`monitor_rules`), alert & auto-remediation audit trails (`monitor_alerts`), immutable audit logs, **scripts** (`TEXT`), **custom YAML deployment templates** (`TEXT`), and **package metadata** (`version_mode`, `pinned_version`, `upstream_latest_version`, `s3_key`, `sha256`, `size_bytes`, parameter schemas, install flags, detection rules). |
| **Ephemeral & Real-Time State** | **Valkey** | Agent online/offline presence & heartbeats, live 30-second endpoint telemetry (`rmm:telemetry:latest:<id>` + 60-sample ring buffer `rmm:telemetry:series:<id>`), active job dispatch queues, distributed locks/rate limits, and live `stdout`/`stderr` log chunks streamed via Valkey Pub/Sub while jobs execute. |
| **Binary & Heavy Blob Storage** | **SeaweedFS (S3 API)** | Versioned application installers (`packages/{id}/{version}/{filename}` — `.msi`, `.exe`, `.zip`), agent self-update binaries, and oversized failure dumps (e.g., multi-megabyte `msiexec /l*v` verbose logs). |

### Key Storage Design Decisions

1. **Scripts, YAML Templates & ADMX XML Definitions Live in PostgreSQL (Not S3):**
   - Scripts (`.ps1`, `.bat`, `.sh`), custom YAML deployment templates (`.yaml`), and custom Group Policy `.admx`/`.adml` XML bundles are small plain-text payloads (1–250 KB). Storing them directly in PostgreSQL enables single-transaction atomic versioning + `Ed25519` signature updates, full-text/substring search, and zero dual-write consistency bugs.
   - Standard completed script outputs (`stdout`/`stderr`) are persisted to PostgreSQL once a run finishes, while abnormally large verbose installer logs are offloaded to SeaweedFS.
2. **Executable Binaries Live in SeaweedFS (Never PostgreSQL `BYTEA` / `localfs`):**
   - **Avoids Rollout Herd Bottlenecks:** Deploying a 150 MB installer to 500 endpoints simultaneously via PostgreSQL `BYTEA` would pull 75 GB through PostgreSQL connections, evicting hot indexes from `shared_buffers`, bloating WAL/replication/backups, and saturating Go API memory.
   - **Presigned S3 Offload & HTTP `Range` Resume:** PostgreSQL remains the authoritative metadata catalog; when a deployment runs, the Go server verifies authorization against PostgreSQL and issues a short-lived **Presigned `GET` URL** pointing to SeaweedFS. Endpoints download binaries directly from SeaweedFS with built-in HTTP `Range` (`206 Partial Content`) pause/resume support over flaky networks.
3. **Standardize on S3 API from Day 1 (No `localfs` Fallback):**
   - `localfs` lacks native replication, breaks horizontal API scaling, and bolting network filesystems (NFS/GlusterFS) underneath risks kernel `D`-state thread stalls or `rsync` `404` race conditions.
   - Using `aws-sdk-go-v2` against **SeaweedFS** (Go-based, **Apache-2.0** licensed) in both local `docker-compose` development and multi-node production ensures a single battle-tested code path, native rack/DC synchronous replication (`XYZ` replication policy) + async cross-cluster replication, and drop-in compatibility with cloud S3 providers (e.g., Cloudflare R2 / AWS S3) if ever needed.

---

## 3. Technology Stack & Polyglot Boundaries

Go covers ~80% of the platform (entire backend control plane + core endpoint agent). Other languages are used selectively where Go is suboptimal:

| Component | Recommended Language / Tool | Rationale |
| :--- | :--- | :--- |
| **Control Plane, APIs, Scheduler, mTLS Gateway** | **Go** | High concurrency for tens of thousands of persistent mTLS streams, low memory footprint, simple deployment. |
| **Core Endpoint Agent & Watchdog (Phases 0–3)** | **Go (`CGO_ENABLED=0`)** | Single static binary, effortless cross-compilation, strong Win32 syscall & native Registry support (`golang.org/x/sys/windows/registry`). |
| **Relational DB / Ephemeral DB / Object Store** | **PostgreSQL + Valkey + SeaweedFS** | Permissively licensed, high-performance, horizontally scalable storage triad. |
| **Web Console / Technician Dashboard** | **Embedded HTML/JS -> TypeScript (React)** | Zero-dependency embedded 12-view sidebar admin console currently served directly by `rmm-server` (`//go:embed ui.html`); planned migration to React + `xterm.js` + `Monaco Editor` for interactive ConPTY terminals & dense grids. |
| **Windows Patching & Deep COM/WinRT Queries** | **PowerShell / C# Helper** | COM/WinRT APIs (like `Microsoft.Update.Session` or MSIX `PackageManager`) require brittle `IDispatch` pointer handling in Go. Invoking signed PowerShell (`ConvertTo-Json`) or a small C# NativeAOT helper is cleaner and safer. |
| **End-User System Tray & Reboot Prompts** | **C# or Tauri (Rust)** | Go lacks crisp native Windows GUI support. C# (`.NET Framework 4.8` preinstalled or `.NET 8+ NativeAOT`) or Tauri (Rust + built-in Edge WebView2) delivers tiny, DPI-aware native notifications and dialogs. |
| **Remote Desktop Engine** | **RustDesk (Rust, External)** | Leverages an existing mature cross-platform engine as an external managed binary rather than spending 12–18+ months building DirectX capture, hardware video encoding, and UAC/Winlogon handling from scratch. |
| **Future OS Edges (macOS / Anti-Tamper)** | **Swift / C++ (WDK)** | Swift for macOS `EndpointSecurity`/MDM/TCC APIs; C/C++ (or Rust WDK) if kernel-mode tamper protection (`ObRegisterCallbacks` / minifilter) is ever needed, as Go's runtime cannot run in kernel mode. |

---

## 4. Phased Feature Roadmap

### Phase 0: Core Agent Lifecycle, Watchdog & A/B Self-Updater (Implemented)
1. **Enrollment & Provisioning:** Single-binary agent installer accepting a bootstrap token bound to an Organization, Global Computer Groups, and Org Groups to obtain its unique ECDSA P-256 mTLS client certificate and pinned Ed25519 verification key.
2. **Persistent Bi-Directional Channel:** Heartbeat, real-time online/offline presence tracking in Valkey, and server-push job dispatch over TLS 1.3 mTLS WebSockets.
3. **Offline Job Queueing:** Jobs and stateful rollouts dispatched to sleeping/offline endpoints persist in PostgreSQL and execute automatically upon reconnect.
4. **Windows Watchdog & Signed A/B Self-Updater (`internal/agent/updater`, `agent_releases`, `agent_update_deployments`):**
   - Control plane uploads Windows `rmm-agent.exe` binaries to SeaweedFS S3 (`POST /api/v1/agent-releases`), computes SHA-256, and signs `(version, os, arch, sha256)` with the control plane's Ed25519 private key (`pki.SignAgentRelease`).
   - On rollout (`POST /api/v1/agent-updates/deploy`), the agent verifies the Ed25519 signature before downloading, validates SHA-256 into `rmm-agent.exe.slot_b`, and spawns a detached pure-Go updater (`rmm-updater.exe apply-update`) that stops `RMMAgent`, backs up the active binary to `rmm-agent.exe.slot_a`, promotes Slot B, restarts `RMMAgent`, and polls `healthy.json` (written only after live mTLS `MsgAgentHello`) for 45s — automatically rolling back to Slot A on any crash or connection timeout.
   - `EnsureWatchdog` automatically configures Windows SCM Service Failure Recovery Actions (`5s / 15s / 30s` restart, 24h reset) and registers the `RMMAgentWatchdog` 5-minute SYSTEM Scheduled Task (`rmm-agent.exe watchdog`) for stopped/hung/missing-binary recovery.

### Phase 1A: Remote Script Execution Engine (Priority #1)
- **Multi-Shell Support:**
  - Windows PowerShell 5.1 (`powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass`)
  - PowerShell 7 (`pwsh.exe`, including Microsoft Store MSIX package discovery)
  - Command Prompt (`cmd.exe`)
- **Execution Context Switching (`SYSTEM` vs. Active User):**
  - Run administrative tasks as `NT AUTHORITY\SYSTEM`.
  - Run user-context scripts (mapped drives, `HKCU` registry, user prompts) inside the active console session via Win32 token duplication (`WTSEnumerateSessions` + `WTSQueryUserToken` + `CreateProcessAsUser`).
- **Process Tree Isolation & Clean Timeouts:**
  - Assign every spawned script to a **Windows Job Object** (`CreateJobObject` with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) so timeouts or cancellations terminate all child processes cleanly without leaving orphans.
- **Real-Time Output Streaming:**
  - Stream `stdout` and `stderr` chunks live over WebSockets -> Valkey Pub/Sub -> Technician Browser SSE, capture exact exit codes, and persist final output in PostgreSQL.
- **Secrets & Runtime Variables:**
  - Inject tenant/site/device variables and encrypted secrets via ephemeral environment variables—never on the command line (avoiding plaintext leaks in Windows Event ID 4688 process creation logs).
- **Cryptographic Script Signing:**
  - Sign approved scripts stored in PostgreSQL (`Ed25519`) and verify signatures on the agent prior to execution to defend against API/transport compromise.

### Phase 1B: Application Deployment & Software Management (Priority #2)
- **Stateful Desired-State Reconciliation (`agent_deployments`):**
  - Marking an endpoint (or Organization / Group / Org Group) to have an application deployed (`POST /api/v1/deployments` or `POST /api/v1/jobs/deploy`) creates a persistent desired-state assignment (`UNIQUE (agent_id, package_id)`) in PostgreSQL (`pending` -> `in_progress` -> `installed` / `failed`).
  - **Offline-Resilient Connection Trigger:** If an endpoint is offline when assigned, its deployment stays `pending` (`0/3` attempts) and dispatches automatically the moment the agent connects over mTLS WebSocket, serialized one package at a time per host to prevent `msiexec.exe` `1618` collisions.
  - **3-Attempt Bounded Retry:** Failed installation attempts increment `attempts` (`1/3`, `2/3`, `3/3`), retrying automatically on the next connection (or after a short backoff if continuously online), and permanently marking the assignment `failed` after **3 failed attempts** (`POST /api/v1/deployments/{id}/retry` resets attempts for manual retry).
- **Dynamic Upstream Version Discovery, Version Pinning & Stateful Upgrades (`internal/server/catalog/upstream.go`):**
  - **Install Upstream Latest by Default (`version_mode: "latest"`):** Instantiating any built-in or custom YAML template queries the vendor upstream source dynamically (`github_release`, `web_regex`, `json_api`, `winget`, or `auto_url`), streams the latest vendor installer into SeaweedFS (`packages/{id}/{version}/{filename}`), and registers its exact version & SHA-256.
  - **Automatic Inference for Custom Templates Added Later:** Custom YAML templates added without an explicit `upstream:` block automatically infer upstream version discovery & pinning from GitHub release URLs, `winget_id`, `{{version}}` URL macros, HTTP redirect/header inspection, or parent directory listings.
  - **Version Pinning (`version_mode: "pinned"`):** Operators can pin any specific version (e.g., `24.09`) during template instantiation or later on an existing package, resolving the exact release tag/URL template (or passing `--version <pin>` to `winget`) and enforcing exact version alignment (`VersionPinned: true`).
  - **Stateful Fleet Upgrades (`POST /api/v1/packages/{id}/upgrade`):** Checking upstream updates (`POST /api/v1/packages/check-updates`) flags packages with `update_available: true`; upgrading a package streams the new version into SeaweedFS, preserves every endpoint's custom parameter overrides (`params`), transitions assigned `agent_deployments` to `pending` (`installed_version -> target_version`, `attempts = 0`), upgrades online hosts immediately, and upgrades offline hosts on next reconnect.
- **Declarative YAML Template Engine with Installer Inheritance (`extends`):**
  - Deployment templates are authored in pure **YAML** (`.yaml`) rather than hardcoded in Go—combining inline comments, nested detection rules, upstream providers, silent argument arrays, and ordered parameter schemas cleanly without JSON quote noise or INI nesting limitations.
  - Built-in base installer profiles (`msi`, `innosetup`, `nsis`, `winget`, `zip`) and 22 built-in package templates are embedded as **read-only** `.yaml` definitions (`internal/server/catalog/builtin/`), while custom user-authored YAML templates are editable in the Web **YAML Template Studio** and persisted in PostgreSQL (`deployment_templates.yaml_source`).
  - Supports multi-level `extends` inheritance (e.g., `custom-zabbix -> zabbix-agent2 -> msi` or `vscode-system -> innosetup`) with cycle detection, silent-argument merging, inherited parameter overrides, and endpoint macros (`{{device.hostname}}`, `{{device.id}}`, `{{org.id}}`, `{{org.name}}`, `{{device.groups}}`, `{{device.org_groups}}`).
- **Artifact Distribution & Verification:**
  - Download installers directly from **SeaweedFS** via short-lived **presigned S3 URLs** with HTTP `Range` resume support and mandatory **SHA-256 hash verification** against PostgreSQL package metadata prior to execution.
- **Native Windows Installer Handlers & Version-Aware Detection:**
  - **MSI Handler:** Automated `msiexec.exe /i <pkg> /qn /norestart /l*v <log>` wrapper with Windows Installer public property quoting (`KEY="value with spaces"`), MSI exit-code awareness (`0` = success, `3010` = success + reboot required flag, `1618` = another MSI install in progress -> automatic backoff & retry), and automatic SeaweedFS failure-log upload on non-zero exit.
  - **EXE / Archive Handler:** Unattended switches inherited from `innosetup` (`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-`) or `nsis` (`/S`), `.zip` bundle extraction with post-extract PowerShell hooks, and custom success exit codes.
  - **Winget Integration:** Managed `winget` wrapper resolving `DesktopAppInstaller` paths under `SYSTEM` and passing `--version <target>` when `VersionPinned` is active.
  - **Version-Aware Registry Detection (`pkg/versionutil`):** Pre-install checks inspect `DisplayVersion` across 64-bit and 32-bit `Uninstall` keys using `versionutil.SatisfiesTarget(installed, target, pinned)`—skipping only when `installed >= target` (`latest` mode) or `installed == target` (`pinned` mode), so upgrades and re-pinned versions execute automatically without requiring `force_install`.

### Phase 2: Asset Inventory, Monitoring & Auto-Remediation (Implemented)
- **Pure-Go Live Telemetry & Event Watcher (`internal/agent/inventory`, Valkey Ring Buffer):**
  - Agents (`v0.2.0`) sample live CPU (`GetSystemTimes` delta), physical RAM (`GlobalMemoryStatusEx`), fixed-volume disk space (`GetDiskFreeSpaceExW`), uptime (`GetTickCount64`), unexpected stopped Automatic Windows Services (pure-Go `golang.org/x/sys/windows/svc/mgr` with trigger-start/versioned browser-updater allowlisting), and incremental Critical/Error Windows Event Log entries (IDs `7031, 7034, 6008, 1001, 41, 7, 11, 55`) every 30 seconds (`agent.telemetry`), with Linux `/proc` + `Statfs` parity (`inventory_other.go`).
  - Control plane stores latest metrics and a 60-sample rolling sparkline series per endpoint in **Valkey** (`rmm:telemetry:latest:<agentID>`, `rmm:telemetry:series:<agentID>`) with batch `MGET` fleet overview hydration.
- **Deep Asset & Security Posture Inventory (`agent_inventories`, `inventory_scan`):**
  - Collects hardware (manufacturer, model, serial, BIOS, CPU, RAM, IPs, MACs, boot time, uptime), fixed volumes & per-volume BitLocker status, security posture (Microsoft Defender Antivirus, Real-Time Protection, Firewall Domain/Private/Public profiles, TPM Ready, UEFI Secure Boot, UAC, locale-independent Local Administrators via SID `S-1-5-32-544`, Domain & Entra ID `dsregcmd` join state), 64-bit & 32-bit Registry installed software inventory, full SCM Windows service catalog, and recent 24h Critical/Error Event Logs automatically every 6 hours and on demand via `POST /api/v1/inventory/scan`.
- **Scoped Monitor Rules & Real-Time Auto-Remediation (`monitor_rules`, `monitor_alerts`, `internal/server/hub/monitor.go`):**
  - Ships 4 seeded baseline rules (`High CPU > 90%`, `High Memory > 90%`, `Low Disk < 10%` with automatic Windows Temp cleanup script, `Defender Real-Time Protection Disabled`) and supports custom rules scoped globally or by Organization, Global Computer Group, Org Group, or specific Agent across `cpu_pct`, `memory_pct`, `disk_free_pct`, `service_stopped`, `event_log`, `defender_disabled`, and `bitlocker_disabled`.
  - Cooldown-aware alerting automatically triggers **Phase 1A Ed25519-signed scripts**, **Windows service restarts**, or **Phase 1B stateful package deployments**, tracks live remediation job outcomes (`dispatched` -> `succeeded` / `failed`), supports manual acknowledge/resolve/re-run, and auto-resolves open alerts when telemetry/inventory returns to healthy state.
- **REST API & Web Console:**
  - `GET /api/v1/inventory/overview`, `GET /api/v1/agents/{id}/inventory`, `POST /api/v1/inventory/scan`, `GET/POST /api/v1/monitors/rules`, `PUT/DELETE /api/v1/monitors/rules/{id}`, `GET /api/v1/monitors/alerts`, `POST /api/v1/monitors/alerts/{id}/acknowledge`, `POST /api/v1/monitors/alerts/{id}/resolve`, and `POST /api/v1/monitors/alerts/{id}/remediate`, surfaced in the **Inventory & Monitoring** sidebar view (with SVG CPU/RAM sparklines, searchable Software/Services/Event Log tabs, Alerts Feed, and Monitor Rules Studio).

### Phase 3: Windows Patch Management (Implemented)
- **Native Windows Update Agent (WUA) COM Integration (`Microsoft.Update.Session`):**
  - Zero external PowerShell modules (`PSWindowsUpdate`) or WSUS infrastructure required; runs isolated inside a Windows Job Object via `NT AUTHORITY\SYSTEM`, serialized per host (`wuaMu`) to prevent `0x80240016` (`WU_E_OPERATIONINPROGRESS`) collisions, and streams real-time `[wua]` progress over Valkey Pub/Sub -> Browser SSE while emitting structured UTF-8 JSON reports (`agent.winupdate_report`).
- **Continuous & On-Demand Compliance Monitoring (`agent_update_states`):**
  - Agents automatically report Windows Update posture shortly after startup and every 6 hours, or on demand via `POST /api/v1/windows-updates/scan`.
  - Tracks pending updates (`UpdateID`, KB IDs, `MsrcSeverity`, categories, download size, `IsDownloaded`, `IsDriver`, `RebootBehavior`), recent WUA installation history (`QueryHistory`), `wuauserv` service status, Automatic Updates policy, and system reboot-pending indicators (`Microsoft.Update.SystemInfo.RebootRequired`, `CBS\RebootPending`, `Auto Update\RebootRequired`), computing per-host posture (`compliant`, `updates_available`, `security_pending`, `reboot_required`, `unscanned`).
- **Stateful Windows Update Deployments (`windows_update_deployments`):**
  - Approve and deploy updates by specific `update_ids`, `kb_ids`, or `categories` (`security`, `critical`, `definition`, `rollup`, `updates`, `drivers`) with optional `exclude_kb_ids`, `include_drivers`, and `auto_reboot` (`false` by default so reboots are never triggered unannounced).
  - Offline endpoints queue in PostgreSQL (`pending`, `0/3` attempts) and execute automatically upon next mTLS connection, retrying failed attempts up to **3 times** (`max_attempts = 3`) before marking `failed` (`POST /api/v1/windows-updates/deployments/{id}/retry` resets attempts).
- **REST API & Web Console:**
  - `GET /api/v1/windows-updates/overview`, `GET /api/v1/agents/{id}/windows-updates`, `POST /api/v1/windows-updates/scan`, `GET /api/v1/windows-updates/deployments`, `POST /api/v1/windows-updates/deploy`, `POST /api/v1/windows-updates/deployments/{id}/retry`, and `DELETE /api/v1/windows-updates/deployments/{id}`, surfaced in the **Windows Updates** sidebar view (`http://localhost:8090`).

### Phase 3B: ADMX Security Baselines, Browser Policies & Windows Registry Management (Implemented)
- **Authentic Microsoft Group Policy `.admx` / `.adml` XML Engine (`internal/server/admx`):**
  - Parses standard `policyDefinitions` (`.admx`) and `policyDefinitionResources` (`.adml`) XML files—resolving category hierarchies, localized `$(string.*)` names/explanations, `$(presentation.*)` input widgets, `enabledValue`/`disabledValue`, `enabledList`/`disabledList`, `recommended_state` (`enabled` / `disabled`), template `group` (`windows` / `browser` / `custom`), and typed child `<elements>` (`text`, `multiText`, `decimal`, `longDecimal`, `boolean`, `enum`, and `list` numbered/explicit subkeys such as `ExtensionInstallForcelist`, `URLBlocklist`, `HardenedPaths`, and `AttackSurfaceReductionRules`).
  - Ships embedded read-only ADMX + ADML bundles for the **Microsoft Windows Security Baseline** (`windows-security-baseline`, 61 policies across 10 SCT security domains), **Google Chrome** (`google-chrome`), **Microsoft Edge** (`microsoft-edge`), **Mozilla Firefox** (`mozilla-firefox`), and **Brave Browser** (`brave-browser`), plus supports importing arbitrary custom vendor `.admx` + `.adml` files into PostgreSQL (`admx_templates`).
- **Curated One-Click Security Baseline Presets (`internal/server/admx/presets.go`):**
  - Exposes 3 ready-to-apply Microsoft Security Compliance Toolkit baselines via `GET /api/v1/admx/presets`: **Windows 11 Enterprise Workstation Baseline** (`win11-workstation-baseline`, 55 policies -> 87 registry ops), **Windows Server Member Baseline** (`windows-server-member-baseline`, 56 policies -> 88 registry ops), and **High-Security Ransomware, ASR & Browser Hardening** (`strict-ransomware-asr-baseline`, 66 policies -> 112 registry ops).
  - In the GUI, technicians can load a preset in one click, inspect/tweak individual policies with **Recommended Baseline** badges or **Apply Recommended in View**, preview the compiled `.reg` diff, save as a reusable profile, or publish statefully to endpoints/organizations/groups.
- **Arbitrary Windows Registry Key Publishing + Pure-Go Win32 Agent Execution (`internal/agent/winreg`):**
  - Publish arbitrary `set_value`, `create_key`, `delete_value`, and `delete_key` operations across `HKLM`, `HKCU`, `HKCR`, and `HKU` (`REG_SZ`, `REG_EXPAND_SZ`, `REG_DWORD`, `REG_QWORD`, `REG_MULTI_SZ`, `REG_BINARY`, and `WOW6432Node`) using pure-Go `golang.org/x/sys/windows/registry` (`CGO_ENABLED=0`) with read-back verification—no `reg.exe` or PowerShell subprocesses spawned.
  - Automatically resolves `HKCU` from the Session 0 `NT AUTHORITY\SYSTEM` service to the active logged-in desktop user's SID (`WTSQueryUserToken` -> `HKEY_USERS\<SID>`).
- **Stateful 3-Attempt Rollouts & `.reg` Export (`registry_policies`, `registry_deployments`):**
  - Combine Windows Security Baseline policies, browser ADMX policies, and custom registry keys into reusable profiles, preview/export standard `Windows Registry Editor Version 5.00` (`.reg`) files, and publish statefully across online and offline Windows hosts (`max_attempts = 3`).

### Phase 4: Live Remote Troubleshooting (Implemented)
- **Interactive Remote Shell (Pure-Go Windows ConPTY, `internal/agent/terminal`):**
  - Invokes Windows Pseudo Console APIs (`CreatePseudoConsole`, `ResizePseudoConsole`, `ClosePseudoConsole`, `UpdateProcThreadAttribute` with `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE`) directly via `golang.org/x/sys/windows` (`CGO_ENABLED=0`, zero external dependencies), with Linux/POSIX shell parity (`terminal_other.go`).
  - Bridged full-duplex from the Technician Browser WebSocket (`GET /api/v1/agents/{id}/terminal/ws?shell=powershell|cmd|pwsh|bash&cols=...&rows=...`) through the mTLS Agent Hub (`term.open` / `term.input` / `term.resize` / `term.output` / `term.closed`) with automatic teardown on disconnect and audit logging (`agent.terminal_open`).
- **Zero-Interruption Backstage Tools (`internal/agent/backstage`, `internal/server/api/live.go`):**
  - **Live Task Manager (`GET .../backstage/processes`, `POST .../backstage/processes/{pid}/kill`):** Pure-Go Win32 `CreateToolhelp32Snapshot`, `QueryFullProcessImageNameW`, `psapi.GetProcessMemoryInfo`, `ProcessIdToSessionId`, and token SID lookup (PID, PPID, Name, Memory MB, Threads, Session, User, ExePath), safeguarding kernel PIDs (`<= 4`) and `rmm-agent.exe`.
  - **Live Services Manager (`GET .../backstage/services`, `POST .../backstage/services/{name}/{start|stop|restart}`):** Pure-Go Win32 Service Control Manager (`svc/mgr`) with built-in safeguard refusing to stop/restart `RMMAgent`.
  - **Remote File Browser (`GET .../backstage/files`, `.../files/download`, `POST .../files/upload`, `POST .../files/mkdir`, `DELETE .../files`):** Lists logical drives with free/total capacity, browses directories, previews text files inline (256 KiB cap), downloads/uploads files up to 8 MiB atomically, creates folders, and blocks deletion of protected OS roots (`C:\`, `C:\Windows`, `C:\Program Files\RMMAgent`, etc.).
- **Managed Remote Desktop (RustDesk JIT UI):**
  - Inline **RustDesk Zero-Standing-Password JIT** panel inside **Live Troubleshooting** displaying Peer ID, triggering ephemeral 32-character OTP rotation (`POST /api/v1/agents/{id}/rustdesk-jit`), copyable OTP, and one-click `rustdesk://<PeerID>` native client launch.

### Phase 5: Enterprise OIDC / SSO, RBAC & Governance (Implemented)
- **Standards-Compliant Pure-Go OIDC / SSO (`internal/server/auth`, `oidc_providers`, `valkey/auth.go`):**
  - Automatic OIDC Discovery (`/.well-known/openid-configuration`), Authorization Code Flow with **PKCE `S256`** (RFC 7636), atomic one-time `state` + `nonce` stored in Valkey (`GetDel` replay protection), and live JWKS `RS256`/`RS384`/`RS512` + `ES256`/`ES384`/`ES512` signature verification with automatic key-rotation refresh.
  - Best-effort `/userinfo` enrichment, nested claim path extraction (`groups`, `roles`, `realm_access.roles`, or custom dot-paths), Group -> RBAC Role precedence (`admin > operator > viewer > default_role/deny`), and Just-In-Time (JIT) user provisioning (`users`).
  - Built-in **Test Discovery & JWKS** probe (`POST /api/v1/auth/providers/test-discovery`), UI presets for **Keycloak**, **Authentik**, **Microsoft Entra ID**, and **Okta**, plus declarative environment-variable bootstrap (`RMM_OIDC_*`).
- **Break-Glass Local Auth & 3-Tier RBAC (`internal/server/api/auth_middleware.go`):**
  - PBKDF2-HMAC-SHA256 (210,000 iterations) break-glass local admin (`admin@rmm.local`, auto-bootstrapped on first start or via `RMM_ADMIN_PASSWORD`), Valkey-backed `HttpOnly; SameSite=Lax` session cookies + `Authorization: Bearer` support, and toggleable strict enforcement (`auth_settings.enforce_auth` or `RMM_AUTH_ENFORCE=true`).
  - Role enforcement across all Technician API endpoints: **`admin`** (full control), **`operator`** (operational endpoints & peer approvals; blocked from OIDC/user/settings/org/token/release mutations), and **`viewer`** (strictly read-only; blocked from all mutations and interactive ConPTY terminals).
- **Two-Person (4-Eyes) Script Approval Gate (`script_approval_requests`):**
  - When enabled (`require_script_approval`), scripts targeting `>= script_approval_min_targets` endpoints or any bulk Org/Group selector are held (`202 Accepted`) with a SHA-256 script fingerprint until a **different** technician reviews and approves (`POST /api/v1/approvals/{id}/approve`) — strictly rejecting self-approval (`403 Forbidden`) and signing/dispatching via Ed25519 only upon peer sign-off.
- **Immutable Audit Log Viewer (`GET /api/v1/audit-logs`):**
  - Searchable, filterable governance audit trail recording logins, failed logins, OIDC provider changes, RBAC user changes, script approval requests/decisions, job dispatches, and agent enrollments.
- **Deferred Non-Windows Expansion:**
  - *Linux (`systemd`/`apt`/`dnf`) and macOS (`launchd`/MDM/PPPC) agent feature parity are intentionally deferred while Windows RMM capabilities are prioritized.*

### Phase 5B: Tenant Active Directory Integration & JIT AD User Provisioning (Implemented)
- **Per-Tenant Active Directory Integration (`tenant_ad_configs`):**
  - Automatically detects Domain Controllers (`Win32_ComputerSystem.DomainRole >= 4`) and domain-joined servers inside each tenant Organization via agent inventory, designating an online DC (or configured domain-joined server) as that tenant's zero-inbound-firewall AD Connector over outbound mTLS.
  - Runs Ed25519-signed AD Discovery (`ActiveDirectory` module with automatic `.NET System.DirectoryServices` ADSI/LDAP fallback) to enumerate Forest, Domain DN, Site, Organizational Units, and Security Groups per tenant.
- **Just-In-Time (JIT) AD Privileged Users for RDP & RPC Server Role Management (`jit_ad_sessions`):**
  - Provisions ephemeral, time-bounded Active Directory accounts inside a dedicated tenant OU (e.g., `OU=RMM-JIT-Users,DC=...`) with scoped Windows Server role group memberships (`Remote Desktop Users`, `Server Operators`, `DNSAdmins`, `DHCP Administrators`, `Backup Operators`, `Domain Admins`, or custom tenant AD groups) for Kerberos-authenticated RDP and RPC/MMC/WinRM administration.
  - **Zero Plaintext Password Persistence:** Complex random passwords are injected via ephemeral `RMM_JIT_PASS` env vars (never CLI args, never PostgreSQL) and held only in short-lived Valkey keys with audited reveal & manual burn.
  - **Defense-in-Depth Expiration & Scoping:** Sets native AD `AccountExpirationDate` (enforced by AD KDC even if the RMM server is offline), supports optional AD `LogonWorkstations` scoping to restrict RDP/RPC to selected target servers, enforces optional Four-Eyes approval for Tier-0 groups (`Domain Admins` / `Enterprise Admins`), and automatically revokes/deletes (or disables) accounts via the control-plane reconciler upon TTL expiry or manual revocation.

### Phase 5C: Local Endpoint User & LAPS Management (Planned — Separate Feature)
- Dedicated management of **local** Windows accounts (workgroup/standalone endpoints, local group membership auditing, and LAPS local Administrator password rotation), intentionally kept separate from Active Directory JIT user provisioning.

### Phase 6: Active Directory Management Module & BitLocker AD Integration (Planned)
Builds directly on Phase 5B's zero-inbound-firewall **Per-Tenant Outbound-mTLS DC Connector** (`tenant_ad_configs`, Ed25519-signed `ActiveDirectory` + `.NET System.DirectoryServices` ADSI/LDAP execution) to turn the console into a complete multi-tenant Active Directory & BitLocker management plane:
- **Directory Object & Identity Lifecycle (Per-Tenant):**
  - **AD Users:** Search and browse directory users by OU/status; create and edit attributes (`displayName`, `userPrincipalName`, `mail`, `department`, `manager`, `accountExpirationDate`); unlock locked-out accounts; enable/disable accounts; perform audited password resets (ephemeral Valkey delivery, never persisted in PostgreSQL); run guided user offboarding (disable account, reset password, strip security group memberships, move to Disabled OU); and detect stale, inactive, or `PasswordNeverExpires` accounts.
  - **AD Security & Distribution Groups:** Browse and manage group memberships, inspect recursive/nested group membership trees, and monitor **Tier-0 / Privileged Group Drift** (`Domain Admins`, `Enterprise Admins`, `Schema Admins`, `Backup Operators`, `DNSAdmins`, `Account Operators`) alongside Phase 5B ephemeral JIT sessions.
  - **Organizational Units (OUs) & Computer Objects:** Interactive OU tree view with object move support; correlate enrolled RMM `agents` with their AD `computer` objects (`distinguishedName`, `operatingSystem`, `lastLogonTimestamp`, `userAccountControl`, Windows LAPS AD attributes); highlight **AD-joined computers missing the RMM agent** (coverage gap discovery); and disable/clean up stale computer objects.
- **BitLocker Setup & Active Directory Recovery Key Integration (`msFVE-RecoveryInformation`):**
  - **Expanded BitLocker ADMX & Policy Setup (Phase 3B Integration):** Extend `windows-security-baseline.admx` (`SOFTWARE\Policies\Microsoft\FVE`) beyond existing `BitLockerEncryptionMethod` (XTS-AES-256) and `BitLockerRequireStartupAuth` (TPM) to include full AD DS escrow policies (`OSActiveDirectoryBackup`, `OSRequireActiveDirectoryBackup`, `OSActiveDirectoryInfoToStore`, `OSRecoveryPassword`, plus Fixed/Removable Drive AD backup enforcement) so domain endpoints cannot enable BitLocker without first escrowing their recovery password to Active Directory.
  - **End-to-End Orchestrated BitLocker Provisioning:** Provide a guided per-endpoint / per-Org / per-OU BitLocker setup workflow that validates TPM readiness and domain join from `agent_inventories`, applies the FVE ADMX profile, runs Ed25519-signed `Enable-BitLocker` (`TpmProtector` / `TpmAndPinProtector` + `RecoveryPasswordProtector`), invokes `Backup-BitLockerKeyProtector` to push the 48-digit recovery password into AD DS (`msFVE-RecoveryInformation`), and verifies the resulting AD object via the tenant's DC Connector.
  - **Audited AD Recovery Key Retrieval & Rotation (`msFVE-RecoveryInformation`):** Query `msFVE-RecoveryInformation` child objects under each AD computer object (`msFVE-RecoveryPassword`, `msFVE-VolumeGuid`, recovery key ID, `whenCreated`) live via the tenant's DC Connector—surfaced both on the AD Computer detail drawer and directly inside **Inventory & Monitoring -> Storage Volumes & BitLocker**—with strict RBAC, optional Four-Eyes approval, short-lived Valkey reveal (never storing plaintext recovery passwords in PostgreSQL), immutable `audit_logs` on every access, and one-click **Backup / Rotate Recovery Key** actions.
  - **Continuous BitLocker + AD Escrow Compliance (Phase 2 Integration):** Cross-reference endpoint BitLocker state (`agent_inventories.bitlocker_encrypted` / `bitlocker_os_status` and the `bitlocker_disabled` monitor rule) against live AD `msFVE-RecoveryInformation` metadata to distinguish **Encrypted & Escrowed in AD**, **Encrypted — Missing AD Recovery Key** (auto-remediable via `Backup-BitLockerKeyProtector`), and **Unencrypted**, while keeping non-domain/workgroup endpoints cleanly separated from AD DS escrow (matching the Phase 5C local-vs-AD boundary).
- **Group Policy (GPO) & AD DS Infrastructure Health:**
  - **GPO Visibility & Backup:** Enumerate tenant GPOs, OU links, enforcement/block-inheritance flags, WMI filters, and endpoint RSOP (`gpresult`) diagnostics alongside Phase 3B ADMX policies; archive versioned GPO backups directly to SeaweedFS S3.
  - **AD DS Health & Recovery:** Monitor FSMO role holders, DC replication status (`Get-ADReplicationPartnerMetadata` / `repadmin`), SYSVOL/DFSR health, and `dcdiag` alerts through the Phase 2 monitoring engine, plus restore accidentally deleted AD objects via the **Active Directory Recycle Bin**.

---

## 5. Remote Desktop Integration Blueprint (RustDesk)

Rather than building a custom screen-capture/codec stack from scratch, the RMM leverages **RustDesk** as an externally orchestrated tool, directly dogfooding Phase 1's deployment and scripting capabilities.

### Architecture & Just-In-Time (JIT) Security Flow
1. **Self-Hosted Relay Infrastructure:** Deploy RustDesk's lightweight open-source server binaries (`hbbs` rendezvous/ID server and `hbbr` relay server) alongside the RMM control plane with mandatory keypair enforcement (`-k _`).
2. **Automated Onboarding (via Phase 1B & 1A):**
   - Store the official unmodified RustDesk MSI in SeaweedFS and silently deploy it (`msiexec /i rustdesk.msi /qn`).
   - Apply the self-hosted server configuration string (`rustdesk.exe --config <config_string>`).
   - Capture the endpoint's Peer ID (`rustdesk.exe --get-id`) and store it in PostgreSQL on the device record.
3. **Zero-Standing-Password JIT Brokering:**
   - Keep unattended static passwords disabled/rotated at rest (or keep the `RustDesk` Windows service stopped when idle).
   - When a technician clicks **Remote Control** in the RMM dashboard:
     1. The Go control plane verifies RBAC permissions and writes an immutable audit log entry in PostgreSQL.
     2. The Go agent ensures the RustDesk service is running and sets a random 32-character ephemeral password (`rustdesk.exe --password <OTP>`).
     3. The dashboard invokes the `rustdesk://<PeerID>` URI handler on the technician's workstation.
     4. Upon session disconnect (or after a short connection TTL), the Go agent rotates/clears the password.

### Operational & Licensing Notes
- **AGPL-3.0 Clean-Room Boundary:** Both the RustDesk client and OSS server (`hbbs`/`hbbr`) are **AGPL-3.0**. Deploying **unmodified** RustDesk binaries, running unmodified `hbbs`/`hbbr` containers, and interacting strictly via external CLI arguments (`--config`, `--get-id`, `--password`) and `rustdesk://` URIs keeps the proprietary Go RMM codebase separate without triggering AGPL copyleft disclosure. Forking/modifying RustDesk source code (e.g., for custom branding) requires releasing the modified RustDesk fork under AGPL-3.0 or purchasing a commercial RustDesk license.
- **Technician UX:** Uses the native local RustDesk desktop client launched via `rustdesk://` URI rather than a browser tab, providing proper multi-monitor fullscreen and OS shortcut capture (`Alt+Tab`, `Win+R`).
- **Windows CLI Quirk:** `rustdesk.exe` is compiled with the Windows GUI subsystem flag, so interactive `cmd.exe` calls suppress `stdout` unless piped (`rustdesk.exe --get-id | more`). Invoking it from Go as `SYSTEM` using `exec.Command` with `StdoutPipe()` attaches an anonymous pipe automatically and captures the service-level Peer ID cleanly.

---

## 6. YAML Template System, Upstream Discovery, Pinning & Upgrades

### Pure YAML Definition, Inheritance (`extends`) & Upstream Version Discovery (`upstream`)
Templates live as pure `.yaml` documents defining inheritance, installer profiles, upstream version providers, detection rules, and typed parameter schemas:

```yaml
slug: 7zip
extends: msi
name: 7-Zip (64-bit MSI)
version: "26.06"
category: Utilities
description: High-compression file archiver (64-bit MSI).
download_url: https://www.7-zip.org/a/7z2606-x64.msi
filename: 7z2606-x64.msi
upstream:
  provider: web_regex
  check_url: https://www.7-zip.org/download.html
  version_regex: 'href="a/7z\d+-x64\.msi"[\s\S]{0,200}?7-Zip\s+([0-9]+\.[0-9]+)'
  download_url_template: https://www.7-zip.org/a/7z{{version_compact}}-x64.msi
  filename_template: 7z{{version_compact}}-x64.msi
detection_rule:
  type: registry_uninstall
  display_name_contains: 7-Zip
```

### Upstream Providers & Automatic Inference for Custom Templates
All **22 built-in package templates** include live-verified `upstream:` definitions (`github_release`, `web_regex`, `json_api`, `winget`, `auto_url`), and **any custom YAML template added later without an `upstream:` block** automatically infers upstream discovery:
- **GitHub Releases (`github_release`):** Auto-inferred from any `https://github.com/<owner>/<repo>/releases/...` URL (queries `/releases/latest` with fallback to `/releases?per_page=15` when a tag is created before binaries finish uploading, and resolves exact historical tags when pinned).
- **Winget (`winget`):** Queries live Microsoft `winget-pkgs` manifests for the latest semantic version and passes `--version <pin>` when pinned.
- **JSON API & Web Regex (`json_api`, `web_regex`):** Dot-path JSON extraction (`releases.0.version`, Chrome VersionHistory API, VS Code update API) and semantic-maximum regex scanning across vendor download pages/directories, with `{{version}}`, `{{version_compact}}`, `{{version_major_minor}}`, and `{{version_underscores}}` URL templates for pinning.
- **Generic Vendor URLs (`auto_url`):** Auto-inferred for custom HTTP/HTTPS `download_url` templates—inspects HTTP redirects, `Content-Disposition`, and parent directory listings to find newer upstream releases and synthesizes a `{{version}}` template for pinning.

### Read-Only Built-In Profiles (`internal/server/catalog/builtin/`)
- **Base Installer Profiles (`kind: installer`):** `msi`, `innosetup`, `nsis`, `winget`, `zip`
- **22 Built-In Package Blueprints (`kind: package`):**
  - **Monitoring & ITSM:** `glpi-agent` (`msi`), `zabbix-agent2` (`msi`), `windows-exporter` (`msi`), `wazuh-agent` (`msi`)
  - **Web Browsers:** `firefox-esr` (`msi`), `google-chrome` (`msi`)
  - **Developer Tools & Scripting:** `vscode-system` (`innosetup`), `git` (`innosetup`), `notepadplusplus` (`nsis`), `powershell-7` (`msi`)
  - **Remote Access, Networking & Security:** `rustdesk` (`msi`), `putty` (`msi`), `wireguard` (`msi`), `keepassxc` (`msi`)
  - **Utilities, Productivity, PDF & Media:** `7zip` (`msi`), `everything` (`msi`), `greenshot` (`innosetup`), `sharex` (`innosetup`), `drawio` (`msi`), `sumatrapdf` (`exe`), `vlc` (`msi`), `audacity` (`msi`)

Built-in `.yaml` templates enforce `read_only: true` in both the Web **YAML Template Studio** (`http://localhost:8090`) and REST API (`HTTP 403` on `PUT`/`DELETE`). Technicians can click **Clone as Custom** to derive editable custom YAML templates stored in PostgreSQL.

### Upstream, Pinning & Stateful Upgrade REST API
- `GET /api/v1/templates/{slug}/upstream?version=<optional_pin>&refresh=true` — Resolve live upstream latest version or test resolving a pinned version for any built-in or custom template.
- `POST /api/v1/templates/{slug}/instantiate` — Instantiate a package in SeaweedFS using live upstream discovery by default (`{"version_mode":"latest"}`) or pinned to an exact version (`{"version_mode":"pinned","pinned_version":"24.09"}`).
- `GET /api/v1/packages/{id}/upstream?refresh=true` & `POST /api/v1/packages/check-updates` — Check one or all catalog packages concurrently against upstream vendor releases and compute `update_available`.
- `POST /api/v1/packages/{id}/upgrade` — Upgrade a package to upstream latest or re-pin it to a specific version, stream the new artifact into SeaweedFS (`packages/{id}/{version}/{filename}`), preserve per-endpoint `params`, and statefully roll out the upgrade across assigned endpoints (plus any optional `agent_ids`, `org_ids`, `group_ids`, or `org_group_ids`).

---

## 7. ADMX Security Baselines, Browser Policies & Registry Key Management

### Built-In Windows Security Baseline ADMX (`internal/server/admx/builtin/windows-security-baseline.admx`)
- **`windows-security-baseline`** (`group: "windows"`, **61 policies across 10 Microsoft Security Compliance Toolkit domains**):
  1. **Account, Credential Protection & LSASS:** Credential Guard, LSASS RunAsPPL, WDigest plaintext password prevention, HVCI/Memory Integrity, SAM/LSA anonymous enumeration restrictions, NTLMv2 enforcement.
  2. **User Account Control (UAC) & Logon Security:** Admin Approval Mode, UAC Secure Desktop, UAC elevation prompt behavior, Cached Logon limit, Machine Inactivity Lockout.
  3. **Windows LAPS (Local Admin Password Solution):** Password backup destination (AD/Entra), password length/complexity/age, post-authentication actions.
  4. **Microsoft Defender Antivirus & Exploit Guard (ASR):** Real-Time Protection, Cloud/MAPS + PUA protection, Attack Surface Reduction (ASR) rules, Network Protection, Controlled Folder Access.
  5. **SmartScreen, CredSSP, RPC & Exploit Mitigation:** Explorer & Edge SmartScreen, CredSSP Oracle Remediation, RPC unauthenticated client restrictions, SEHOP.
  6. **Network, SMB, LLMNR, NetBIOS & Hardened UNC:** Disable SMBv1 server/client, require SMB client/server signing, disable LLMNR, disable NetBIOS/mDNS/WPAD, Hardened UNC Paths (`\\*\NETLOGON`, `\\*\SYSVOL`).
  7. **Windows Defender Firewall (Domain, Private & Public):** Enforce Domain, Private, and Public firewall profiles and inbound default-block actions.
  8. **PowerShell, WinRM & Command-Line Auditing:** PowerShell Script Block Logging, Module Logging, Transcription, Command-Line Process Auditing (Event ID 4688), WinRM Basic Auth / Unencrypted Traffic block.
  9. **Remote Desktop Services (RDP) Hardening:** Require NLA, High encryption, block password saving, disable drive/COM/clipboard redirection, idle/disconnected session timeouts.
  10. **BitLocker, Removable Media, AutoPlay & OS Hardening:** BitLocker OS drive recovery backup & TPM enforcement, Disable AutoPlay/AutoRun, block non-admin Print Spooler driver installation (Point and Print / PrintNightmare), Windows Telemetry & Advertising ID controls.
- **One-Click Security Baseline Presets (`GET /api/v1/admx/presets`):**
  - `win11-workstation-baseline` — **Windows 11 Enterprise Workstation Baseline** (55 policy selections -> 87 Win32 registry ops).
  - `windows-server-member-baseline` — **Windows Server Member Baseline** (56 policy selections -> 88 Win32 registry ops).
  - `strict-ransomware-asr-baseline` — **High-Security Ransomware, ASR & Browser Hardening** (66 policy selections -> 112 Win32 registry ops).

### Built-In Browser ADMX Templates (`internal/server/admx/builtin/`)
- **`google-chrome`** (`group: "browser"`, 18 policies, `Software\Policies\Google\Chrome` — Startup & Homepage, Privacy/Incognito, Safe Browsing, DNS-over-HTTPS, Password Manager, Force-Installed/Blocked/Allowed Extensions, URL Blocklist/Allowlist).
- **`microsoft-edge`** (`group: "browser"`, 17 policies, `Software\Policies\Microsoft\Edge` — Startup, Microsoft Defender SmartScreen, InPrivate/Sidebar/Copilot, Tracking Prevention, Sleeping Tabs, Extension & URL Controls).
- **`mozilla-firefox`** (`group: "browser"`, 14 policies, `Software\Policies\Mozilla\Firefox` — Enterprise Windows Root Store, Telemetry/Pocket/Sync controls, DNS-over-HTTPS, Homepage, Extension Force-Install & Website Filter).
- **`brave-browser`** (`group: "browser"`, 10 policies, `Software\Policies\BraveSoftware\Brave` — Disable Tor, Brave Rewards, Crypto Wallet, Brave VPN, Leo AI Chat, Incognito & Extension/URL Controls).
- **Custom Vendor `.admx` / `.adml` Uploads (`group: "custom"`):** Upload any standard Group Policy `.admx` + `.adml` XML pair via `POST /api/v1/admx/templates` or the **+ Import .admx / .adml** modal in the **Security & ADMX Policies** view.

### REST API Endpoints
- `GET /api/v1/admx/templates` & `GET /api/v1/admx/templates/{slug}` — List and inspect parsed ADMX categories, policies, `group`, `recommended_state`, and typed element schemas.
- `GET /api/v1/admx/presets` — List built-in one-click Microsoft Windows Security Baseline presets and their pre-populated policy selections.
- `POST /api/v1/admx/templates` & `DELETE /api/v1/admx/templates/{slug}` — Import or remove custom `.admx`/`.adml` XML bundles (`403 Forbidden` for built-in templates).
- `POST /api/v1/registry/preview` — Compile ADMX policy selections + arbitrary registry operations into deterministic Win32 operations and a downloadable `.reg` export.
- `GET /api/v1/registry/policies`, `POST /api/v1/registry/policies`, `GET /api/v1/registry/policies/{id}`, `DELETE /api/v1/registry/policies/{id}` — Save and manage reusable ADMX + Registry profiles.
- `GET /api/v1/registry/deployments`, `POST /api/v1/registry/deploy`, `POST /api/v1/registry/deployments/{id}/retry`, `DELETE /api/v1/registry/deployments/{id}` — Stateful per-endpoint publishing (`pending` -> `in_progress` -> `applied` / `failed`, max 3 attempts, automatic execution on reconnect).

---

## 8. Organizations, Global Computer Groups & Org Groups

The platform separates fleet classification into three complementary layers managed via the **Organizations & Groups** view (`http://localhost:8090`) and REST API:

1. **Organizations (`organizations`) — Individual Businesses / Tenants:**
   - Every enrolled endpoint belongs to exactly one Organization (`agents.org_id`).
   - Deleting an Organization is safeguarded (`409 Conflict` if it is the last organization or still has assigned endpoints).
2. **Global Computer Groups (`computer_groups`) — Cross-Organization Types of Computer:**
   - Many-to-many classification (`agent_group_memberships`) shared across all businesses (bootstrapped with `Workstations`, `Laptops`, `Servers`, `Virtual Machines`, and `Kiosks & POS`, all editable/deletable).
   - Preserved automatically if an endpoint is reassigned to a different Organization.
3. **Org Groups (`org_groups`) — Organization-Scoped Types of Computer:**
   - Many-to-many classification (`agent_org_group_memberships`) scoped strictly to a single Organization (`UNIQUE (org_id, name)` — so multiple businesses can each have their own `"Finance Workstations"` or `"Branch Servers"` org group).
   - **Tenant Isolation Integrity:** Assigning an `org_group_id` from Organization B to an endpoint in Organization A is rejected; transferring an endpoint from Organization A to Organization B atomically clears its previous Organization A org groups.
4. **Org & Group-Bound Enrollment Tokens:**
   - `POST /api/v1/tokens` accepts `org_id`, `default_group_ids`, and `default_org_group_ids` so newly enrolled endpoints land directly in the intended Organization, Global Computer Groups, and Org Groups.
5. **Unified Fleet Targeting Across All RMM Actions:**
   - `POST /api/v1/jobs/script`, `POST /api/v1/deployments`, `POST /api/v1/packages/{id}/upgrade`, `POST /api/v1/windows-updates/scan`, `POST /api/v1/windows-updates/deploy`, `POST /api/v1/registry/deploy`, and `POST /api/v1/inventory/scan` all accept any combination of `agent_ids`, `org_ids`, `group_ids`, and `org_group_ids`.
   - Passing both `org_ids` and `group_ids` intersects them (e.g., *"all `Servers` inside `Acme Corp`"*), unioned with any explicit `agent_ids` and `org_group_ids`.
   - Parameterized YAML package deployments automatically interpolate `{{org.name}}`, `{{device.groups}}`, and `{{device.org_groups}}` alongside `{{device.hostname}}`, `{{device.id}}`, and `{{org.id}}`.

### REST API Endpoints
- `GET/POST /api/v1/organizations`, `GET/PUT/DELETE /api/v1/organizations/{id}`, `GET /api/v1/organizations/{id}/groups`
- `GET/POST /api/v1/groups`, `PUT/DELETE /api/v1/groups/{id}`
- `GET/POST /api/v1/org-groups` (optional `?org_id=...`), `PUT/DELETE /api/v1/org-groups/{id}`
- `GET /api/v1/agents` (supports `?org_id=...&group_id=...&org_group_id=...`), `PATCH /api/v1/agents/{id}` (updates `org_id`, `group_ids`, `org_group_ids`)
- `GET/POST /api/v1/tokens`, `DELETE /api/v1/tokens/{id}` (revoke)

---

## 9. Technician Web Console Layout

The embedded zero-CDN Technician Web Console (`internal/server/api/ui.html`, served at `http://localhost:8090`) uses a modern 256px left navigation sidebar, a sticky top context bar (selected targets pill, quick enrollment token copy pill, and Refresh button), sub-tabbed workflows, and a unified collapsible slide-up **Live Job Output Terminal Drawer** accessible from every view:

| Sidebar View | Purpose & Sub-Workflows |
| :--- | :--- |
| **Endpoints & Fleet** | Fleet KPI strip, Organization / Global Group / Org Group filters, live online/offline endpoint selection, quick agent classification modal, and one-click jump actions. |
| **Organizations & Groups** | Sub-tabs for **Organizations**, **Global Computer Groups**, **Org Groups**, and **Enrollment Tokens** (org/group pre-binding). |
| **Remote Scripting** | Multi-shell script runner (`PowerShell 5.1`, `PowerShell 7`, `cmd.exe`, `bash`), `SYSTEM` vs `Active User` execution context, ephemeral env vars, and quick snippets. |
| **Software & Deployments** | Sub-tabs for **App Catalog & Upstream Updates** (live upstream discovery, version pinning, one-click upgrades), **Custom Uploads**, and **Stateful Rollouts** (`pending`/`in_progress`/`installed`/`failed` with retry). |
| **YAML Template Studio** | Split-pane browser and YAML editor for built-in (read-only + Clone) and custom deployment templates with inheritance preview and live upstream probe. |
| **Security & ADMX Policies** | Sub-tabs for **ADMX Policy Studio** (Windows OS Security vs Enterprise Browsers vs Custom ADMX switcher, left Category sidebar, 1-Click Baseline Preset cards, Recommended Baseline badges & "Apply Recommended in View"), **Custom Registry Keys**, **Saved Profiles & `.reg` Preview**, and **Policy Rollouts**. |
| **Live Troubleshooting** | Endpoint selector with **RustDesk JIT** panel and 4 zero-interruption sub-tabs: **Interactive Terminal (ConPTY)** (`PowerShell 5.1`, `cmd.exe`, `PowerShell 7`, `bash`), **Task Manager** (live processes + End Task), **Services** (Start/Restart/Stop), and **File Browser** (drives, preview, download, upload, mkdir, delete). |
| **Inventory & Monitoring** | Sub-tabs for **Asset Inventory & Telemetry** (fleet security/disk KPIs, SVG live CPU/RAM sparkline, hardware/BitLocker/Defender/Local Admin posture, searchable Software/Services/Event Log inspector, on-demand scans), **Alerts & Auto-Remediation Feed** (acknowledge, resolve, manual re-run), and **Monitor Rules Studio** (threshold + script/service/package remediation builder). |
| **Windows Updates** | Fleet patch compliance overview, per-host pending KBs & reboot-pending badges, on-demand WUA scans, and stateful patch rollout queue. |
| **Jobs & Activity** | Unified job history, status filters, exit codes, and one-click replay in the bottom Live Output Terminal Drawer. |
| **Auth, OIDC & Governance** | Top-bar identity pill + Sign-In Modal and 4 sub-tabs: **OIDC / SSO Providers** (with 1-click Keycloak/Authentik/Entra/Okta presets, Redirect URI copy & live Discovery/JWKS probe), **Users, Roles & Security Policy**, **Two-Person Script Approvals** queue, and **Immutable Audit Logs**. |
| **Active Directory & JIT** | Sub-tabs for **JIT AD Sessions (RDP / RPC)** (Server Role presets, custom AD groups, optional `LogonWorkstations` scoping, Tier-0 4-Eyes approval, audited ephemeral password reveal/burn + RDP/MMC/WinRM copy snippets, extend & revoke) and **Tenant Active Directory Connectors** (per-org DC/server connector selection, JIT OU & TTL policy, live AD Discovery). |

---

## 10. Enterprise OIDC / SSO, RBAC & Four-Eyes Governance

### Configuring an OIDC / SSO Provider (UI or Environment Variables)
1. Register the RMM callback URI in your Identity Provider (Keycloak, Authentik, Microsoft Entra ID, Okta, or Google Workspace):
   ```text
   http://<rmm-host>:8090/api/v1/auth/oidc/callback
   ```
   *(Behind a TLS reverse proxy, `X-Forwarded-Proto` and `X-Forwarded-Host` are honored automatically, or set an explicit `Redirect URL` on the provider.)*
2. Configure via **Auth, OIDC & Governance -> OIDC / SSO Providers** (use **Test Discovery** to verify `/.well-known/openid-configuration` + JWKS keys live), **or** bootstrap declaratively via environment variables on `rmm-server`:
   - `RMM_OIDC_ISSUER` (e.g. `https://idp.company.com/realms/corp`)
   - `RMM_OIDC_CLIENT_ID` / `RMM_OIDC_CLIENT_SECRET` *(optional for public PKCE clients)*
   - `RMM_OIDC_NAME`, `RMM_OIDC_SLUG`, `RMM_OIDC_REDIRECT_URL`, `RMM_OIDC_SCOPES`
   - `RMM_OIDC_GROUP_CLAIM` (default `groups`; use `realm_access.roles` for Keycloak)
   - `RMM_OIDC_ADMIN_GROUPS`, `RMM_OIDC_OPERATOR_GROUPS`, `RMM_OIDC_VIEWER_GROUPS` (comma-separated)
   - `RMM_OIDC_DEFAULT_ROLE` (`viewer`, `operator`, `admin`, or `deny`)
   - `RMM_AUTH_ENFORCE=true` (enables strict `401`/`403` RBAC on startup; defaults to `false` for convenient local development)
   - `RMM_ADMIN_EMAIL` (default `admin@rmm.local`) & `RMM_ADMIN_PASSWORD` (random break-glass password generated and logged once on first startup if unset)

### REST API Endpoints (Phase 5)
- `GET /api/v1/auth/status`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`
- `GET /api/v1/auth/oidc/{id}/login` (accepts provider UUID or slug), `GET /api/v1/auth/oidc/callback`
- `GET/POST /api/v1/auth/providers`, `PUT/DELETE /api/v1/auth/providers/{id}`, `POST /api/v1/auth/providers/test-discovery`
- `GET/POST /api/v1/auth/users`, `PUT/DELETE /api/v1/auth/users/{id}`
- `GET/PUT /api/v1/auth/settings`
- `GET /api/v1/approvals`, `POST /api/v1/approvals/{id}/approve`, `POST /api/v1/approvals/{id}/reject`
- `GET /api/v1/audit-logs` (`?q=&actor=&action=&target_type=&org_id=&limit=`)

### REST API Endpoints (Phase 5B — Tenant Active Directory & JIT AD)
- `GET /api/v1/jit-ad/presets` — Built-in Windows Server role presets (`server_admin_rdp_rpc`, `dns_dhcp_admin`, `backup_storage_admin`, `domain_admin_tier0`)
- `GET /api/v1/jit-ad/configs`, `GET/PUT /api/v1/organizations/{id}/ad-config`, `POST /api/v1/organizations/{id}/ad-config/discover`
- `GET/POST /api/v1/jit-ad/sessions`, `POST /api/v1/jit-ad/sessions/{id}/{approve|reject|reveal|burn|extend|revoke}`
