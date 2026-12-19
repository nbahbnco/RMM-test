# Deployment Guide (Docker & OCI Orchestrators)

This guide covers deploying the RMM control plane (`rmm-server`) and its companion stack (**PostgreSQL 17**, **Valkey 8**, **SeaweedFS S3**, and self-hosted **RustDesk OSS** `hbbs`/`hbbr`) using **Docker Compose** (preferred), **Podman / Quadlet**, **Kubernetes**, and other OCI orchestrators, plus agent enrollment, site URL changes, upgrades, and backups.

> **Important trust-boundary rule:** Terminate public HTTPS at a reverse proxy for the **Technician Console (`:8090`)**, **never** for the **Agent mTLS Gateway (`:8443`)**. Agents perform mutual TLS directly against `rmm-server` using client certificates signed by the control plane's internal Root CA.

---

## 1. Architecture & Network Ports

```mermaid
flowchart LR
    ADMIN["Technician Browser"] -->|"HTTPS :443 -> HTTP :8090<br/>(REST, WS, SSE)"| RP["Reverse Proxy<br/>(Caddy / Nginx / Ingress)"]
    RP -->|"HTTP :8090"| SRV["rmm-server<br/>(stateless, UID 10001)"]
    AGENT["Windows / Linux Agent"] -->|"mTLS WSS :8443<br/>(direct / TCP passthrough)"| SRV
    AGENT -.->|"HTTP(S) :18333<br/>(presigned GET/PUT)"| S3["SeaweedFS S3"]
    AGENT -.->|"TCP 21115-21119<br/>UDP 21116"| RD["RustDesk hbbs / hbbr"]
    SRV --> PG[("PostgreSQL 17<br/>:5432")]
    SRV --> VK[("Valkey 8<br/>:6379")]
    SRV --> S3
    SRV -.->|"read-only pub key"| RD
```

| Port | Protocol | Service | Exposure | Purpose |
| --- | --- | --- | --- | --- |
| `8090` | TCP (HTTP) | `rmm-server` | Reverse proxy / internal | Technician Web Console, REST API, SSE job stream, ConPTY WS |
| `8443` | TCP (mTLS) | `rmm-server` | Endpoints (direct / L4 TCP passthrough) | Agent enrollment (`POST /api/v1/enroll`), CA download, mTLS WebSocket |
| `18333` | TCP (HTTP/S) | `seaweedfs` | Endpoints (direct / proxy) | Presigned package installers, agent releases, large failure logs |
| `21115` | TCP | `rustdesk-hbbs` | Endpoints & technicians | RustDesk NAT type test |
| `21116` | TCP + UDP | `rustdesk-hbbs` | Endpoints & technicians | RustDesk ID/Rendezvous registration & heartbeat |
| `21117` | TCP | `rustdesk-hbbr` | Endpoints & technicians | RustDesk relay traffic |
| `21118–21119` | TCP | `hbbs` / `hbbr` | Optional (web client) | RustDesk WebSocket ports |
| `5432` | TCP | `postgres` | Internal only (`127.0.0.1` in dev) | Relational DB, PKI CA/keys, policies, templates, immutable audit logs |
| `6379` | TCP | `valkey` | Internal only (`127.0.0.1` in dev) | Presence, job queues, Pub/Sub streaming, sessions, ephemeral secrets |

> **`RMM_PUBLIC_HOST` is load-bearing:** The control plane embeds it into presigned SeaweedFS URLs, the `agent_ws_url` returned during enrollment, server TLS SANs, and the RustDesk client configuration. Set it to a DNS name or IP reachable by **all managed endpoints**.

---

## 2. Container Images & Registry (GHCR)

Only **`rmm-server`** is custom-built (multi-stage Alpine 3.21 image running unprivileged as `rmm` UID `10001`, embedding the Carbon React SPA, pinned RustDesk MSI, and matching Windows/Linux agent binaries via `go:embed`). All supporting services use digest-pinned upstream images:

