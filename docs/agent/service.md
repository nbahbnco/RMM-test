# Module: `internal/agent/service` — Windows SCM integration (stay-alive shell)

## Why this module exists

An RMM agent that can die is worse than no agent: fleets silently go dark.
On Windows the only first-class way to guarantee "runs at boot, runs before
anyone logs in, restarts when it crashes" is a real **Service Control
Manager** service. This module is the thin, boring adapter that lets the same
`run` loop the developer runs in a terminal become a LocalSystem auto-start
service — and nothing else.

## What it is

Windows: a real SCM registration + run adapter over `x/sys/windows/svc`.
Unix (`service_unix.go`): everything returns "Windows SCM is not applicable"
errors — Linux deployments are expected to bring their own systemd unit.

## The service identity

| Constant | Value |
|---|---|
| `ServiceName` | `RMMAgent` (SCM key) |
| `ServiceDisplayName` | `RMM Endpoint Agent` |
| `ServiceDescription` | "…mTLS Script & Deployment Engine" |

Registered **StartAutomatic, LocalSystem** (the default service account —
which is what gives jobs SYSTEM-level PowerShell; see `docs/agent/executor`).

## Lifecycle commands

```mermaid
flowchart TD
    A["rmm-agent install"] --> B["Install(): SCM CreateService<br/>args: run [--dir …]"]
    B --> C["Start(): s.Start()"]
    C --> D["svc.Run → Execute()"]
    D --> E["goroutine: runFn(ctx)"]
    E -.->|exit w/ err| F["return exitcode 1<br/>(SCM recovery actions fire)"]
    G["rmm-agent stop"] --> H["Control(Stop), poll ≤15 s"]
    H --> I["cancel() → runFn returns → Stopped"]
    J["rmm-agent uninstall"] --> K["Control(Stop) then s.Delete()"]
```

- `IsServiceSession()` — how `main` decides: service context → `RunAsService`,
  interactive context → run the loop in-process (dev UX: `run` in a console
  just works).
- `Execute()` accepts **Stop + Shutdown only**; on either it `cancel()`s the
  context, waits up to 10 s for the run loop (which drains/closes its WSS),
  then reports Stopped. The runFn itself never knows it's in a service.
- `Install()` refuses if the service already exists, and sets **crash
  recovery**: restart after 5 s, then 15 s, then 30 s (24 h reset period) —
  the belt to the loop's suspenders: the client reconnect logic handles
  network blips; SCM restart handles process death.
- `Stop()` polls `Query()` until Stopped or 15 s timeout — so scripts
  wrapping `rmm-agent stop` (e.g. the updater, see `docs/agent/updater`)
  get a synchronous stop.
- `Install(configDir)` passes `run --dir …` through, keeping the service and
  a manual run pointed at the same `state.json` (see `docs/agent/config`).

## Gotchas & notes

- There is **no `service.go`** — the package is entirely build-tagged
  (`windows` / `!windows`), so the SCM dependency never links into Unix
  binaries.
- Install/Uninstall need an elevated shell; the error text says so ("run as
  Administrator") because the failure mode otherwise confuses people.
- Recovery-action failures are ignored (`_ = s.SetRecoveryActions…`) — a
  machine where SCM rejects the recovery policy still gets a working service;
  crash-restart is nice-to-have, registration is must-have.
- Updates must go `Stop() → swap binary → Start()`; the updater's whole dance
  relies on this package's synchronous stop (see `docs/agent/updater`).

## See also

`docs/shared/entrypoints` (the `install/start/stop/run` subcommands),
`docs/agent/config` (the `--dir` contract), `docs/agent/updater`.
