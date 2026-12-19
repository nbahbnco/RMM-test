# Technician Console — Tab-by-Tab Functional Guide

This guide explains **what every tab, sub-tab, and key action in the IBM Carbon v11 web console (`web/src/views/`) does under the hood** — how requests flow through `rmm-server`, PostgreSQL, Valkey, SeaweedFS S3, and the outbound-mTLS `rmm-agent`.

For module-level internals, see the linked docs in [docs/README.md](../README.md).

---

## Global Chrome (Always Visible)

Provided by `web/src/components/CarbonShell.tsx`:

- **Top Header Bar:**
  - **Quick Enrollment Token Copy:** Copies the first active (non-revoked) organization enrollment token to the clipboard for rapid agent onboarding.
  - **Theme Toggle (`g10` ↔ `g100`):** Switches between IBM Carbon Light (`g10`) and Dark (`g100`) themes (persisted in browser storage).
  - **Language Switcher (`en` ↔ `es`):** Cycles the UI locale (`web/src/i18n/`) and persists the choice via `POST /api/v1/ui/prefs` (`users.locale` when signed in).
  - **Global Refresh:** Re-fetches agents, orgs, groups, tokens, jobs, and server metadata from the REST API.
  - **Live Job Output Drawer Toggle:** Opens/closes the bottom slide-up drawer backed by Server-Sent Events (SSE) / Valkey Pub/Sub so `stdout`/`stderr` streams live from any dispatched job.
  - **Sign In / Sign Out:** Opens the auth modal (local break-glass admin or configured OIDC SSO provider). In Open Mode (auth not enforced), all endpoints are reachable without signing in.
- **Persistent Left Sidebar (16 views in 5 groups):** Displays live badges for online/total endpoints, org count, active remote-support endpoints, and job count.
- **RBAC Scoping:** When authentication is enabled, non-global users restricted via `allowed_org_ids` only see and act on endpoints, scripts, jobs, packages, policies, LAPS/BitLocker records, and AD objects belonging to their allowed organizations.

---

## 1. Fleet & Tenancy

### 1.1 Endpoints & Fleet (`EndpointsView.tsx`)
The main roster of enrolled devices.

- **Filtering & Search:** Filter by organization, online/offline state, or free-text search (hostname, org, OS version, active user, agent ID). Online presence comes from Valkey heartbeats; device metadata comes from PostgreSQL (`agents`).
- **Classify / Edit Modal (`PATCH /api/v1/agents/{id}`):** Moves an endpoint between organizations and updates its **Global Computer Group** and **Org Group** memberships so targeting rules immediately reflect the change.
- **Batch Selection:** Check one or more endpoints (stored in `ConsoleContext.selectedAgentIds`) and jump straight to **Remote Scripting**, **Software & Deployments**, **Windows Updates**, or **Inventory & Monitoring** with those targets pre-selected.
- **Row Quick Actions:** Open **Live Troubleshooting** directly for that endpoint, inspect its inventory, or edit its classification.

*Under the hood:* `server/hub`, `server/db`, `agent/client`, `agent/sysinfo`.

### 1.2 Organizations & Groups (`OrgsGroupsView.tsx`)
Multi-tenant hierarchy and onboarding tokens, split across 4 sub-tabs:

- **Organizations:** Create, edit, and delete MSP customer/business tenants (`POST/PATCH/DELETE /api/v1/organizations`). Deletion is refused while enrolled agents remain attached.
- **Global Computer Groups:** Cross-tenant device classes (e.g., `Workstations`, `Laptops`, `Servers`, `Virtual Machines`, `Kiosks & POS`) used to target policies/updates uniformly across orgs.
- **Organization Groups:** Tenant-scoped sub-groups (e.g., `Finance`, `Branch-Madrid`) belonging to one organization (`POST /api/v1/organizations/{id}/groups` or `/api/v1/groups`).
- **Enrollment Tokens:** Mint and revoke bootstrap tokens bound to an organization and optional default Global/Org Groups. When `rmm-agent.exe install` presents a token, the server verifies the token, signs the agent's CSR with the internal Root CA, pins the Ed25519 script-signing key on the agent, and auto-assigns the bound org/groups.