| Service | Image (pinned in `deploy/docker-compose.yml`) |
| --- | --- |
| `postgres` | `postgres:17-alpine@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73` |
| `valkey` | `valkey/valkey:8-alpine@sha256:9971099af41c36e887aabdfe22b80c0fe45df949163dfc9cb434febc57cfc3fc` |
| `seaweedfs` | `chrislusf/seaweedfs@sha256:7ca46aeae2f223b37e5d91593c17ab37738eec6df6ab69b48a0487f7643342b9` |
| `rustdesk-hbbs` / `hbbr` | `rustdesk/rustdesk-server@sha256:8ecdab65deb7c84652a626380e31d11a8f1fbafd97916d57f95c20628f943c00` |
| `rmm-server` | `ghcr.io/<owner>/<repo>:<version>` (e.g., `ghcr.io/nbahbnco/rmm-test:v0.6.0`) |

### Publishing `rmm-server` to GHCR

1. **Automated (recommended):** Pushing a semver tag (`v*`) triggers [`.github/workflows/release.yml`](../../.github/workflows/release.yml), which runs tests, builds the server/agents/image, pushes `ghcr.io/<lowercased-repo>:<tag>` + `:latest` using `GITHUB_TOKEN`, and creates a GitHub Release with SHA-256 checksums:
   ```bash
   git push github main
   git tag v0.6.0
   git push github v0.6.0
   ```
   New GHCR packages default to **private**; confirm visibility under *GitHub → Packages → `<package>` → Package settings*.
2. **Manual local push:** Log in with a PAT carrying `write:packages` (`gh auth refresh -s write:packages` or classic PAT):
   ```bash
   gh auth token | docker login ghcr.io -u <github-user> --password-stdin
   docker build -t ghcr.io/<owner>/<repo>:v0.6.0 .
   docker push ghcr.io/<owner>/<repo>:v0.6.0
   ```

### Authenticating Pulls on Deployment Hosts

For a **private** GHCR package, create a read-only GitHub PAT with `read:packages` scope and sign in on each host/node:
```bash
echo "$GHCR_READ_TOKEN" | docker login ghcr.io -u <github-user> --password-stdin
```

*(Never float `:latest` in production Compose/Kubernetes manifests — pin a specific version tag or `@sha256:...` digest.)*

---

## 3. Environment Variable Reference

All runtime configuration of `rmm-server` is passed via environment variables (verified against [cmd/rmm-server/main.go](../../cmd/rmm-server/main.go)):

### Core & Storage Triad
| Variable | Default | Notes |
| --- | --- | --- |
| `RMM_PG_DSN` | `postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable` | PostgreSQL DSN. Use a strong password in production (`sslmode=require` if external). |
| `RMM_VALKEY_ADDR` | `127.0.0.1:16379` | Valkey/Redis `host:port`. |
| `RMM_S3_ENDPOINT` | `http://<RMM_PUBLIC_HOST>:18333` | Endpoint URL embedded into presigned agent URLs (must be reachable by endpoints). |
| `RMM_S3_ACCESS_KEY` | `rmm-access-key` | Must match `seaweedfs/s3.json`. |
| `RMM_S3_SECRET_KEY` | `rmm-secret-key-change-in-prod` | **Must change in production** (match `seaweedfs/s3.json`). |
| `RMM_S3_BUCKET` | `rmm-artifacts` | Bucket for packages, agent releases, and verbose failure logs. |

### Networking, TLS & Site URL
| Variable | Default | Notes |
| --- | --- | --- |
| `RMM_PUBLIC_HOST` | Auto-detected LAN IP | Primary DNS name or IPv4 reachable by managed endpoints. |
| `RMM_AGENT_LISTEN` | `0.0.0.0:8443` | Bind address for mTLS agent gateway. |
| `RMM_ADMIN_LISTEN` | `0.0.0.0:8090` | Bind address for Technician Console / REST API. |
| `RMM_AGENT_WS_URL` | `wss://<RMM_PUBLIC_HOST>:<agentPort>/agent/ws` | Override if agents reach the mTLS gateway on a different hostname or external port. |
| `RMM_EXTRA_SANS` | *(empty)* | Comma-separated extra DNS/IP SANs added to the generated server TLS certificate (essential for dual-homed hosts and URL migrations). |

