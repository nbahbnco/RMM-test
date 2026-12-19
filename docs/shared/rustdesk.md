# Module: RustDesk Integration — Self-Hosted Relay, Bundled Sidecar Installer & Direct JIT Launch

**Locations:**
- Self-hosted relay containers: `deploy/docker-compose.yml` (`rustdesk-hbbs`, `rustdesk-hbbr`), `ci/docker-compose.ci.yml`
- Control plane relay & URI builder: `internal/server/rustdesk/config.go`, `internal/server/rustdesk/config_test.go`, `cmd/rmm-server/main.go`
- Bundled MSI embedding & download endpoint: `internal/server/agentbin/agentbin.go`, `scripts/build-server.sh`, `Dockerfile`
- Agent bundled auto-installer & sidecar resolver: `internal/agent/rustdesk/rustdesk.go`, `rustdesk_windows.go`, `rustdesk_other.go`, `cmd/rmm-agent/main.go`
- Agent Peer ID discovery: `internal/agent/sysinfo/sysinfo_windows.go`, `internal/agent/sysinfo/sysinfo_other.go`
- Control plane API & storage: `internal/server/api/handlers.go` (`handleGetRustDeskConfig`, `handleDownloadRustDeskInstaller`, `handleEnroll`, `handleRustDeskJIT`), `internal/server/db/store.go`
- Isolated sidecar fork recipe (AGPL-3.0): `third_party/rustdesk-fork/README.md`, `apply-rmm-sidecar.py`, `build-fork.sh`
- Console UI: `web/src/views/LiveTroubleshootingView.tsx`, `web/src/views/SettingsView.tsx`
- Live CI verification: `ci/run-vm-ci.py`, `ci/smoke_api.py` (`--verify-rustdesk`)

---

## Architecture Overview

RMM treats **RustDesk** as an isolated sidecar remote-desktop engine orchestrated over CLI and deep-link URIs, keeping the Go agent `CGO_ENABLED=0` and preserving a clean **AGPL-3.0** boundary:

1. **Self-hosted Rendezvous & Relay (`hbbs` + `hbbr`):** Both `deploy/docker-compose.yml` and `ci/docker-compose.ci.yml` run pinned `rustdesk/rustdesk-server` containers (`hbbs -r <host>:21117 -k _` and `hbbr -k _`), enforcing encrypted keypair-only connections. `rmm-server` dynamically reads `id_ed25519.pub` from the shared volume (`RMM_RUSTDESK_KEY_FILE`).
2. **Bundled Agent Installer:** `./scripts/build-server.sh` (and `Dockerfile`) embeds either an isolated sidecar fork MSI (`rmm-rustdesk-windows-amd64.msi`) or the pinned SHA-256-verified upstream MSI (`rustdesk-windows-amd64.msi`) directly into `rmm-server` via `//go:embed assets`. **The GitHub release pipeline (`.github/workflows/release.yml`) always bundles the pinned upstream MSI** — the sidecar fork build was removed from CI; `third_party/rustdesk-fork/build-fork.sh` remains an opt-in *local* recipe for teams that want the isolated `RMMRustDesk` side-by-side install (dropping its MSI into `internal/server/agentbin/assets/` before building flips the server to `X-RustDesk-Sidecar: true`). During `rmm-agent.exe enroll` + `rmm-agent.exe install`, the agent receives the relay config and MSI URL, downloads the MSI over TLS 1.3 pinned to `ca.crt`, verifies `X-RustDesk-SHA256`, silently installs it, applies `--config <encoded_relay_cfg>`, and starts the service.
3. **Side-by-Side Coexistence (Isolated Fork Support):** Both the agent (`internal/agent/rustdesk`) and the server (`handleRustDeskJIT`) prefer `C:\Program Files\RMMRustDesk\rmm-rustdesk.exe` (service `RMMRustDesk`) over vanilla `C:\Program Files\RustDesk\rustdesk.exe` (service `RustDesk`). If the server embeds `rmm-rustdesk-windows-amd64.msi` (`X-RustDesk-Sidecar: true`), `rmm-agent.exe install` installs it alongside any pre-existing vanilla RustDesk installation.
4. **Direct Launch with Host, Key & Ephemeral OTP:** Triggering a JIT session rotates a random 32-hex-char OTP over mTLS (redacting `RMM_RD_OTP` to `***REDACTED***` in PostgreSQL `jobs.payload`) and returns a direct deep-link URI:
   ```text
   rustdesk://<peer_id>@<host>?key=<url_encoded_pub_key>&password=<ephemeral_otp>
   ```
   plus a one-click technician client setup link (`rustdesk://config/<config_string>`).

