# Design & Protocol: Local-Only CI/CD Around the Ephemeral Windows VM Lab

> **Scope: Local-only CI/CD.** All pipeline execution, container orchestration,
> and Windows VM testing run **exclusively on the developer's local KVM host**
> (`qemu:///session` + Docker Compose). Nothing depends on cloud runners,
> external SaaS CI, or inbound SSH into test VMs.
>
> **Complementary GitHub-side layer (§5):** tag-driven *release publishing* and
> scheduled *dependency security scanning* run on GitHub Actions
> (`.github/workflows/release.yml`, `.github/workflows/security.yml`). They
> never touch the VM lab and the lab pipeline never depends on them.

---

## 1. Architecture & Isolation Guarantees

- **Local-only control plane (`ci/docker-compose.ci.yml`, project `rmmci`):**
  Spins up a throwaway PostgreSQL 17 (`127.0.0.1:35432`), Valkey 8
  (`127.0.0.1:36379`), and SeaweedFS S3 (`0.0.0.0:38333`) stack alongside a
  freshly compiled host `bin/rmm-server` (`127.0.0.1:38090` admin API,
  `0.0.0.0:38443` mTLS agent gateway). It **never** touches the persistent
  `deploy/` dev stack or its volumes.
- **Single-host concurrency lock:** `ci/run-vm-ci.py` acquires an exclusive
  `flock` on `/tmp/rmm-vm-ci.lock` so overlapping local runs cannot contend for
  the same libvirt domain names.
- **Out-of-band VM control via [vmexec](../../.agents/skills/vm-env-control/vmexec):**
  Drives all 6 Windows VMs over `qemu-ga` (`org.qemu.guest_agent.0`) as
  `NT AUTHORITY\SYSTEM`, avoiding SSH provisioning, passwords, and Windows
  locale differences.
- **Hard `<transient/>` guard:** Before booting or touching a VM,
  `ci/run-vm-ci.py` verifies `<transient/>` is present on `sda` in
  `virsh -c qemu:///session dumpxml`. Any VM missing `<transient/>` is rejected
  so local CI can never dirty a golden base `.qcow2`.
- **Guest-to-host reachability:** With `<interface type='user'>` (SLIRP), VMs
  reach the local CI `rmm-server` and SeaweedFS S3 directly at `10.0.2.2`
  (SLIRP host gateway, included in `RMM_EXTRA_SANS=10.0.2.2,127.0.0.1,localhost`).

---

## 2. Target VM Matrix & Tiers

| VM Domain (`qemu:///session`) | Role | Tier | Special Expectations |
| :--- | :--- | :--- | :--- |
| `Windows 11 x64` | Workstation | **Fast** + Full | UEFI + Secure Boot + vTPM 2.0 (`--expect-tpm`) |
| `Windows Server 2022 core` | Headless Server | **Fast** + Full | Server Core (catches GUI-assumption bugs) |
| `Windows 10 x64` | Workstation | Full | Standard Win10 Pro (`es-ES`) |
| `Windows Server 2019` | Server | Full | Legacy Server baseline |
| `Windows Server 2022` | Server | Full | Full Desktop Experience Server |
| `Windows Server 2025` | Server | Full | Latest Server baseline |

- **Fast Tier (`make ci-local`):** `Windows 11 x64` + `Windows Server 2022 core`.
- **Full Matrix (`make ci-local-full`):** All 6 VMs (bounded concurrency `MAX_PARALLEL_VMS=2` when booting fresh VMs).

---

## 3. Pipeline Stages (`ci/run-vm-ci.py`)

### Stage 0 — Local Static, Build & Security Gate (Zero VMs)
1. `npm --prefix web run build` (`tsc --noEmit` + Vite production Carbon SPA into `internal/server/api/webdist/`).
2. `go vet ./...` and `CGO_ENABLED=0` builds of `bin/rmm-server`, `bin/rmm-agent`, and `bin/rmm-agent.exe` (with matching agent binaries embedded in `rmm-server`).
3. Fast local security check (`ci/security-scan.sh --fast`).
4. Optional Go unit tests (`go test -race -p 1 ./...`).

### Stage 1 — Ephemeral Local Control Plane
1. Start `docker compose -p rmmci -f ci/docker-compose.ci.yml up -d --wait`.
2. Launch freshly built `bin/rmm-server` against `rmmci` Postgres/Valkey/SeaweedFS with `RMM_PUBLIC_HOST=10.0.2.2` and `RMM_EXTRA_SANS=10.0.2.2,127.0.0.1,localhost`.
3. Wait for `GET http://127.0.0.1:38090/api/v1/health`, sign in with ephemeral CI admin password, and mint a single-run enrollment token (`POST /api/v1/tokens`).
4. Pre-instantiate test application packages once in SeaweedFS (`7zip`, `notepadplusplus`, `rustdesk`) via `POST /api/v1/templates/{slug}/instantiate` so every VM downloads cached artifacts directly from local SeaweedFS S3 without hitting upstream mirrors repeatedly.

