# Module: operations — building, running & smoke-testing the stack

## Why this doc exists

The server code is only half of "how does this thing run". This doc maps the
repo's operational surface: the Makefile, the Docker Compose dev/lab stack,
the SeaweedFS S3 configuration, and the Windows-fleet smoke harness. Nothing
here is magic — it's a static binary plus three well-known neighbors.

## Build (`Makefile`)

| Target | What it does |
|---|---|
| `build` | `CGO_ENABLED=0` builds: `bin/rmm-server`, `bin/rmm-agent` (linux/amd64), `bin/rmm-agent.exe` (windows/amd64) |
| `test` | `go test -race ./...` |
| `up` / `down` / `logs` | `docker compose -f deploy/docker-compose.yml` lifecycle (up builds the server first) |

**Cross-compile is the point**: CGO-free everywhere means the Windows agent
is built from Linux in one line (`docs/agent/*` explains why every module is
careful about that), and the server runs in a bare `alpine` container.

## The Compose stack (`deploy/docker-compose.yml`)

```mermaid
flowchart TD
    subgraph compose["docker compose"]
        PG["postgres:17-alpine<br/>127.0.0.1:15432"]
        VK["valkey:8 (AOF yes)<br/>127.0.0.1:16379"]
        S3["seaweedfs server -s3<br/>container :8333 → host :18333"]
        SRV["rmm-server (alpine 3.21)<br/>bind-mounts ../bin/rmm-server:ro"]
    end
    SRV -->|RMM_PG_DSN| PG
    SRV -->|RMM_VALKEY_ADDR| VK
    SRV -->|RMM_S3_ENDPOINT<br/>http://RMM_PUBLIC_HOST:18333| S3
    AGENTS["Windows agents (LAN)"] -->|mTLS :8443| SRV
    AGENTS -->|presigned GET/PUT| S3
    ADMINS["browsers"] -->|:8090| SRV
```

Design notes:

- **Infrastructure ports bind to `127.0.0.1`** (15432/16379) — Postgres and
  Valkey are never LAN-exposed; only the server's 8443 (agent mTLS) and 8090
  (console), plus SeaweedFS 18333, are published publicly.
- **`RMM_PUBLIC_HOST` is load-bearing**: presigned S3 URLs embed the
  endpoint host, so the server signs URLs pointing at the *LAN address
  agents can reach* (`http://<public-host>:18333`), not the internal
  compose DNS name. Agents download artifacts directly from SeaweedFS —
  binaries never proxy through the Go server (`docs/server/storage`).
- `depends_on` is healthcheck-gated for PG/Valkey (`pg_isready`,
  `valkey-cli ping`); the server expects to run migrations at boot
  (`docs/server/db`).
- `deploy/seaweedfs/s3.json` defines the one S3 identity (`rmm-access-key`,
  Admin/Read/Write/…) used for `RMM_S3_ACCESS_KEY/SECRET`; bucket
  `rmm-artifacts` holds packages/releases/logs.
- **These credentials are dev defaults** (`rmm_dev_password`,
  `rmm-secret-key-change-in-prod`, admin console over plain HTTP at :8090
  behind whatever TLS you front it with). Treat the compose file as a lab
  stack: change secrets, front :8090 properly, and pin image tags
  (`seaweedfs:latest` floats) before anything real hangs off it.
- Server PKI/material state (CA, server cert, signing keys, enrollment
  tokens) lives on the server's state dir, not in the stack — see
  `docs/shared/entrypoints` and `docs/shared/pki`.

## Fleet smoke harness (`ci/`)

Not CI-service config — a **real-hardware matrix runner** you drive yourself:

- `ci/targets.example.json` → copy to git-ignored `ci/targets.json` (or pass
  the same JSON via the `RMM_CI_TARGETS` secret): the Windows machines
  reachable over **OpenSSH** (Win10/Win11/Srv2019/2022/2025-DC, with
  `domain_joined`/`tpm` tags that map to honest `--domain-joined`/
  `--expect-tpm` expectations).
- `ci/remote/agent-smoke.ps1` — runs *on* each target: installs the freshly
  built agent, **enrolls it with the token from `RMM_CI_ENROLL_TOKEN` env
  (never argv — process lists leak)**, waits for the service to connect,
  then uninstalls everything on exit (`-KeepInstalled` to poke around).
- `ci/smoke_api.py` — stdlib-only driver against the technician API for one
  enrolled agent: script exec, local-users scan, **Local LAPS rotate +
  audited reveal**, BitLocker scan, optional AD directory sync; writes a
  JSON report, exits non-zero on failure. Statuses are
  `pass|fail|skip` — **skips never fail the run but are recorded**, so the
  matrix of what was actually exercised per OS stays honest.

The message of the harness: this project's "tests" run against the real
thing — WUA, BitLocker, AD, LAPS don't meaningfully mock.

## Console screenshot lab (`.lab/`, feeds `docs/images/`)

The Console tour in `docs/README.md` is powered by real captures, not mocks:
`node .lab/run-lab.mjs` orchestrates the whole thing end-to-end and writes
13 section PNGs into `docs/images/`, then tears itself down.

- **Fully isolated stack**: its own compose file (`.lab/rmmshot.yml`) with
  its own Postgres/Valkey/SeaweedFS (project `rmmshot`, volumes created and
  `down -v`'d inside the run) on offset ports (25432/26379/28333) and its
  own server instance on `127.0.0.1:18090/18443`. It never touches the main
  `deploy/` stack or any real enrollment/agent data.
- **Real content**: a throwaway break-glass admin, a freshly enrolled
  loopback Linux agent (`bin/rmm-agent`, state in `.lab/agent-state`), a
  couple of seeded script jobs (one succeeds, one fails on purpose) and two
  saved scripts — so the tables aren't screenshots of empty states.
- **Headless capture**: spawns `chromium --headless=new --remote-debugging-
  port`, drives the console over CDP (login in-page, `switchView(...)` per
  sidebar section, `Page.captureScreenshot` at 1680×950@2x).
- **Cleanup is automatic**: every process it spawns (server, agent,
  chromium) and every container/volume is killed/removed in its `finally`
  block — rerunning is idempotent and leaves nothing behind besides the
  images.
- Windows-only panels (BitLocker, LAPS, AD, WU, registry) render their
  *empty* states against the Linux test agent — honest product chrome,
  sparse data. Re-shoot against a Windows target to enrich them.

## Gotchas & notes

- `up` mounts `bin/rmm-server` **read-only** — rebuild (`make build`) then
  `docker compose restart rmm-server`; compose won't notice a new binary.
- Agents enroll against `https://RMM_PUBLIC_HOST:8443` — the cert/PKI must
  cover the name agents actually use (`docs/agent/client` TOFU pinning makes
  later hostname changes CA-visible, not silently breakable).
- Valkey AOF is on so queue/presence/audit-reveal state survives restarts —
  though everything there is replayable except the ephemeral reveal secrets,
  which intentionally are not.

## See also

`docs/shared/deployment.md` (production Docker Compose, Podman/Quadlet, Kubernetes, Swarm, GHCR & URL migration),
`docs/shared/entrypoints` (server/agent env vars + subcommands),
`docs/server/storage` (S3 buckets/presign), `docs/server/db` (migrations),
`docs/shared/pki` (what lives in the state dir).