```mermaid
sequenceDiagram
    participant Tech as Technician Browser (Console)
    participant Srv as rmm-server (:8090 / :8443)
    participant HBBS as rustdesk-hbbs / hbbr (:21115-21119)
    participant Ag as rmm-agent (SYSTEM)
    participant RD as RMMRustDesk / RustDesk Service

    Note over Srv,HBBS: 0. Relay Bootstrap
    HBBS->>HBBS: Generate id_ed25519 + id_ed25519.pub (-k _ enforced)
    Srv->>HBBS: Read id_ed25519.pub (RMM_RUSTDESK_KEY_FILE) & compute --config string

    Note over Ag,RD: 1. Bundled Enrollment & Auto-Install
    Ag->>Srv: POST /api/v1/enroll (mTLS bootstrap)
    Srv-->>Ag: EnrollResponse { rustdesk_host, rustdesk_key, rustdesk_config, rustdesk_installer_url }
    Ag->>Srv: GET /api/v1/rustdesk/installer/windows/amd64 (pinned ca.crt + X-RustDesk-SHA256)
    Ag->>RD: msiexec /i rustdesk-bundle.msi /qn /norestart
    Ag->>RD: rustdesk --config <config_string> & sc start (RMMRustDesk|RustDesk)
    RD->>HBBS: Register Peer ID over self-hosted relay

    Note over Ag,Srv: 2. Passive Peer ID Discovery (Hello + 25s Heartbeat)
    Ag->>RD: (rmm-rustdesk|rustdesk).exe --get-id
    Ag->>Srv: agent.heartbeat { rustdesk_id }

    Note over Tech,RD: 3. Direct-Launch JIT Session (Zero Standing Password)
    Tech->>Srv: POST /api/v1/agents/{id}/rustdesk-jit
    Srv->>Srv: Generate 32-hex OTP + Ed25519-sign PS script + redact OTP in jobs.payload
    Srv->>Ag: job.dispatch (live Env: RMM_RD_OTP, RMM_RD_CFG)
    Srv-->>Tech: 200 OK { launch_uri: "rustdesk://id@host?key=...&password=...", config_uri, ephemeral_otp }
    Ag->>RD: --config $env:RMM_RD_CFG & --password $env:RMM_RD_OTP
    Tech->>Tech: Click "Launch Direct (Host + Key + OTP)"
```

---

## Key Components

### 1. Self-Hosted Relay Containers (`hbbs` & `hbbr`)
- **`deploy/docker-compose.yml`:** Runs `rustdesk-hbbs` (`21115/tcp`, `21116/tcp`, `21116/udp`, `21118/tcp`) and `rustdesk-hbbr` (`21117/tcp`, `21119/tcp`) from a pinned `rustdesk/rustdesk-server@sha256:...` digest, sharing volume `rmm_rustdesk:/root`. `rmm-server` mounts `rmm_rustdesk:/etc/rustdesk-server:ro` with `RMM_RUSTDESK_HOST=${RMM_PUBLIC_HOST}` and `RMM_RUSTDESK_KEY_FILE=/etc/rustdesk-server/id_ed25519.pub`.
- **`ci/docker-compose.ci.yml`:** Mirrors `hbbs` and `hbbr` into the isolated `rmmci` stack, mounting `${RMM_CI_RUSTDESK_DIR}` so the host CI `bin/rmm-server` reads the generated keypair automatically.
- **Dynamic Key Reload (`internal/server/rustdesk/config.go`):** `Manager.Config()` reads `RMM_RUSTDESK_KEY_FILE` on demand if not yet cached, so `rmm-server` does not fail if `hbbs` generates `id_ed25519.pub` a few seconds after startup.