### Self-Hosted RustDesk Relay
| Variable | Default | Notes |
| --- | --- | --- |
| `RMM_RUSTDESK_HOST` | `<RMM_PUBLIC_HOST>` | Rendezvous (`hbbs`) host advertised to endpoints. |
| `RMM_RUSTDESK_RELAY` | `<RMM_RUSTDESK_HOST>` | Relay (`hbbr`) host advertised to endpoints. |
| `RMM_RUSTDESK_KEY` | *(empty)* | Literal Ed25519 public key (preferred in Kubernetes/Swarm when not sharing a volume). |
| `RMM_RUSTDESK_KEY_FILE` | `/etc/rustdesk-server/id_ed25519.pub` | Path to `hbbs`-generated public key (read-only mount). |
| `RMM_RUSTDESK_API_URL` | `http://<RMM_PUBLIC_HOST>:<adminPort>` | API base URL embedded in RustDesk client config (set to your HTTPS reverse-proxy URL in production). |
| `RMM_RUSTDESK_OTP_TTL_MINUTES` | *(built-in default)* | Optional JIT OTP expiration TTL in minutes. |

### Authentication, Break-Glass Admin & OIDC
| Variable | Default | Notes |
| --- | --- | --- |
| `RMM_AUTH_ENFORCE` | `false` | Set `true` in production to require login on all non-public console/API routes. |
| `RMM_ADMIN_EMAIL` | `admin@rmm.local` | Initial local break-glass admin email (seeded only when `RMM_ADMIN_PASSWORD` is set). |
| `RMM_ADMIN_PASSWORD` | *(empty)* | Set on first boot to seed/reset the break-glass admin account. |
| `RMM_OIDC_ISSUER` | *(empty)* | Enables bootstrap OIDC provider discovery when set (alongside client ID/secret). |
| `RMM_OIDC_CLIENT_ID` | *(empty)* | OIDC client ID. |
| `RMM_OIDC_CLIENT_SECRET` | *(empty)* | OIDC client secret. |
| `RMM_OIDC_REDIRECT_URL` | *(auto)* | Explicit callback URL (`https://<console-host>/api/v1/auth/oidc/callback`). |
| `RMM_OIDC_NAME` / `RMM_OIDC_SLUG` | `Corporate SSO (OIDC)` / `env-oidc` | Display metadata. |
| `RMM_OIDC_SCOPES` | `openid profile email groups` | Requested OIDC scopes. |
| `RMM_OIDC_GROUP_CLAIM` | `groups` | Claim mapped to RMM roles. |
| `RMM_OIDC_ADMIN_GROUPS` / `OPERATOR_GROUPS` / `VIEWER_GROUPS` | *(empty)* | Comma-separated IdP group names for RBAC role mapping. |
| `RMM_OIDC_DEFAULT_ROLE` | `viewer` | Fallback role when no group rule matches. |

### Localization, Catalog & Built-in Binaries
| Variable | Default | Notes |
| --- | --- | --- |
| `RMM_ENABLED_LOCALES` | `en,es` | Comma-separated UI locales offered to operators. |
| `RMM_DEFAULT_LOCALE` | `en` | Fallback locale when no user/cookie/browser preference matches. |
| `RMM_AGENT_BIN_DIR` | *(embedded)* | Optional host directory overriding embedded agent binaries/MSI. |
| `GITHUB_TOKEN` | *(empty)* | Optional token to raise GitHub API rate limits during upstream catalog version checks. |

---

## 4. Method 1 (Preferred): Docker Compose

This is the simplest, most complete production topology for a single host.

### Directory Layout
```text
/opt/rmm/
├── docker-compose.yml
├── .env                  # chmod 600
└── seaweedfs/
    └── s3.json           # chmod 640
```

### `seaweedfs/s3.json`
Generate random credentials (`openssl rand -hex 16` / `openssl rand -hex 32`) and match them in `.env`:
```json
{
  "identities": [
    {
      "name": "rmm",
      "credentials": [
        {
          "accessKey": "REPLACE_WITH_ACCESS_KEY",
          "secretKey": "REPLACE_WITH_SECRET_KEY"
        }
      ],
      "actions": ["Admin", "Read", "List", "Tagging", "Write"]
    }
  ]
}
```