*Under the hood:* `server/db`, `agent/config`, `shared/pki`.

---

## 2. Automation & Policies

### 2.1 Remote Scripting (`ScriptsView.tsx`)
Execute ad-hoc or saved scripts across selected endpoints, orgs, or groups (`POST /api/v1/jobs/script`).

- **Saved Script Library:** Create/edit/reuse scripts stored as `TEXT` in PostgreSQL with atomic versioning and **Ed25519 signatures**.
- **Shell & Execution Context:** Supports PowerShell 5.1, PowerShell 7 (`pwsh`), `cmd.exe`, and `bash`, running as either **`SYSTEM`** or **`active_user`** (`WTSQueryUserToken` + `CreateProcessAsUser`).
- **Ephemeral Secrets:** Optional secret environment variables are passed only inside the live job envelope (redacted from `jobs.payload` in PostgreSQL).
- **Four-Eyes Approval Gate:** When enabled for high-risk actions or restricted operators, dispatch pauses in `pending` state until a second authorized operator approves it in **OIDC & Authentication → Script Approvals**.
- **Live Output & Offline Queueing:** Every dispatch creates a `jobs` row and streams chunks over Valkey Pub/Sub → SSE into the bottom **Live Job Output Drawer**. Offline agents receive queued jobs automatically on reconnect. On Windows, scripts run inside a **Job Object** so timeouts kill the entire process tree.

*Under the hood:* `server/api`, `shared/protocol`, `shared/pki`, `agent/executor`.

### 2.2 Software & Deployments (`SoftwareDeploymentsView.tsx`)
Desired-state application management across 3 sub-tabs:

- **Packages:** Upload custom `.msi`/`.exe`/`.zip` installers directly to **SeaweedFS S3** via presigned URLs, track SHA-256 checksums, view **upstream version discovery** status, configure **version pinning** (`version_mode: "pinned"` vs. latest), and launch one-click **stateful upgrade rollouts** (`POST /api/v1/packages/{id}/upgrade`).
- **Deployments:** Monitors the per-endpoint state machine (`pending → downloading → installing → installed / failed`) in `agent_deployments` with up to 3 bounded retries and manual **Retry** / **Delete** controls. Offline or newly enrolled endpoints auto-deploy assigned packages on connect.
- **Built-in Catalog:** Browse the pre-packaged YAML blueprints shipped with the server and instantiate them into **Packages** with one click.

*Under the hood:* `server/catalog`, `server/storage`, `agent/installer`, `shared/versionutil`.

### 2.3 YAML Template Studio (`TemplateStudioView.tsx`)
Author, validate, and test reusable YAML installer templates stored in PostgreSQL (`/api/v1/templates`).

- **Inheritance & Preview:** Templates can extend base blueprints (e.g., `extends: msi`). Clicking **Preview / Validate** calls `POST /api/v1/templates/preview` to resolve inheritance chains, silent flags, detection rules, and installer types without saving.
- **Built-in vs. Custom:** Built-in templates are read-only; saving a new slug or editing a custom template validates and stores it atomically (`POST/PUT /api/v1/templates`). Custom templates can automatically infer upstream version checks where supported.

*Under the hood:* `server/catalog`, `shared/versionutil`.

### 2.4 ADMX Templates (`AdmxTemplatesView.tsx`)
Browse and deploy authentic Windows Group Policy `.admx`/`.adml` definitions across 3 sub-tabs:

