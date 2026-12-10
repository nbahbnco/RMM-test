# Module: `cmd/` — The Two Entry Points

**Location:** `cmd/rmm-server/main.go`, `cmd/rmm-agent/main.go`

These are the only two `main` packages. Both are intentionally thin: wiring and
process lifecycle only — all behavior lives in `internal/`.

---

## `rmm-server` — the Control Plane

A single static binary (`CGO_ENABLED=0`) that hosts *both* faces of the platform on two
listeners:

| Listener | Default | Face |
| :--- | :--- | :--- |
| `RMM_AGENT_LISTEN` | `0.0.0.0:8443` | **Agent gateway**: TLS 1.3 mTLS. `POST /api/v1/enroll` + `GET /agent/ws`. Handler = `api.AgentMux()`. |
| `RMM_ADMIN_LISTEN` | `0.0.0.0:8090` | **Technician face**: plain HTTP REST API + embedded web console (`ui.html`). Handler = `api.AdminMux()`. |

### Boot sequence (in strict order)

1. **PostgreSQL** — `db.New` connects (pgx pool) and runs schema migrations inline.
2. **Valkey** — `valkey.New` connects the ephemeral-state/queue/pub-sub engine.
3. **SeaweedFS S3** — `storage.NewS3` with a 15×2s retry loop, because in
   `docker-compose` the S3 gateway often warms up slower than the server.
4. **PKI** — `store.LoadOrCreatePKI(sanHosts)` loads the Root CA / server cert /
   Ed25519 keys from the `system_pki` table (or generates + persists them on first
   boot). SANs = `localhost`, `127.0.0.1`, the public host, *every* IPv4 address on the
   machine, plus `RMM_EXTRA_SANS`. Then `ServerTLSConfig()` builds the TLS 1.3 config.
5. **Seeding** — idempotent `Ensure*` calls create the default Organization, the first
   bootstrap enrollment token (logged once at startup), the five default global computer
   groups, and the four baseline monitor rules.
6. **Auth bootstrap** (`bootstrapAuthAndOIDC`) —
   - If zero users exist: create break-glass `admin@rmm.local`
     (`RMM_ADMIN_EMAIL`/`RMM_ADMIN_PASSWORD`; a random password is generated and logged
     once if unset).
   - If `RMM_OIDC_ISSUER` + `RMM_OIDC_CLIENT_ID` are set: upsert an OIDC provider
     declaratively (all `RMM_OIDC_*` knobs — group claim, role group lists, default role).
   - If `RMM_AUTH_ENFORCE=true`: flip the strict-RBAC switch in `auth_settings`.
7. **Runtime objects** — `hub.New(...)` (the agent connection hub) with
   `StartReconciler(ctx)` (the background desired-state engine), then `api.New(...)`
   gluing store + Valkey + S3 + hub + PKI together.
8. **Serve** both HTTP servers in goroutines; wait for SIGINT/SIGTERM; 10s graceful
   shutdown of both.

### Configuration surface (all env, all optional)

`RMM_PG_DSN`, `RMM_VALKEY_ADDR`, `RMM_PUBLIC_HOST`, `RMM_S3_ENDPOINT/_ACCESS_KEY/
_SECRET_KEY/_BUCKET`, `RMM_AGENT_LISTEN`, `RMM_ADMIN_LISTEN`, `RMM_AGENT_WS_URL`,
`RMM_EXTRA_SANS`, plus the `RMM_OIDC_*` / `RMM_ADMIN_*` / `RMM_AUTH_ENFORCE` set above.

A nice default: if `RMM_PUBLIC_HOST` is unset, `detectPrimaryLANIP()` figures out the
"main" LAN IP the OS would use for outbound traffic (a UDP dial trick — no packets are
sent). That IP becomes the host baked into the `wss://…/agent/ws` URL handed to agents
at enrollment, so a zero-config boot works on a LAN. (Note: the UDP-dial target address
is a hardcoded probe address, e.g. a LAN gateway; on a host with no route it falls back
to `127.0.0.1`, which only works for local testing.)

---

## `rmm-agent` — the Endpoint Agent

A single static binary that doubles as **one CLI with subcommands** and **one Windows
service**. This "self-contained executable" choice is deliberate: one file is copied to
`C:\Program Files\RMMAgent\`, and *that same file* enrolls itself, runs itself, installs
itself as a service, and even updates and rescues itself.

| Subcommand | What it does |
| :--- | :--- |
| `enroll --server --token [--ca] [--dir]` | Generate key+CSR locally, `POST /api/v1/enroll`, save identity (client cert, pinned script pubkey, WS URL) into the state dir (`C:\ProgramData\RMMAgent` by default). |
| `run` | Foreground/service mode: `client.NewAgent` then `ag.Run(ctx)`. If launched by the Windows SCM (`service.IsServiceSession()`), it instead registers with the Service Control Manager via `service.RunAsService`. |
| `install` / `uninstall` / `start` / `stop` | Manage the `RMMAgent` LocalSystem Windows service. |
| `apply-update --target --slot-b --slot-a …` | *(invoked detached by the updater, not by humans)* the A/B slot-swap transaction — see `internal/agent/updater`. |
| `watchdog` | *(invoked by the 5-minute `RMMAgentWatchdog` scheduled task)* health/rescue check — see `internal/agent/updater`. |

### Logging convention

In service mode stdout goes nowhere useful, so logs are written to
`<stateDir>\rmm-agent.log` (mode `0600`); in foreground mode they are mirrored to both
stdout and the log file.

### Cross-platform note

The `main` package itself is OS-neutral. Platform specifics (Win32 service, ConPTY,
registry…) hide behind build tags inside `internal/agent/*` (`*_windows.go` vs
`*_other.go`), so the same tree cross-compiles for Linux/macOS today, even though only
the Windows feature set is complete.

## How the two binaries relate

```
rmm-agent enroll ──HTTPS──▶ :8443 /api/v1/enroll      (bootstrap token → client cert)
rmm-agent run    ──WSS───▶ :8443 /agent/ws            (persistent mTLS, jobs in, results out)
technician browser ─HTTP─▶ :8090 /api/v1/*            (RBAC-gated REST + SSE + terminal WS)
```

The technician face and the agent face never share a port: one is a TLS-pinned machine
surface, the other a browser surface.