### `.env` (`chmod 600 .env`)
```dotenv
RMM_IMAGE=ghcr.io/nbahbnco/rmm-test:v0.6.0
RMM_PUBLIC_HOST=rmm.example.com
RMM_EXTRA_SANS=rmm.example.com,10.0.10.25
RMM_CONSOLE_URL=https://rmm.example.com

POSTGRES_PASSWORD=REPLACE_WITH_STRONG_PG_PASSWORD
RMM_S3_ACCESS_KEY=REPLACE_WITH_ACCESS_KEY
RMM_S3_SECRET_KEY=REPLACE_WITH_SECRET_KEY

RMM_AUTH_ENFORCE=true
RMM_ADMIN_EMAIL=admin@example.com
RMM_ADMIN_PASSWORD=REPLACE_WITH_STRONG_ADMIN_PASSWORD
```

### `docker-compose.yml`
```yaml
services:
  postgres:
    image: postgres:17-alpine@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73
    container_name: rmm-postgres
    restart: unless-stopped
    environment:
      POSTGRES_USER: rmm
      POSTGRES_PASSWORD: "${POSTGRES_PASSWORD}"
      POSTGRES_DB: rmm
    volumes:
      - rmm_pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U rmm -d rmm"]
      interval: 5s
      timeout: 3s
      retries: 10

  valkey:
    image: valkey/valkey:8-alpine@sha256:9971099af41c36e887aabdfe22b80c0fe45df949163dfc9cb434febc57cfc3fc
    container_name: rmm-valkey
    restart: unless-stopped
    command: ["valkey-server", "--appendonly", "yes"]
    volumes:
      - rmm_valkey:/data
    healthcheck:
      test: ["CMD", "valkey-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

  seaweedfs:
    image: chrislusf/seaweedfs@sha256:7ca46aeae2f223b37e5d91593c17ab37738eec6df6ab69b48a0487f7643342b9
    container_name: rmm-seaweedfs
    restart: unless-stopped
    command:
      - "server"
      - "-dir=/data"
      - "-s3"
      - "-s3.port=8333"
      - "-s3.config=/etc/seaweedfs/s3.json"
      - "-volume.max=100"
    ports:
      - "0.0.0.0:18333:8333"
    volumes:
      - type: bind
        source: ./seaweedfs/s3.json
        target: /etc/seaweedfs/s3.json
        read_only: true
        bind:
          create_host_path: false
      - rmm_seaweed:/data
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS http://127.0.0.1:8333/status >/dev/null || exit 1"]
      interval: 5s
      timeout: 3s
      retries: 15
      start_period: 5s

  rustdesk-hbbr:
    image: rustdesk/rustdesk-server@sha256:8ecdab65deb7c84652a626380e31d11a8f1fbafd97916d57f95c20628f943c00
    container_name: rmm-rustdesk-hbbr
    restart: unless-stopped
    command: ["hbbr", "-k", "_"]
    ports:
      - "0.0.0.0:21117:21117"
      - "0.0.0.0:21119:21119"
    volumes:
      - rmm_rustdesk:/root

  rustdesk-hbbs:
    image: rustdesk/rustdesk-server@sha256:8ecdab65deb7c84652a626380e31d11a8f1fbafd97916d57f95c20628f943c00
    container_name: rmm-rustdesk-hbbs
    restart: unless-stopped
    command: ["hbbs", "-r", "${RMM_PUBLIC_HOST}:21117", "-k", "_"]
    ports:
      - "0.0.0.0:21115:21115"
      - "0.0.0.0:21116:21116"
      - "0.0.0.0:21116:21116/udp"
      - "0.0.0.0:21118:21118"
    volumes:
      - rmm_rustdesk:/root
    depends_on:
      - rustdesk-hbbr

  rmm-server:
    image: "${RMM_IMAGE}"
    container_name: rmm-server
    restart: unless-stopped
    depends_on:
      postgres:
        condition: service_healthy
        restart: true
      valkey:
        condition: service_healthy
        restart: true
      seaweedfs:
        condition: service_healthy
        restart: true
      rustdesk-hbbs:
        condition: service_started
      rustdesk-hbbr:
        condition: service_started
    environment:
      RMM_PG_DSN: "postgres://rmm:${POSTGRES_PASSWORD}@postgres:5432/rmm?sslmode=disable"
      RMM_VALKEY_ADDR: "valkey:6379"
      RMM_PUBLIC_HOST: "${RMM_PUBLIC_HOST}"
      RMM_EXTRA_SANS: "${RMM_EXTRA_SANS:-}"
      RMM_S3_ENDPOINT: "http://${RMM_PUBLIC_HOST}:18333"
      RMM_S3_ACCESS_KEY: "${RMM_S3_ACCESS_KEY}"
      RMM_S3_SECRET_KEY: "${RMM_S3_SECRET_KEY}"
      RMM_S3_BUCKET: "rmm-artifacts"
      RMM_AGENT_LISTEN: "0.0.0.0:8443"
      RMM_ADMIN_LISTEN: "0.0.0.0:8090"
      RMM_RUSTDESK_HOST: "${RMM_PUBLIC_HOST}"
      RMM_RUSTDESK_API_URL: "${RMM_CONSOLE_URL}"
      RMM_RUSTDESK_KEY_FILE: "/etc/rustdesk-server/id_ed25519.pub"
      RMM_AUTH_ENFORCE: "${RMM_AUTH_ENFORCE:-true}"
      RMM_ADMIN_EMAIL: "${RMM_ADMIN_EMAIL}"
      RMM_ADMIN_PASSWORD: "${RMM_ADMIN_PASSWORD}"
    volumes:
      - rmm_rustdesk:/etc/rustdesk-server:ro
    ports:
      - "0.0.0.0:8443:8443"
      - "127.0.0.1:8090:8090"   # bind to loopback when fronted by a local reverse proxy
    healthcheck:
      test: ["CMD-SHELL", "wget -qO- http://127.0.0.1:8090/api/v1/health >/dev/null || exit 1"]
      interval: 10s
      timeout: 3s
      retries: 10
      start_period: 10s

volumes:
  rmm_pgdata:
  rmm_valkey:
  rmm_seaweed:
  rmm_rustdesk:
```