- **ADMX Policy Builder:** Select a built-in bundle (Chrome, Edge, Firefox, Brave, Windows Security Baseline) or upload custom `.admx`/`.adml` XML files (`POST /api/v1/admx/templates`), configure individual policies and presentation widgets, and preview the compiled registry operations (plus `.reg` export).
- **Saved Policies:** Store reusable ADMX policy profiles in PostgreSQL for repeated assignment to organizations or groups.
- **Deployments:** Track per-endpoint rollout status with 3-attempt bounded retries. The agent applies keys natively via `golang.org/x/sys/windows/registry` (handling WOW6432 views and mapping `HKCU` from Session 0 into the active user's `HKEY_USERS\<SID>` hive) and reads values back to verify compliance.

*Under the hood:* `server/admx`, `agent/winreg`.

### 2.5 Registry Editor (`RegistryEditorView.tsx`)
Manage arbitrary Windows Registry keys/values without writing `.admx` XML, across 3 sub-tabs:

- **Operation Builder:** Compose batches of `set`/`delete` operations across `HKLM`, `HKCU`, `HKCR`, or `HKU` (`REG_SZ`, `REG_EXPAND_SZ`, `REG_DWORD`, `REG_QWORD`, `REG_MULTI_SZ`, `REG_BINARY`), including optional 32-bit WOW64 view targeting and subkey clearing for list-style policies.
- **Saved Policies:** Save reusable operation batches as named profiles in PostgreSQL and export `.reg` previews.
- **Deployments:** Push profiles to target endpoints/groups and track verification results per host.

*Under the hood:* `server/admx`, `agent/winreg`.

---

## 3. Security & Compliance

### 3.1 Security Baselines (`SecurityBaselinesView.tsx`)
Opinionated hardening built on top of the ADMX engine, across 3 sub-tabs:

- **Baseline Configurator:** Fetches the built-in **Microsoft Windows Security Baseline** catalog (`GET /api/v1/baselines/catalog`, 61 policies across 10 SCT domains) and one-click presets (e.g., Workstation/Server/Strict). Customize individual policy toggles and call `POST /api/v1/baselines/compile` to preview the exact `.reg` output before deploying.
- **Saved Baselines:** Persist configured baseline snapshots for repeatable fleet hardening.
- **Deployments:** Track stateful rollout and compliance per endpoint.

*Under the hood:* `server/admx`, `agent/winreg`.

### 3.2 Windows Updates (`WindowsUpdatesView.tsx`)
Patch compliance and WUA orchestration across 2 main sub-tabs (plus an endpoint detail modal):

- **Endpoint Compliance:** Displays each host's last scan time, pending update counts (Security/Critical/Total), and reboot-pending indicator backed by `agent_update_states`. Trigger on-demand scans or open the endpoint detail modal to inspect **Pending Updates** and **Recent History**.
- **Rollout Deployments:** Dispatch stateful 3-attempt patch installations (`windows_update_deployments`) targeting specific KBs, UpdateIDs, or categories, with opt-in `auto_reboot`. The agent runs native WUA COM (`Microsoft.Update.Session`) inside an isolated PowerShell helper.

*Under the hood:* `server/api`, `agent/winupdate`.

### 3.3 Active Directory & JIT (`JitAdView.tsx`)
Zero-standing-privilege ephemeral Active Directory accounts via outbound-mTLS DC/member-server agents (zero inbound LDAP ports, zero stored domain admin passwords), across 2 sub-tabs:

- **JIT Sessions:** Request temporary AD accounts using role presets (`/api/v1/jit-ad/presets`: e.g., `Remote Desktop Users`, `Server Operators`, `DNSAdmins`, `DHCP Administrators`, `Domain Admins`) with native AD `AccountExpirationDate` and optional `LogonWorkstations` scoping. High-privilege (Tier-0) requests require 4-Eyes approval. Once provisioned, technicians use the audited **One-Time Reveal** (served from Valkey) and **Burn** actions; expired sessions are automatically revoked.
- **Tenant AD Connector Config:** Configure the designated DC/member-server connector agent and default OUs per organization (`/api/v1/organizations/{id}/ad-config`) and run **Discover** (`/ad-config/discover`) to enumerate the forest, domain DN, OUs, and groups automatically.

*Under the hood:* `server/ad`, `server/valkey`, `agent/executor`.

### 3.4 Endpoint Security & AD (`EndpointSecurityAdView.tsx`)
Standalone endpoint security and full AD directory management across 3 sub-tabs. Encrypted hosts display a compact **`DiskEncryptionBadge`** directly beside the hostname.

- **Local Users & LAPS:** Scans local Windows accounts and administrator groups per endpoint (`/local-users/scan`), enables lifecycle actions (`create`, `enable`, `disable`, `reset_password`, `add_to_group`, `remove_from_group`), configures per-org **Local LAPS** policies (`/local-laps-policy`), rotates local admin passwords (`/local-laps/rotate`), and provides audited AES-GCM/Valkey **one-time password reveal** (`/local-laps/reveal`).
- **BitLocker & Escrow:** Shows per-volume encryption status (with `DiskEncryptionBadge` for encrypted hosts), triggers enable/scan/key-rotation actions, syncs **Active Directory `msFVE-RecoveryInformation` escrow records** (`/api/v1/ad/bitlocker/sync`), and gates recovery-key reveals behind RBAC/audit logging (`/api/v1/ad/bitlocker/escrow/{id}/reveal`).
- **Active Directory Directory:** Syncs and browses domain Users, Groups, OUs, Computers, and privileged-group baselines (`/api/v1/ad/directory`), performs user actions (`/api/v1/ad/users/action`), and manages downloadable **GPO Backups** (`/api/v1/ad/gpo-backups`).

*Under the hood:* `server/localusers`, `server/bitlocker`, `server/ad`, `server/valkey`.

---

## 4. Remote Support & Observability

### 4.1 Live Troubleshooting (`LiveTroubleshootingView.tsx`)
Zero-interruption real-time tools bound to a selected online endpoint, across 4 sub-tabs plus an inline **RustDesk JIT** panel:

- **Interactive Terminal (ConPTY):** Full-duplex `@xterm/xterm` terminal bridged over WebSocket (`GET /api/v1/agents/{id}/terminal/ws`) to Windows `CreatePseudoConsole` (zero CGO) for PowerShell 5.1, `cmd.exe`, PowerShell 7, or Bash.
- **Task Manager:** Live process snapshot (`/backstage/processes`) via `CreateToolhelp32Snapshot` + `GetProcessMemoryInfo` with CPU/RAM sorting and **Kill Process** (`/backstage/processes/{pid}/kill`).
- **Services:** Live SCM service list (`/backstage/services`) with `start`/`stop`/`restart` actions and safeguards preventing accidental termination of `RMMAgent`.
- **File Browser:** Browse drives and directories (`/backstage/files`), preview text files, download files, upload up to 8 MiB, create folders (`/mkdir`), and delete non-protected paths.
- **RustDesk JIT Panel:** Generates a short-lived Ed25519-signed one-time password (`/rustdesk-jit`), launches directly via `rustdesk://` URI with the self-hosted relay key, and supports manual or **automatic instant atomic single-fire OTP scrubbing** (`/rustdesk-jit/scrub` and `/api/audit/conn` disconnect hook).

*Under the hood:* `agent/terminal`, `agent/backstage`, `server/hub`, `shared/rustdesk`.

### 4.2 Inventory & Monitoring (`InventoryMonitoringView.tsx`)
Fleet telemetry, asset discovery, and automated remediation across 3 main sub-tabs (plus a 5-tab Endpoint Detail modal):

- **Asset Inventory:** Combines live 30 s native telemetry (CPU/RAM/disk ring buffer in Valkey) with full asset snapshots in PostgreSQL (`agent_inventories`). Hostnames display a compact **`DiskEncryptionBadge`** when BitLocker/disk encryption is enabled. **Security Posture** intentionally hides healthy defaults (TPM, UAC, Defender, Realtime AV, Secure Boot) and surfaces **deviation-only warnings**. Trigger ad-hoc scans via `POST /api/v1/inventory/scan` (forces a fresh deep WMI/CIM capture).
  - **Endpoint Detail Modal (5 tabs):**
    1. **Hardware & Security:** Core model/serial/CPU/OS/domain/IP summary, deviation-only security posture tags, and local administrators (SID `S-1-5-32-544`).
    2. **Deep Hardware:** Shows the **24 h-cached** WMI/CIM physical asset snapshot (motherboard, BIOS release date, asset tag, DIMMs + empty slot count, physical disks & health status, IP-enabled NICs with gateway/DNS/DHCP/link speed, GPUs, EDID monitors, laptop battery wear %, printers, USB peripherals with VID/PID, and Hyper-V local VMs). Bogus OEM serials are stripped automatically.
    3. **Disks:** Per-volume free/total capacity and BitLocker status.
    4. **Software:** Searchable installed applications from 64-bit and WOW6432 `Uninstall` hives.
    5. **Events:** Recent critical/error System & Application Event Log entries (Levels 1–2).
- **Alerts:** Real-time stream of triggered `monitor_alerts` with acknowledge/resolve actions and auto-recovery tracking.
- **Monitor Rules:** CRUD editor for org/group-scoped `monitor_rules` (including 4 built-in defaults) with configurable cooldowns and auto-remediation actions (`restart_service`, Ed25519-signed `script`, or stateful `package` deployment).

*Under the hood:* `agent/inventory`, `server/valkey`, `server/db`.

### 4.3 Jobs & Activity (`JobsView.tsx`)
Searchable, sortable ledger of every dispatched job across the fleet (script runs, inventory scans, package installs, update installs, registry/baseline rollouts, BitLocker/LAPS/AD actions).

- Click any job row to open its full `stdout`/`stderr` output inside the bottom **Live Job Output Drawer** (replays persisted logs for completed jobs or attaches live via SSE for running jobs).

*Under the hood:* `server/hub`, `server/api`, `server/valkey`, `server/db`.

---

## 5. Configuration

### 5.1 OIDC & Authentication (`AuthGovernanceView.tsx`)
Access control, SSO, approvals, and compliance logging across 4 sub-tabs:

- **Settings & OIDC:** Toggle enforcement mode (`Open Mode` vs. strict RBAC), configure OIDC/SSO providers (PKCE `S256`, JWKS `RS*`/`ES*`, group/claim → role mapping), and run **Test Discovery** (`/.well-known/openid-configuration`). Configured OIDC providers also power **RustDesk SSO passthrough** (`/api/login-options`, `/api/oidc/auth`, `/api/oidc/auth-query`).
- **Users:** Manage local accounts (PBKDF2-SHA256) and JIT-provisioned OIDC users, assign 3-tier roles (`admin`/`operator`/`viewer`), and scope access with **`allowed_org_ids`**.
- **Script Approvals:** Two-person (Four-Eyes) review queue for pending high-risk script executions and Tier-0 JIT AD requests (`approve`/`reject`).
- **Audit Logs:** Searchable, immutable ledger of sensitive console and API actions (logins, script dispatches, approvals, LAPS/BitLocker/JIT reveals, policy changes).

*Under the hood:* `server/auth`, `server/api`, `server/valkey`.

### 5.2 Console & Server Settings (`SettingsView.tsx`)
Operator preferences and downloadable enrollment/relay artifacts:

- **Appearance & Language:** Switch Carbon theme (`g10` Light / `g100` Dark) and console language (`en` / `es`, persisted server-side via `/api/v1/ui/prefs` when signed in).
- **Auth Summary:** Shows active enforcement mode, enabled OIDC provider count, and current signed-in identity with a shortcut to **OIDC & Authentication**.
- **PKI & Enrollment:** Displays the default active enrollment token with one-click copy and serves the internal **Root CA certificate** (`GET /api/v1/ca.pem`).
- **Built-in Agent Binaries & WiX MSI:** Lists SHA-256 checksums, sizes, versions, and direct downloads for the bundled **WiX Windows MSI** (`/api/v1/agent-installer/windows/amd64`) and matching Windows/Linux agent binaries (`/api/v1/agent-binary/{os}/{arch}`).
- **Self-Hosted RustDesk Relay (`hbbs`/`hbbr`) & Bundled Installer:** Displays relay status, Ed25519 public key (`id_ed25519.pub`), encoded `--config` string, **API Server URL** (audit, instant post-disconnect OTP scrub, read-only RBAC address book), one-click `rustdesk://config/…` launcher for the technician's local client, and the bundled RustDesk MSI download.

*Under the hood:* `shared/rustdesk`, `shared/pki`, `server/api`.

---

## See Also

- [docs/README.md](../README.md) — system architecture diagram and module index
- [shared/protocol.md](protocol.md) — signed WebSocket envelope & job contracts
- [shared/rustdesk.md](rustdesk.md) — self-hosted relay, sidecar MSI, JIT OTP, API subset & OIDC passthrough
- [agent/inventory.md](../agent/inventory.md) — 30 s telemetry, 6 h scans & 24 h-cached deep WMI/CIM queries
- [design/translations.md](../design/translations.md) — Carbon SPA `en`/`es` i18n architecture
