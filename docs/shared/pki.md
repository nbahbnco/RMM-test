# Module: `pkg/pki` — The Cryptographic Backbone

**Location:** `pkg/pki/pki.go` · **Used by:** server (startup, enrollment, script dispatch) and agent (verification only)

## Why this module exists

The RMM platform has a fundamental trust problem: the control plane tells thousands of
endpoint machines to run arbitrary code (scripts, installers, registry edits, agent
binaries). If an attacker compromised the API, the database, or the network path, they
could inject malicious commands and every endpoint would obey them.

`pkg/pki` solves this with two independent layers of cryptography:

1. **A private Root CA + mTLS** — proves *who is talking*. Endpoints authenticate to the
   server with unique client certificates, and the server authenticates itself with a TLS
   certificate. Nothing on the wire is trusted anonymously.
2. **An Ed25519 signing keypair** — proves *what may run*. Every executable payload
   (script body, agent release) is signed by the control plane, and each endpoint
   verifies the signature against a public key it pinned at enrollment time — *before*
   executing anything, even after TLS is already established.

The design rule: **TLS protects transport; signatures protect against a compromised
control plane itself.** An attacker who steals the database still cannot run a single
script on an endpoint, because they cannot forge an Ed25519 signature.

## What the module contains

Everything revolves around the `Bundle` struct — the control plane's entire secret set:

| Field | Purpose |
| :--- | :--- |
| `CACertPEM` / `CAKeyPEM` | The Root CA (ECDSA P-256, 10-year validity). Signs everything else. Persisted so it survives restarts. |
| `ServerCertPEM` / `ServerKeyPEM` | TLS certificate for the server endpoints (`:8443` mTLS gateway), with SANs for configured hosts/IPs. |
| `ScriptPrivKey` / `ScriptPubKey` | Ed25519 keypair for signing scripts and agent releases. The public half is handed to each agent at enrollment ("pinning"). |

### Lifecycle functions

- **`GenerateBundle(hosts)`** — one-time genesis: creates Root CA → server TLS cert
  (SANs = `localhost`, `127.0.0.1`, `::1` plus any configured hosts) → Ed25519 keypair.
- **`ParseBundle(...)`** — reconstructs the bundle from persisted PEM/hex on every server
  boot. Notably, it *self-heals the server certificate*: if the cert is missing, expires
  within 7 days, or no longer covers a newly configured host/IP SAN, it silently reissues
  a fresh server cert from the same CA. Operators never have to think about server cert
  rotation.

### Issuing agent identities

- **`GenerateAgentKeyAndCSR(hostname)`** — runs **on the endpoint**: generates an ECDSA
  P-256 key locally and a CSR. The private key never leaves the machine.
- **`SignAgentCSR(csrPEM, agentID, orgID)`** — runs **on the server** during enrollment:
  validates the CSR signature, then issues a 2-year client certificate with
  `CN=agentID` and `O=orgID`. This is elegant: the agent's identity and tenant
  membership are encoded *in its certificate subject*, so the mTLS layer itself knows
  which agent (and which organization) is connected before any application code parses a
  message. Also returns the SHA-256 fingerprint of the cert for audit records.

### Script signing (the payload gate)

- **`CanonicalScriptPayload(shell, body)`** — builds the exact bytes that get signed:
  `"rmm-script-v1\n" + lowercase(shell) + "\n" + body`. Two deliberate normalizations:
  CRLF → LF (so Windows/Unix line-ending differences never invalidate a valid signature)
  and lowercased shell name. The `rmm-script-v1` prefix is a domain separator so a
  signature can never be replayed as some other kind of message.
- **`SignScript` / `VerifyScript`** — server signs (hex output travels in the job
  dispatch); agent verifies against its pinned public key immediately before spawning
  the process. Verification failure = job refuses to run.

### Agent release signing (self-update gate)

- **`CanonicalAgentReleasePayload` / `SignAgentRelease` / `VerifyAgentRelease`** — the
  same pattern, domain-separated with `rmm-agent-release-v1`, covering the tuple
  `(version, os, arch, sha256)`. The agent verifies this *before even downloading* the
  new binary, then separately checks the downloaded file's SHA-256. This is what makes
  the A/B self-updater safe: a hostile release can't masquerade as an upgrade.

### TLS configuration

- **`ServerTLSConfig()`** — returns a **TLS 1.3-only** server config using
  `ClientAuth: VerifyClientCertIfGiven`. This is a deliberate subtlety:
  - `POST /api/v1/enroll` on `:8443` is legitimately pre-identity (the agent has no
    cert yet — it presents a bootstrap token instead), so client certs are *optional*
    at the TLS layer.
  - The agent WebSocket endpoint `/agent/ws` compensates by strictly requiring
    `len(r.TLS.VerifiedChains) > 0` in application code. mTLS is therefore mandatory for
    all *authenticated* traffic while enrollment remains possible.

## How it fits with other modules

```
rmm-server boot ──▶ ParseBundle/GenerateBundle ──▶ persists PEMs to PostgreSQL (db)
agent install    ──▶ GenerateAgentKeyAndCSR ──▶ /enroll ──▶ SignAgentCSR
script dispatch  ──▶ SignScript (api/hub) ──▶ VerifyScript (agent executor)
agent upgrade    ──▶ SignAgentRelease (api) ──▶ VerifyAgentRelease (agent updater)
```

## Gotchas & notes

- The CA private key and Ed25519 private key are stored in PostgreSQL (via
  `internal/server/db`) — losing that DB row means re-enrolling every agent.
- Agent client certs are valid for 2 years; there is currently no revocation list —
  revocation is done by deleting the agent record server-side.
- Everything is pure Go stdlib (`crypto/*`); no CGO, no external dependencies.