> **Note:** In production, bind `8090` to `127.0.0.1:8090:8090` and place Caddy or Nginx in front of it with TLS. For local development, see [`deploy/docker-compose.yml`](../../deploy/docker-compose.yml).

### Launch
```bash
cd /opt/rmm
docker compose pull
docker compose up -d
docker compose ps
```

### Reverse Proxy for Technician Console (`:8090`)

**Caddy** (automatic TLS, WebSockets, and unbuffered SSE out of the box):
```caddyfile
rmm.example.com {
    reverse_proxy 127.0.0.1:8090 {
        flush_interval -1   # keeps SSE job output streams real-time
    }
}
```

**Nginx** (explicit WebSocket + SSE proxy directives):
```nginx
server {
    listen 443 ssl http2;
    server_name rmm.example.com;

    ssl_certificate     /etc/ssl/certs/rmm.crt;
    ssl_certificate_key /etc/ssl/private/rmm.key;

    client_max_body_size 512m;  # large package uploads

    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;

        # WebSocket (ConPTY terminal)
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";

        # Server-Sent Events (live job output)
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
    }
}
```

> **Optional S3 HTTPS proxy:** You can also proxy `https://s3.rmm.example.com` → `127.0.0.1:18333` (bind SeaweedFS to `127.0.0.1:18333:8333`) and set `RMM_S3_ENDPOINT=https://s3.rmm.example.com` so agent installer downloads use TLS too.

---

## 5. Method 2: Podman / Quadlet (Rootless Systemd)

Podman runs the same OCI images without a root daemon:

1. **Quick Compose mode:**
   ```bash
   podman login ghcr.io -u <github-user>
   podman compose -f docker-compose.yml up -d
   ```
   *(Remember `:Z` on bind mounts such as `./seaweedfs/s3.json:/etc/seaweedfs/s3.json:ro,Z` on SELinux-enforcing hosts like Fedora/RHEL/Rocky.)*

