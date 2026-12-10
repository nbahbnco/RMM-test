# Module: `internal/server/auth` — OIDC/SSO Engine & Password Cryptography

**Location:** `internal/server/auth/` — `oidc.go` (711 lines), `password.go`, `probe.go` ·
**Design constraint:** pure Go stdlib, `CGO_ENABLED=0`, **zero new dependencies** (no
`go-oidc`, no `golang.org/x/oauth2`)

## Why this module exists

Enterprise buyers already run Keycloak, Authentik, Entra ID, or Okta. The console must
delegate authentication to them without dragging in a heavy auth framework. This package
implements the OIDC Authorization Code + PKCE flow from first principles — about 700
lines that cover discovery, token exchange, JWT signature verification (RSA *and* EC
families), claim mapping, and password hashing primitives.

The "zero new deps" rule is deliberate: the whole server binary stays static, auditable,
and free of transitive supply chain surface for its most security-critical path.

## The OIDC flow, as this module choreographs it

(`api/auth.go` drives the HTTP side; this package provides the machinery.)

1. **`Discover(issuer)`** — fetches `/.well-known/openid-configuration`, caches it
   (`cachedDiscovery` with `fetchedAt`); `refresh=true` forces a live fetch.
2. **`PKCEChallenge()` + `BuildAuthURL`** — generates a code verifier, sends only its
   `S256` hash; `state`/`nonce`/verifier are parked in Valkey (`valkey.SaveOIDCState`)
   and consumed atomically at callback (`ConsumeOIDCState` → `GETDEL`). CSRF and
   code-injection defense are therefore one-time-use by construction.
3. **`ExchangeAndVerify(code, state…)`** — POSTs the code to the token endpoint
   (with client secret if the provider has one — public PKCE clients work too), then:
   - **`verifyIDToken`** — parses the JWS header (`alg`/`kid`), looks the key up in
     **`getJWKS`** (cached; on unknown `kid` it force-refreshes once — that's the
     *key-rotation retry*), and calls `verifyWithJWKS`.
   - Validates `iss`, `aud` (`audienceContains`), `exp`/`iat` clock windows, and the
     `nonce` against the parked state.
   - Best-effort **`fetchUserInfo`** enrichment when the ID token lacks `email`/`name`
     (providers that keep claims slim).
4. Returns a **`VerifiedIdentity`** (subject, email, display name, groups, role, raw
   claims) — `api/auth.go` uses it for JIT user provisioning + session creation.

### JWT verification internals

Hand-rolled but disciplined: `hashByAlg` maps `RS256/384/512` + `ES256/384/512` to the
right hash; `parseRSAPublicKey`/`parseECPublicKey` decode JWK `n/e` and `crv/x/y` fields;
`verifyJWTWithJWK` accepts **only those six algorithms**, hard-checks the JWK `kty`
matches the alg family (RSA key ↔ RS*, EC key ↔ ES*), verifies RSA via
`rsa.VerifyPKCS1v15`, and ECDSA by splitting the JOSE fixed-width `r||s` signature and
calling `ecdsa.Verify`. Anything else — `none`, `HS*`, `PS*` — hits the `default`
branch and is rejected. `verifyWithJWKS` pre-filters candidate keys by `use` (`sig`)
and `kid`.

### Algorithm-skew defense note

`alg` is taken only from the JWS header and must be consistent with the JWK `kty`
looked up by `kid` — there is no "trust the header's alg and pick a verifier" path that
classic JWT-bypass attacks exploit. `verifyWithJWKS` filters candidate keys by `use`/`kid`.

## Group → role mapping

- **`extractGroups(claims, configuredClaim)`** — walks *dot paths* (`realm_access.roles`
  nested maps) for the configured claim **plus** built-in fallbacks `groups`, `roles`,
  `realm_access.roles`; accepts `[]string`, `[]any`, or a comma/space/semicolon-separated
  string; de-duplicates case-insensitively. This one function is why the Keycloak,
  Authentik, Entra, and Okta presets need almost no per-provider code.
- **`MapGroupsToRole(...)`** — strict precedence **admin > operator > viewer**: the first
  tier whose configured group list intersects the user's groups wins (case-insensitive).
  Otherwise the provider's `DefaultRole` applies; `deny` returns an explicit access-
  denied error. Fail-closed by default (`""` default → `viewer`, never `admin`).

## `password.go` — the break-glass side of auth

For the local `admin@rmm.local` account (and any local user when SSO is down):
- **`HashPassword`** — PBKDF2-HMAC-SHA256, **210,000 iterations**, 16-byte random salt,
  32-byte key, encoded self-describing: `pbkdf2_sha256$iters$salt$hash` (iteration count
  travels with the hash, so it can be raised later without breaking old rows; verification
  refuses anything under 10k iterations). Minimum 8-char passwords.
- **`VerifyPassword`** — re-derives and compares with `subtle.ConstantTimeCompare`.
- **`RandomToken(n)`** — crypto-random URL-safe base64; used for break-glass passwords,
  session tokens, enrollment tokens, JIT reveal tokens.

## `probe.go` — the "Test Discovery" button's backend

**`ProbeProvider(issuer)`** does *uncached* discovery + JWKS fetch and returns a summary
(issuer, endpoints, key `kid`s/algos) so the console's **Test Discovery & JWKS** action
can tell a technician "your provider is unreachable / keys look fine" *before* anyone
gets locked out by a bad config.

## How it fits with other modules

```
api/auth.go           ──▶ BuildAuthURL / ExchangeAndVerify / MapGroupsToRole / HashPassword
valkey                ──▶ SaveOIDCState / ConsumeOIDCState / session store (this pkg has no storage of its own)
db/auth.go            ──▶ oidc_providers rows are mapped into OIDCProviderConfig
cmd/rmm-server        ──▶ RandomToken + HashPassword for break-glass bootstrap
api/auth_middleware.go──▶ role strings ("admin"/"operator"/"viewer") compared against MapGroupsToRole output
```

Note this package is deliberately **stateless**: all persistence (providers, users,
sessions) lives in `db` and `valkey`; `auth` is pure crypto + protocol + policy math.

## Gotchas & notes

- `oidc_test.go` covers discovery/JWKS/mapping with a built-in test IdP; extend it
  before touching verification code.
- No refresh-token flow: sessions live in Valkey with their own TTL; console re-auth
  goes through SSO again. Intentional simplification.
- `EndSessionEndpoint` is parsed for future RP-initiated logout but currently sign-out
  only deletes the local session.
