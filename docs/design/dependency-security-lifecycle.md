# Design & Protocol: Dependency Lifecycle & Full-Stack Vulnerability Scanning

> **Scope: Local-first supply-chain security.** All scans can be run locally
> with zero cloud lock-in via `make audit` / `ci/security-scan.sh` and
> `make sbom`, paired with `renovate.json` for structured dependency update
> proposals if/when connected to a Git forge.

---

## 1. Supply-Chain Inventory

| Surface | Manifests / Artifacts | Key Risk Areas |
| :--- | :--- | :--- |
| **Go Control Plane & Agent** | `go.mod`, `go.sum` (Go 1.27, `pgx/v5`, `go-redis/v9`, `aws-sdk-go-v2`, `coder/websocket`, `golang.org/x/sys`, `yaml.v3`) | mTLS/TLS (`crypto/*`), OIDC/JWT parsing, Windows syscall/service wrappers |
| **Web Console SPA (`web/`)** | `web/package.json`, `web/package-lock.json` (`@carbon/*`, `@ibm/plex-*`, `@xterm/*`, React, Vite) | Transitive npm CVEs, postinstall script supply-chain attacks |
| **Container & Storage Stack** | `Dockerfile`, `deploy/docker-compose.yml`, `ci/docker-compose.ci.yml`, `.lab/rmmshot.yml` (`node:22-alpine`, `golang:1.27-alpine`, `alpine:3.21`, `postgres:17-alpine`, `valkey/valkey:8-alpine`, `chrislusf/seaweedfs:4.55`) | Floating `:latest` tags, Alpine `apk` CVEs, database/S3 engine CVEs |
| **Embedded RMM Catalogs** | `internal/server/catalog/builtin/packages/*.yaml` (22 templates), `internal/server/admx/builtin/` (5 ADMX/ADML bundles) | Broken upstream download URLs/regexes, drifted Microsoft SCT / browser policies |
| **Secrets & Keys** | `ci/targets.json`, SSH private keys (`~/.ssh/rmm_ci_ed25519`), PKI CA/signing keys | Accidental commits of credentials or production keys |

---

## 2. Pinning & Reproducibility Rules

1. **No floating `:latest` tags:** All Compose and Docker images must pin an explicit version tag (e.g., `chrislusf/seaweedfs:4.55`, `postgres:17-alpine`, `valkey/valkey:8-alpine`, `alpine:3.21`), updated deliberately via scheduled bumps.
2. **Disable npm install scripts by default:** Always install frontend dependencies with `npm ci --ignore-scripts` (enforced in `Dockerfile`) to neutralize malicious or telemetry postinstall scripts.
3. **Committed lockfiles:** `go.sum` and `web/package-lock.json` are always committed and verified in CI.
4. **Deterministic static binaries:** `CGO_ENABLED=0` with `-trimpath -ldflags="-s -w"` for `rmm-server`, `rmm-agent`, and `rmm-agent.exe`.

---

## 3. Update Cadence (`renovate.json`)

- **Supply-chain cooldown (`minimumReleaseAge: "5 days"`):** Regular minor/patch npm and Go updates wait 5 days after publication to defend against newly hijacked releases.
- **Immediate security updates:** Vulnerability alert PRs bypass the 5-day cooldown (`0 days`).
- **Weekly grouped batches (Mondays 06:00):**
  - `go-aws-sdk`: all `github.com/aws/aws-sdk-go-v2/*` modules together.
  - `go-deps`: remaining Go minor/patch modules.
  - `carbon-ui`: `@carbon/*` + `@ibm/plex-*` updated together to keep styles/tokens synchronized.
  - `web-deps`: React, Vite, TypeScript, `@xterm/*` minor/patch updates.
  - `containers`: Dockerfile & Compose base image tag/digest updates.
- **Quarterly planned upgrades:** Go minor releases, React major versions, PostgreSQL/Valkey major versions, Microsoft SCT ADMX baselines, and VM lab `virtio-win` / Windows base updates.

> **GitHub-side counterpart:** `.github/dependabot.yml` mirrors the same grouping
> with Dependabot (weekly, grouped: gomod/npm/actions/docker/compose) — use the
> Renovate app **or** Dependabot, not both. Scheduled scanning runs in
> `.github/workflows/security.yml` (weekly + on lockfile/Dockerfile PRs):
> govulncheck, OSV lockfile scan, `npm audit`, and Trivy IaC with the same
> `.trivyignore` waiver policy as the local script.

---

## 4. Layered Scanning Pipeline (`ci/security-scan.sh` / `make audit`)

| Layer | Command / Tool | What It Checks | Gate Policy |
| :--- | :--- | :--- | :--- |
| **Go Reachable CVEs** | `govulncheck ./...` | Call-graph reachable vulnerabilities in Go stdlib & modules | **Fail** on any called vulnerable symbol |
| **Go SAST** | `gosec -severity high ./...` | Unsafe crypto/TLS, SQLi, command injection, weak randomness | **Fail** on High/Critical |
| **Frontend Prod Audit** | `npm --prefix web audit --omit=dev --audit-level=high` | Known CVEs in shipped `web/` runtime dependencies | **Fail** on High/Critical |
| **Lockfile OSV Scan** | `osv-scanner --lockfile=go.mod --lockfile=web/package-lock.json` | Cross-ecosystem OSV database check | **Fail** on High/Critical |
| **Container & IaC Scan** | `trivy config Dockerfile deploy/ ci/docker-compose.ci.yml` + `trivy image --severity HIGH,CRITICAL --ignore-unfixed` | Misconfigs, floating tags, OS & Go binary CVEs in images | **Fail** on fixed High/Critical |
| **Secret Leak Scan** | `gitleaks detect --no-git` / `--source .` | Private keys, tokens, unexpected secrets in workspace | **Hard Fail** |
| **SBOM Generation** | `syft . -o cyclonedx-json=ci/artifacts/sbom.cdx.json` (`make sbom`) | Reproducible CycloneDX inventory for daily zero-day matching (`grype`) | Attached to every release |

> **Local tool bootstrap:** `ci/security-scan.sh` runs every installed scanner automatically and reports clearly which optional host binaries (`govulncheck`, `gosec`, `trivy`, `gitleaks`, `syft`, `osv-scanner`) are missing; pass `--strict` to require all scanners to be installed.

---

## 5. Remediation SLAs & Exception Governance

| Severity | SLA | Required Verification |
| :--- | :--- | :--- |
| **Critical** (reachable in server/agent or fixed runtime image) | **24 hours** | `make audit` + `make ci-local` (2-VM smoke) + signed A/B agent rollout if agent is impacted |
| **High** | **72 hours** | `make audit` + `make ci-local` (`make ci-local-full` for Go toolchain / `websocket` / `x/sys` / DB engine) |
| **Medium** | **14 days** (weekly batch) | `make audit` + `make ci-local` |
| **Low / Unreachable / Unfixed** | Waiver expires `<= 30 days` | Document in `.trivyignore` with mandatory `# reason` and `exp:YYYY-MM-DD`; no permanent waivers |