2. **Native systemd Quadlet** (recommended for RHEL/Fedora/Debian servers):
   Place units in `~/.config/containers/systemd/` (rootless) or `/etc/containers/systemd/` (rootful). Example `rmm-server.container`:
   ```ini
   [Unit]
   Description=RMM Control Plane
   After=rmm-postgres.service rmm-valkey.service rmm-seaweedfs.service rmm-hbbs.service
   Requires=rmm-postgres.service rmm-valkey.service rmm-seaweedfs.service

   [Container]
   Image=ghcr.io/nbahbnco/rmm-test:v0.6.0
   Network=rmm.network
   EnvironmentFile=/opt/rmm/.env
   Volume=rmm_rustdesk.volume:/etc/rustdesk-server:ro
   PublishPort=0.0.0.0:8443:8443
   PublishPort=127.0.0.1:8090:8090
   HealthCmd=wget -qO- http://127.0.0.1:8090/api/v1/health >/dev/null || exit 1

   [Service]
   Restart=always

   [Install]
   WantedBy=default.target
   ```
   Enable with `systemctl --user daemon-reload && systemctl --user enable --now rmm-server.service`.

---

## 6. Method 3: Kubernetes (k3s / RKE2 / EKS / AKS / GKE)

The control plane (`rmm-server`) is stateless and horizontally scalable. Only `postgres`, `valkey`, `seaweedfs`, and `rustdesk-hbbs`/`hbbr` require persistent volumes.

### Core Manifest Steps

1. **Namespace & private GHCR pull secret:**
   ```bash
   kubectl create namespace rmm
   kubectl -n rmm create secret docker-registry ghcr-pull \
     --docker-server=ghcr.io \
     --docker-username=<github-user> \
     --docker-password="$GHCR_READ_TOKEN"
   ```

2. **App secrets & config:**
   ```bash
   kubectl -n rmm create secret generic rmm-secrets \
     --from-literal=RMM_PG_DSN="postgres://rmm:<pg-pass>@postgres:5432/rmm?sslmode=disable" \
     --from-literal=RMM_S3_ACCESS_KEY="<s3-key>" \
     --from-literal=RMM_S3_SECRET_KEY="<s3-secret>" \
     --from-literal=RMM_ADMIN_PASSWORD="<admin-pass>" \
     --from-literal=RMM_RUSTDESK_KEY="<contents-of-id_ed25519.pub>"
   ```

3. **Deployment (`rmm-server`)** — minimal excerpt:
   ```yaml
   apiVersion: apps/v1
   kind: Deployment
   metadata:
     name: rmm-server
     namespace: rmm
   spec:
     replicas: 2   # safe when backed by shared PostgreSQL, Valkey & SeaweedFS
     selector:
       matchLabels: { app: rmm-server }
     template:
       metadata:
         labels: { app: rmm-server }
       spec:
         imagePullSecrets: [{ name: ghcr-pull }]
         securityContext:
           runAsNonRoot: true
           runAsUser: 10001
           fsGroup: 10001
         containers:
           - name: rmm-server
             image: ghcr.io/nbahbnco/rmm-test:v0.6.0
             ports:
               - { name: admin, containerPort: 8090 }
               - { name: agent, containerPort: 8443 }
             envFrom:
               - secretRef: { name: rmm-secrets }
             env:
               - { name: RMM_VALKEY_ADDR, value: "valkey:6379" }
               - { name: RMM_PUBLIC_HOST, value: "rmm.example.com" }
               - { name: RMM_EXTRA_SANS, value: "rmm.example.com" }
               - { name: RMM_S3_ENDPOINT, value: "https://s3.rmm.example.com" }
               - { name: RMM_S3_BUCKET, value: "rmm-artifacts" }
               - { name: RMM_RUSTDESK_HOST, value: "rd.rmm.example.com" }
               - { name: RMM_RUSTDESK_API_URL, value: "https://rmm.example.com" }
               - { name: RMM_AUTH_ENFORCE, value: "true" }
               - { name: RMM_ADMIN_EMAIL, value: "admin@example.com" }
             readinessProbe:
               httpGet: { path: /api/v1/health, port: admin }
               initialDelaySeconds: 5
               periodSeconds: 10
             livenessProbe:
               httpGet: { path: /api/v1/health, port: admin }
               initialDelaySeconds: 15
               periodSeconds: 20
   ```

