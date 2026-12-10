# Module: `internal/agent/config` — agent identity files & version stamp

## Why this module exists

Everything the agent does is anchored on "who am I and where is my stuff":
which agent-ID/cert proves its identity, which server to call, which public
key is allowed to sign its jobs. That state is tiny, but it must live in one
predictable, locked-down place whether the agent runs as `LocalSystem` on
Windows or root on Linux. This package is the single definition of that
layout — and of `AgentVersion`, the version string the server matches updates
against.

## What it is

One file, ~90 lines: no logic beyond defaults and safe file I/O.

## The on-disk layout (`Paths`, `ResolvePaths`)

```
<dir>/state.json   — identity: agent_id, org_id, agent_ws_url, script_sign_pub_key_hex
<dir>/agent.crt    — mTLS client cert from the CA (CN=agentID, O=orgID)
<dir>/agent.key    — its private key (generated locally at enroll; never leaves)
<dir>/ca.crt       — the pinned server CA (verify chain + hub cert)
<dir>/agent.log    — the log file (paths convention; written by main's logger)
```

`DefaultDir()` picks the right home per platform:

| Context | Directory |
|---|---|
| `RMM_AGENT_DIR` set | that (test/dev override) |
| Windows | `%ProgramData%\RMMAgent` (LocalSystem-writable, not user-profile) |
| Unix as root | `/etc/rmm-agent` |
| Unix otherwise | `~/.rmm-agent` (dev runs) |

## `State` — the enrolled identity

| Field | Meaning |
|---|---|
| `AgentID` / `OrgID` | server-issued UUIDs (also in the cert's CN/O) |
| `AgentWSURL` | where to reconnect (`wss://…:8443/agent/ws`) |
| `ScriptSignPubKeyHex` | **pinned Ed25519 hub signing key**: every job's payload is signature-checked against this before execution (see `docs/agent/client`) |

Pinning at enroll (TOFU) instead of trusting the Web PKI is what lets the
agent refuse a malicious-CA-signed or key-swapped server later — key rotation
requires re-enrollment by design.

## File hygiene (`SaveState`)

`SaveState` writes cert/key/CA/state.json atomically-enough for its threat
model with **0700 dir / 0600 private material** (CA is 0644 — public), so the
agent's private key is never readable by ordinary local users. Enrollment is
the only writer; `LoadState` is read-only at start of `run`.

## Gotchas & notes

- `AgentVersion` is a compile-time constant — the server's `agent_versions`
  table and `agent_update` job comparison (see `docs/shared/versionutil`)
  compare against exactly this string. Bumping it without shipping a real
  binary makes the server advertise a nonexistent release.
- Deleting the directory is equivalent to re-enrollment; the server row stays
  until an operator decommissions it (the agent re-enrolls as a *new* id).
- No config file besides `state.json`: server URL and trust come from CLI
  flags at enroll time; everything else is fixed policy.

## See also

`docs/shared/entrypoints` (the mains that consume these paths),
`docs/shared/pki` (what the cert/CA/key pair means), `docs/agent/client`.