### 2. Config Encoding & Direct-Launch URIs (`internal/server/rustdesk/config.go`)
- **`--config` encoding:** Compact JSON `{"host":"...","relay":"...","key":"...","api":""}` → unpadded standard Base64 (`base64.RawStdEncoding`) → reversed character-by-character.
- **Technician client configuration deep link:** `rustdesk://config/<config_string>`.
- **Direct session launch URI:**
  - Self-hosted relay active: `rustdesk://<peer_id>@<host>?key=<url_encoded_key>&password=<otp>`
  - Fallback (no relay host/key): `rustdesk://<peer_id>?password=<otp>`

### 3. Bundled Installer & Agent Auto-Setup (`internal/agent/rustdesk/`)
- **Server staging (`scripts/build-server.sh`, `Dockerfile`):**
  1. If `internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi` exists, embeds the isolated sidecar fork (`X-RustDesk-Sidecar: true`).
  2. Otherwise downloads pinned `rustdesk-1.5.3-x86_64.msi`, verifies its SHA-256, and embeds it as `rustdesk-windows-amd64.msi` (`X-RustDesk-Sidecar: false`).
- **Agent install (`cmd/rmm-agent/main.go`):**
  - `rmm-agent.exe install` (`--with-rustdesk=true` by default; pass `--with-rustdesk=false` to skip, or `--require-rustdesk` to fail hard on error) automatically downloads the MSI from `GET /api/v1/rustdesk/installer/windows/amd64` using the enrolled `ca.crt`, verifies `X-RustDesk-SHA256`, runs silent `msiexec /i ... /qn /norestart CREATESTARTMENUSHORTCUTS=N CREATEDESKTOPSHORTCUTS=N`, applies `--config`, and starts the service.
  - `rmm-agent.exe install-rustdesk --dir <stateDir>` runs the same flow standalone.
  - Side-by-side detection: probes `HEAD /api/v1/rustdesk/installer/windows/amd64` for `X-RustDesk-Sidecar: true`; if vanilla RustDesk is already installed and the server ships the sidecar MSI, it installs `RMMRustDesk` alongside vanilla RustDesk without touching the user's installation.

### 4. JIT Password Rotation & Secret Redaction (`POST /api/v1/agents/{id}/rustdesk-jit`)
1. **RBAC:** Allowed for `admin` and `operator`; blocked for `viewer`.
2. **Ephemeral OTP:** Generates 16 random bytes via `crypto/rand` (32 hex chars).
3. **Dual-Path Signed Script:** Prefers `C:\Program Files\RMMRustDesk\rmm-rustdesk.exe` (`RMMRustDesk` service), falling back to `C:\Program Files\RustDesk\rustdesk.exe` (`RustDesk` service). Re-applies `$env:RMM_RD_CFG` if configured, starts the service, rotates `--password $env:RMM_RD_OTP`, and outputs `RUSTDESK_SVC=...` and `RUSTDESK_ID=...`.
4. **At-Rest OTP Redaction:** `jobs.payload` persisted in PostgreSQL stores `"RMM_RD_OTP": "***REDACTED***"` while the live payload dispatched over mTLS carries the ephemeral OTP.

### 5. Isolated Sidecar Fork Recipe (`third_party/rustdesk-fork/`)
- `apply-rmm-sidecar.py` idempotently patches an upstream `rustdesk/rustdesk` checkout:
  - `libs/hbb_common/src/config.rs`: `APP_NAME` → `RMMRustDesk` (isolates Windows service name, `%AppData%\RMMRustDesk\config`, and `\\.\pipe\RMMRustDesk\*` IPC pipes)
  - `Cargo.toml` + `res/msi/*.wxs`: binary `rmm-rustdesk.exe`, install folder `C:\Program Files\RMMRustDesk\`, and distinct WiX `UpgradeCode` GUID `9A6F3B12-7E4C-4B61-A53E-84D1F0C92E77` so Windows Installer never collides with vanilla RustDesk.
- `build-fork.sh` clones a pinned upstream tag, applies the patch, builds the Windows MSI, and copies it to `internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi`.
- **AGPL-3.0:** Distribute the exact patched source/script under AGPL-3.0 whenever distributing a compiled sidecar MSI.

### 6. Console UI (`LiveTroubleshootingView.tsx` & `SettingsView.tsx`)
- **Settings → Self-Hosted RustDesk Relay:** Shows relay status, copyable `id_ed25519.pub` key, API server URL (`RMM_RUSTDESK_API_URL`), copyable `--config` string (including `"api"`), one-click `rustdesk://config/...` technician client setup button, and bundled MSI metadata (`Sidecar Fork` vs `Standard MSI`, SHA-256, download link).
- **Live Troubleshooting → RustDesk JIT Session:** Displays Peer ID, relay host/key, auto-scrub expiry time, **Launch Direct (Host + Key + OTP)** (`launch_uri`), **Configure Local Client** (`config_uri`), **Copy OTP**, **Copy Relay Key**, **Copy CLI Command**, and **Scrub OTP Now** (`POST /api/v1/agents/{id}/rustdesk-jit/scrub`).