4. **Networking & Ingress rules:**
   - **Console (`:8090`):** Expose via `Ingress` (`https://rmm.example.com`) with TLS termination, WebSocket upgrade enabled, `proxy-buffering: "off"`, and a long `proxy-read-timeout` (`3600`).
   - **Agent mTLS (`:8443`):** Expose via a **`LoadBalancer` Service**, **`NodePort`**, or **TLS-passthrough TCP route** (e.g., Traefik `IngressRouteTCP` with `tls.passthrough: true`, or NGINX `ssl_preread` stream). **Do not terminate TLS at the Ingress** or client certificates will be stripped.
   - **RustDesk (`21115–21119/tcp`, `21116/udp`):** Expose via `LoadBalancer` (or `hostPort` on dedicated nodes) and keep `hbbs`/`hbbr` at **`replicas: 1`** with a persistent volume for `/root` (their `id_ed25519` keypair). Pass the public key to `rmm-server` via `RMM_RUSTDESK_KEY` so no `ReadWriteMany` volume is needed.
   - **SeaweedFS (`:8333`):** Expose via `Ingress` (`https://s3.rmm.example.com`) with large body limit (`proxy-body-size: "0"`).

---

## 7. Method 4: Docker Swarm / Nomad

- **Shared RustDesk key:** Instead of bind-mounting `rmm_rustdesk` across nodes, copy `id_ed25519.pub` once and inject it into `rmm-server` via `RMM_RUSTDESK_KEY` (or a Swarm secret / Nomad template).
- **Placement constraints:** Pin stateful services (`postgres`, `valkey`, `seaweedfs`, `rustdesk-hbbs`, `rustdesk-hbbr`) to nodes holding their persistent volumes (`replicas: 1` for `hbbs`/`hbbr`). `rmm-server` itself can scale across multiple nodes freely.
- **Port mode on Swarm:** Publish `8443` and `21116/udp` using `mode: host` if preserving source IPs matters or if routing mesh UDP causes issues.

---

## 8. Enrolling & Migrating Agents

### Initial Enrollment
Generate a bootstrap token in **Organizations & Groups** (or `POST /api/v1/tokens`), then install on each endpoint:

