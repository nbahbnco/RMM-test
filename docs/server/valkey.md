# Module: `internal/server/valkey` — Ephemeral State, Presence & Live Streams

**Location:** `internal/server/valkey/` (`client.go`, `auth.go`, `jit_ad.go`, `local_users.go`) ·
**Engine:** Valkey (Redis-compatible), accessed via `github.com/redis/go-redis/v9`

## Why this module exists

PostgreSQL is the durable source of truth, but three kinds of data are actively *harmful*
there: high-frequency telemetry, transient streaming buffers, and plaintext secrets.
Valkey is the answer to all three — fast, TTL-native, and intentionally forgettable.

This package wraps the raw Redis client in a domain API. Nothing else in the server
builds key names by hand; every key shape lives here (all prefixed `rmm:`).

The guiding principle for **secrets**: JIT AD passwords, reset passwords, and BitLocker
recovery keys are held *only* here, under short TTLs, with explicit **burn** operations —
they are never written to PostgreSQL. "Reveal/burn" UX is implemented directly as
get/del on these keys.

## Key namespaces

| Key pattern | Contents | Lifetime |
| :--- | :--- | :--- |
| `rmm:presence:<agentID>` | RFC3339 timestamp of last touch | TTL-refreshed by heartbeats; deleted on disconnect; **the** online/offline source of truth |
| `rmm:telemetry:latest:<agentID>` | latest `TelemetryPayload` JSON | 15 min |
| `rmm:telemetry:series:<agentID>` | list, last 60 samples (`LPUSH`-style ring via `RPush`+`LTrim -60`) | 24 h |
| `rmm:job:chunks:<jobID>` | buffered live stdout/stderr chunks | 1 h |
| `rmm:job:pub:<jobID>` | Pub/Sub channel for the same chunks + `{"done":true}` sentinel | — |
| OIDC state keys (`auth.go`) | PKCE verifier + nonce + redirect + provider during Authorization Code flow | minutes; **GetDel** = one-time use |
| session keys (`auth.go`) | `SessionRecord` (user, role, email…) behind `HttpOnly` cookie tokens | sliding session TTL |
| JIT AD password keys (`jit_ad.go`) | plaintext ephemeral AD account password | session TTL; explicit `BurnJITPassword` |
| ephemeral secret keys (`local_users.go`) | namespace+id scoped one-off secrets (local-user resets, live BitLocker recovery keys) | short TTL; explicit burn |

## Notable operations & why they're shaped that way

- **`OnlineSet(agentIDs)` / `GetLatestTelemetryMap(agentIDs)`** — batch `MGET` in a
  single round-trip. The fleet dashboard calls this for every page load; a per-agent
  query loop would be a latency disaster at 10k endpoints.
- **`MarkOnline` on connect and on *every* inbound agent message (90 s TTL),
  `MarkOffline` on clean disconnect** — presence *is* the TTL: a crashed or partitioned
  agent silently goes offline when the key lapses, with no failure-detection code
  needed anywhere.
- **`SaveTelemetry`** — one pipeline: `SET latest` + `RPUSH` + `LTRIM -60..-1` +
  `EXPIRE`. The 60-sample window is exactly what the console sparklines draw (~30 min at
  30s cadence). Sparkline history is deliberately *not* kept longer or moved to a
  time-series DB; the durable record lives in `agent_inventories` snapshots instead.
- **`PublishJobChunk`** — dual-writes each chunk: `RPUSH` to the replay list *and*
  `PUBLISH` to the live channel. This solves the "late subscriber" race: when a
  technician opens the Live Output Drawer mid-job (or after a page refresh), the SSE
  handler first replays `GetBufferedChunks`, then tails `SubscribeJob`, then
  `PublishJobDone` tells the browser to close the stream.
- **`ConsumeOIDCState`** — uses atomic `GETDEL`; an OIDC `state` can only ever be
  redeemed once, closing the authorization-code replay hole.
- **`SaveJITPassword` / `GetJITPassword` / `BurnJITPassword`** and the generic
  `Save/Get/BurnEphemeralSecret` trio — deliberately tiny surfaces so the audit story is
  simple: a secret exists in exactly one place, for a bounded time, and its death has a
  named function.

## How it fits with other modules

```
hub (agent WS)        ──MarkOnline/Offline, SaveTelemetry, PublishJobChunk──▶ Valkey
api (SSE live output) ──GetBufferedChunks + SubscribeJob + PublishJobDone──  ▶ Valkey
api (fleet endpoints) ──OnlineSet + GetLatestTelemetryMap──────────────────  ▶ Valkey
api/auth + auth/oidc  ──SaveOIDCState/ConsumeOIDCState/Save/Get/DeleteSession──▶
api/jit_ad, api/local_users, hub/bitlocker ──Save/Get/BurnEphemeralSecret, JIT trio──▶
```

## Gotchas & notes

- Presence TTL means a network-partitioned agent shows offline after ~TTL even though
  its TCP may still exist; the hub reconnect flow re-establishes it.
- Job chunk lists expire after 1 h — output older than that must come from PostgreSQL's
  persisted final `stdout`/`stderr`.
- Valkey holds *only* things safe to lose: everything in it either expires or can be
  rebuilt from PostgreSQL. Except secrets — those losing is the point.