### 7. RustDesk Client API Subset (`internal/server/api/rustdesk_api.go`)
Setting `RMM_RUSTDESK_API_URL` (defaults to `http://<RMM_PUBLIC_HOST>:<adminPort>`) embeds `"api"` inside generated `--config` strings and `rustdesk://config/...` URIs, enabling three capabilities on top of OSS `hbbs`/`hbbr`:

- **Session & File-Transfer Audit + Instant Post-Disconnect OTP Scrub:**
  - `POST /api/audit/conn` logs `rustdesk.conn_new`, `rustdesk.conn_close`, and `rustdesk.conn_update` into `audit_logs`. When `action == "close"` matches an enrolled agent with an active JIT OTP timer, `ScrubScheduler.Cancel` atomically fires an immediate throwaway-password rotation (`system:rustdesk-disconnect`) so duplicate close events scrub once and idle endpoints cannot be spammed.
  - `POST /api/audit/file` logs `rustdesk.file_transfer` events (direction, path, metadata).
  - Fallback TTL auto-scrub: `POST /api/v1/agents/{id}/rustdesk-jit` accepts optional `ttl_minutes` (default `RMM_RUSTDESK_OTP_TTL_MINUTES`, `15`, max `120`, `0` disables).
- **Read-Only RBAC Address Book:**
  - `POST /api/login`, `POST /api/logout`, `GET`/`POST /api/currentUser` backed by `users` + Valkey sessions (honoring `allow_local_login`).
  - Legacy `GET /api/ab` and modern `GET /api/ab/personal`, `POST /api/ab/settings`, `GET`/`POST /api/ab/shared/profiles`, `GET /api/ab/peers`, `GET /api/ab/tags`, and `POST /api/ab/tags/{guid}` strictly scoped by `users.allowed_org_ids` (all write routes return `403` read-only).
- **OIDC SSO Passthrough (No Extra IdP Redirect URI):**
  - `GET /api/login-options` advertises enabled `oidc_providers` in RustDesk's `common-oidc/[...]` format even when local password login is disabled.
  - `POST /api/oidc/auth` initiates the standard PKCE `S256` flow reusing `/api/v1/auth/oidc/callback`; on callback completion, `handleOIDCCallback` stores the one-time result in Valkey (`rmm:rd:oidc:<code>`) and renders a sign-in completion page while the RustDesk client consumes `{type, access_token, user}` via `GET /api/oidc/auth-query?code=...`.

---

## Remaining Notes & Limitations

- **OSS `hbbs`/`hbbr` vs. Pro relay enforcement:** The API subset authenticates the RustDesk client UI, address book, and audit trail; actual packet-level session access remains gated by the mTLS-rotated JIT OTP + mandatory `hbbs`/`hbbr` `-k _` keypair.
- **Headless Windows Server Core:** The bundled MSI installs cleanly and `--config` succeeds on Windows Server Core, while the GUI service cannot start or generate a Peer ID without a desktop session (the agent logs a non-fatal warning during `install`).
- **Pre-built sidecar MSI requires a Windows Rust/Flutter/WiX build host:** Out of the box, `./scripts/build-server.sh` bundles the signed upstream `rustdesk-1.5.3-x86_64.msi`; drop the sidecar MSI built via `third_party/rustdesk-fork/build-fork.sh` into `internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi` to enable full side-by-side isolation.

---

## See also

- `third_party/rustdesk-fork/README.md` — AGPL-3.0 sidecar fork build guide
- `docs/server/catalog.md` — YAML package templates & stateful deployments
- `docs/agent/sysinfo.md` — `Hello` and 25s `Heartbeat` endpoint metadata
- `docs/design/ci-cd-vm-lab.md` — automated local VM verification (`ci/run-vm-ci.py` & `ci/smoke_api.py --verify-rustdesk`)