- **Windows WiX MSI** (silent, embeds optional bundled RustDesk):
  ```powershell
  msiexec /i rmm-agent-windows-amd64.msi /qn /norestart `
    SERVER=https://rmm.example.com:8443 `
    TOKEN=rmm_tok_... `
    STATE_DIR=C:\ProgramData\RMMAgent `
    WITH_RUSTDESK=1
  ```
- **CLI binary** (Windows or Linux):
  ```bash
  rmm-agent enroll --server https://rmm.example.com:8443 --token rmm_tok_... [--ca ca.pem] [--dir <path>] [--no-rustdesk]
  rmm-agent install [--dir <path>] [--with-rustdesk=true|false]
  ```

On enrollment, the agent persists `agent_id`, `org_id`, `server_url`, `agent_ws_url`, `script_sign_pub_key_hex`, and RustDesk settings to `state.json` (plus `agent.crt`, `agent.key`, `ca.crt`).

### Changing the Server Site URL Later
- **New enrollments** automatically pick up the updated `RMM_PUBLIC_HOST` / `RMM_AGENT_WS_URL`.
- **Already-enrolled agents do NOT automatically pull a new URL**—they always reconnect to the `agent_ws_url` stored in `state.json`.

**Zero-downtime URL migration procedure:**
1. Add **both** the old and new hostnames/IPs to `RMM_EXTRA_SANS` on `rmm-server` and restart `rmm-server` so its TLS certificate covers both names.
2. Push a Remote Script to connected agents updating `server_url`, `agent_ws_url` (and `rustdesk_*` if changed) in `C:\ProgramData\RMMAgent\state.json` (or `/etc/rmm-agent/state.json`), then restarting `RMMAgent`.
3. Once all endpoints report online at the new URL, update DNS/firewall and remove the old name from `RMM_EXTRA_SANS` if desired.
4. For offline machines that missed the push, re-enroll them directly against the new URL.

---

## 9. Post-Deploy Verification & Security Checklist

1. **Health & embedded agent version:**
   ```bash
   curl -fsS https://rmm.example.com/api/v1/health
   curl -fsS https://rmm.example.com/api/v1/agent-releases/builtin
   ```
   Confirm `"status":"ok"` and expected `server_version` / `msi.version`.
2. **Enforce auth:** Verify `RMM_AUTH_ENFORCE=true`, sign in with the break-glass admin, configure **OIDC/SSO** under *OIDC & Governance*, and rotate/remove `RMM_ADMIN_PASSWORD` from `.env` once local admin is created.
3. **Secrets & network:**
   - Replace `rmm_dev_password` and `rmm-secret-key-change-in-prod`.
   - Do **not** expose `5432` (PostgreSQL) or `6379` (Valkey) outside the private network.
   - Verify firewall permits `8443/tcp`, `18333/tcp` (or HTTPS proxy), `21115–21119/tcp`, and `21116/udp` from managed endpoints.
4. **RustDesk key:** Confirm `id_ed25519.pub` was generated inside `rmm_rustdesk` and appears in **Console & Server Settings → Self-Hosted RustDesk Relay**.

---

## 10. Upgrades, Backups & Rollback

### Upgrading `rmm-server`
```bash
cd /opt/rmm
# Edit RMM_IMAGE in .env (e.g. v0.6.0 -> v0.6.1)
docker compose pull rmm-server
docker compose up -d --no-deps rmm-server
```
Database schema migrations run automatically on startup. Using `--no-deps` restarts only `rmm-server` without dropping active RustDesk relay sessions.

### What Must Be Backed Up
| Volume / Store | Contains | Impact if Lost |
| --- | --- | --- |
| **`rmm_pgdata`** (critical) | Root CA, server TLS cert, Ed25519 script-signing keypair, all orgs, agents, policies, templates, audit logs | **All enrolled agents lose trust and must be re-enrolled** |
| **`rmm_rustdesk`** (critical) | `hbbs`/`hbbr` `id_ed25519` keypair | **All deployed RustDesk clients reject the relay key** |
| **`rmm_seaweed`** | Uploaded software installers, agent release binaries, large failure logs | Packages must be re-instantiated/re-uploaded |
| `rmm_valkey` | Presence, live telemetry ring buffer, active sessions, ephemeral reveals | Recoverable (operators re-login) |

Example nightly PostgreSQL dump:
```bash
docker exec rmm-postgres pg_dump -U rmm -Fc rmm > /backups/rmm-$(date +%F).dump
```

### Rollback
Pin `RMM_IMAGE` back to the previous tag and run `docker compose up -d --no-deps rmm-server`. If a release included a breaking DB migration, restore the pre-upgrade `pg_dump` snapshot.

---

## 11. Troubleshooting

- **Agents fail to download packages (connection refused / wrong IP):** Check `RMM_S3_ENDPOINT`—it must point to a host/port reachable *from the endpoint*, not `http://seaweedfs:8333`.
- **Agent TLS / x509 SAN errors after moving server:** Verify `RMM_PUBLIC_HOST` / `RMM_EXTRA_SANS` covers the exact hostname or IP the agent dials, and check guest clock sync (NTP).
- **RustDesk key missing in Settings:** Ensure `rustdesk-hbbs` started cleanly and created `/root/id_ed25519.pub` in the shared `rmm_rustdesk` volume (or pass `RMM_RUSTDESK_KEY` directly).
- **SSE job output buffers or hangs:** Ensure your reverse proxy disables response buffering (`proxy_buffering off` in Nginx, `flush_interval -1` in Caddy).
- **ConPTY terminal disconnects immediately:** Ensure your reverse proxy forwards `Upgrade` and `Connection: upgrade` headers on WebSocket routes.
- **Horizontal scaling:** Run multiple `rmm-server` replicas safely only when they all share the same PostgreSQL DB, Valkey instance, SeaweedFS bucket, and RustDesk public key.

---

## See Also
- [operations.md](operations.md) — local dev Compose stack, `Makefile`, and VM smoke harness
- [entrypoints.md](entrypoints.md) — `cmd/rmm-server` and `cmd/rmm-agent` CLI flags & startup wiring
- [pki.md](pki.md) — Root CA, mTLS certificates, and Ed25519 script/release signing
- [rustdesk.md](rustdesk.md) — self-hosted relay architecture and JIT OTP brokering
- [ci-cd-vm-lab.md](../design/ci-cd-vm-lab.md) — local VM lab CI and GitHub Actions release pipeline