### Stage 2 — Per-VM Ephemeral Verification (`try / finally`)
1. **Preflight:** Confirm `<transient/>` on `sda`. Start VM if stopped (or reuse already-running VM when `--reuse-running` is set), then wait for `vmexec --ping`.
2. **Agent Bootstrap (Zero Secret Leaks):**
   - Inside the guest via `vmexec -p`, download `rmm-agent.exe` and `ca.pem` from `https://10.0.2.2:38443/api/v1/agent-binary/windows/amd64` and `/api/v1/ca.pem`.
   - Pass the enrollment token through a short-lived temp file (deleted immediately after enrollment—never CLI arguments and never QGA `env`, which replaces the Windows environment block).
   - Run `ci/remote/agent-smoke.ps1` and parse `RMM_CI_RESULT={...}` (`agent_id`, `os`, `build`, `tpm_present`).
3. **API & End-to-End Checks (`ci/smoke_api.py`):**
   - Agent online presence + signed PowerShell script execution (`exit_code == 0`).
   - Local Users scan + Local LAPS rotate & audited one-time reveal.
   - BitLocker scan (`--expect-tpm` on `Windows 11 x64`).
   - **Stateful Test App Deployments (`--deploy-apps 7zip,notepadplusplus,rustdesk`):**
     - Assigns each package via `POST /api/v1/deployments` and polls `GET /api/v1/deployments/{id}` until `status == "installed"` (exercising both MSI and NSIS installers, SeaweedFS presigned GET, SHA-256 verification, and Registry `DisplayVersion` satisfaction).
   - **RustDesk Functional Verification (`--verify-rustdesk`):**
     - Confirms `C:\Program Files\RustDesk\rustdesk.exe` is installed and the `RustDesk` Windows service is running.
     - Invokes `POST /api/v1/agents/{id}/rustdesk-jit` to rotate an ephemeral 32-char OTP, waits for the signed JIT job to exit `0`, and confirms `RUSTDESK_ID=<digits>` is returned and matches a valid non-empty Peer ID (plus verifies `rustdesk_id` populates on agent heartbeat).
4. **Failure Forensics & Guaranteed Teardown (`finally`):**
   - Collect `C:\RMMAgentCI\agent.log` on failure into `ci/artifacts/<run-id>/<vm>/`.
   - Shut down any VM started by CI (`virsh shutdown`, fallback `virsh destroy`) and confirm `.TRANSIENT-*` overlays are deleted while base `.qcow2` files remain untouched.
   - Tear down `docker compose -p rmmci down -v` and write `ci/artifacts/<run-id>/summary.json`.

---

## 4. Golden Base Image Maintenance (Manual, Outside CI)

Automated local CI **never** commits changes to base `.qcow2` images. To apply monthly Windows Updates or update `qemu-ga` in a base image, follow the `vm-env-control` skill's explicit merge workflow (`suspend → copy .TRANSIENT → resume & shutdown → qemu-img commit → qemu-img check`), keeping `/home/ivan/vmware/*/` permanently read-only as the factory rollback source.

---

## 5. GitHub-Side Release & Security Pipelines (Complementary)

Two GitHub Actions workflows complement the local lab without depending on it:

### 5.1 Release pipeline (`.github/workflows/release.yml`)

- **Triggers:** push of a `v*` tag (full publish), or `workflow_dispatch` with an
  optional existing `tag` input (full publish) / without one (build-only dry run).
- **Jobs:** `Test` (go vet + `go test -p 1 ./...` against a throwaway
  `postgres:17` service; Valkey-dependent tests skip) → `Build Server & Image`
  (`scripts/build-server.sh`: web console + Windows/Linux agents + `rmm-server`
  with the **pinned, SHA-256-verified upstream RustDesk MSI** embedded; container
  image pushed to `ghcr.io/<lowercased-repo>:<tag>` and `:latest`) → `Release`
  (GitHub Release bound to the tag: server, agents, combined `checksums.txt`,
  auto-generated notes).
- **Notably absent:** the RustDesk sidecar-fork Windows build was removed from
  CI (see `docs/shared/rustdesk.md` — the fork recipe stays a local opt-in).

### 5.2 Security pipeline (`.github/workflows/security.yml`)

- **Triggers:** weekly cron (Mondays 05:00 UTC), `workflow_dispatch`, and PRs
  touching lockfiles/Dockerfile/compose files.
- **Scans:** `govulncheck` (reachable Go vulns), OSV lockfile scan (Go + npm),
  `npm audit` (prod-only, high+), Trivy IaC scan honoring `.trivyignore` waivers.

### 5.3 Update bot

`.github/dependabot.yml` opens weekly grouped update PRs (gomod, npm, GitHub
Actions, Dockerfile, compose). `renovate.json` exists as an alternative — install
the Renovate app **or** keep Dependabot, not both, to avoid duplicate PRs.
