# Design proposal: console translations (i18n/l10n)

> **Status: implemented for the IBM Carbon v11 React SPA (`web/src/i18n/`).**
> The legacy `ui.html` design below is kept for historical context; the live implementation uses:
> - Backend: `internal/server/db/schema.sql` (`users.locale`), `internal/server/api/i18n.go` (`GET`/`POST /api/v1/ui/prefs`, resolution chain `?locale=` → `users.locale` → `rmm_locale` cookie → `Accept-Language` → `RMM_DEFAULT_LOCALE`, `RMM_ENABLED_LOCALES`).
> - Frontend: strongly-typed `I18nProvider` + `useI18n()` in `web/src/i18n/{en,es,index}.tsx` with header `EN`/`ES` switcher, Settings language selector, shell/auth/drawer translations, and `useI18n()` wired across all 16/16 Carbon views.
> - Verification: `ci/smoke_ui_cdp.mjs` (`ui.interactive.locale_switch`).
> - First extraction slice done: 145 shared UI strings (table headers, button labels, `labelText` field labels) across 13 views wired through `t()`, backed by 25 new `common.*` keys (en+es key-synced; catalogs verified identical-key, zero English-looking `es` values).
> - Remaining incremental work: translating interior body copy/modals/toasts of views, server-side `error.*` codes on `writeErr`, and the `xx-pseudo` locale gate (§5.3).

## 1. Why this matters

The console (`ui.html`) is the product's primary human surface, and today
100 % of it is hardcoded English (`<html lang="en">`, ~474 static
buttons/cells, ~323 JS `innerHTML`/`textContent` writes, ~94 `alert()`
prompts). Meanwhile the codebase already thinks bilingually at the **data
boundary** — e.g. `winupdate_windows.go` maps Microsoft's category GUIDs to
canonical English names and *also* matches Spanish regexes
(`Seguridad`, `Cr.tic`, `inteligencia de seguridad`), and
`localusers/scripts.go` deliberately uses the `Administrators` SID because
group *names* are locale-dependent. That tells us the team's real deployment
reality: **Spanish-language Windows endpoints feeding an English-language
console for Spanish-speaking technicians.** Translations close exactly that
gap.

Goals:

- G1: Technician console fully localizable, starting **en + es**, without
  rewriting `ui.html`'s single-file architecture.
- G2: Locale resolves **before login** (the sign-in modal must already be
  translated) and **persists per user**.
- G3: Wire/data values stay stable English (`succeeded`, `Security Updates`,
  enum codes); *presentation* is translated — the existing GUID→canonical-
  name mapping shows this pattern is already how the system works.
- G4: Tooling makes missed strings *visible in CI*, not folklore.

Non-goals (deliberate, see §8): translating agent-side logs/markers,
script bodies, event-log message text (OS-controlled already), or this
`docs/` folder (separate proposal — §Open questions).

## 2. Constraints from today's code

| Fact | Consequence for i18n |
|---|---|
| `GET /{$}` handler writes the embedded `ui.html` verbatim (`handlers.go` ~L78) | No template engine — but we *can* inject a small bootstrap `<script>` and/or linked JSON at render time (one `bytes.Replace`/`html/template` wrapper) |
| Login modal + nav render before any authed API | Catalog must be available pre-auth → **inline in HTML** or a **public** static endpoint; never behind auth |
| Single inline `<script>`; huge JS-built UI (tables built via `innerHTML` template literals) | Static `data-i18n` attrs cover markup only; JS builders need a real `t()` runtime — migration is inherently per-view, incremental |
| Server errors are free-text English (`writeErr(..., err.Error())`, ~L1221) surfaced through `alert()` | Fully translated alerts need stable error **codes**; staged late (§6 P4), earlier: translate the console's *own* copy |
| `users` table has no locale field | One idempotent `ALTER TABLE users ADD COLUMN IF NOT EXISTS locale ...` at boot + cookie pre-login (users table can't help before auth) |
| Boot already uses `envOr("RMM_...")` everywhere | `RMM_DEFAULT_LOCALE` (and `RMM_ENABLED_LOCALES`) fit the established pattern exactly |
| `.lab/run-lab.mjs` drives the console via CDP | Reusable: `--locale es` tour regeneration + pseudo-locale smoke for free |

## 3. Core decisions

**D1 — Catalogs are JSON, per locale, in-repo, `go:embed`.**
`internal/server/api/i18n/en.json` (source of truth) + `es.json`, with
`//go:embed i18n/*.json` next to `uiHTML`. JSON because: matches the repo's
existing JSON-everywhere idiom, trivially diffable by non-programmers, no
build step. (`.po`/gettext rejected: toolchain weight for a two-locale
product; ICU MessageFormat rejected: we only need named placeholders + two
plural categories.)

**D2 — Flat namespaced keys, English sentence granularity.**
`<section>.<component>.<element>`: `nav.endpoints`,
`endpoints.table.last_seen`, `jobs.status.succeeded`, `common.save`,
`login.title`, `error.job_ttl_expired`. One key per user-visible sentence —
never word-level (Germanic/Spanish reordering will hurt). Dynamic builders
use the same keys.

**D3 — Locale resolution chain, fixed order:**
`?locale=` (dev/QA override) → user pref (`users.locale`, empty = follow)
→ `localStorage.rmm_locale` (pre-login hint) → `rmm_locale` cookie →
`Accept-Language` best-match vs enabled locales → `RMM_DEFAULT_LOCALE`
(`en`). Persisting on login: `POST /api/v1/ui/prefs` sets cookie +
`users.locale`; the Auth view gets a language `<select>`.

**D4 — Delivery: inline the active locale; lazy-load the rest.**
The `GET /` handler injects one bootstrap:
`<script id="rmm-bootstrap" type="application/json">{"locale":"es",
"enabled":["en","es"]}</script>` **plus** the chosen catalog inlined
(`<script id="rmm-catalog" type="application/json">…</script>`), so the
login screen translates with zero extra round-trips; switching languages
fetches `GET /api/v1/ui/catalog/{locale}` (public, embed-backed, immutable +
`Cache-Control`) — costs nothing until an admin enables many locales.

**D5 — Enum labels: translate at presentation, canonicalize at data.**
Wire values remain the English canonicals (status `succeeded`, winupdate
categories, `au_options` summaries, chassis labels like `Tower`, registry
`REG_SZ`…). The catalog owns display maps (`enum.job_status.*`,
`enum.wu_category.security_updates`). This preserves §G3 and keeps the
agent/PS layer untouched — Spanish Windows still reports
`Actualizaciones de seguridad`; the PS layer already normalizes it.

**D6 — Runtime `t()` + declarative pass, in `ui.html`.**

```js
// catalog merged at boot; t interpolates {name}, picks plural via Intl.PluralRules
function t(key, vars) {
  const c = catalog[key];
  const v = vars && vars.count != null
    ? (c["_" + new Intl.PluralRules(locale).select(Math.abs(vars.count))] ?? c._other ?? c)
    : c;
  return typeof v === "string"
    ? v.replace(/\{(\w+)\}/g, (_, k) => vars?.[k] ?? ("{" + k + "}")) : key;
}
function applyI18n(root = document) {          // static + re-run after DOM builds
  root.querySelectorAll("[data-i18n]").forEach(el => { el.textContent = t(el.dataset.i18n); });
  root.querySelectorAll("[data-i18n-attr]").forEach(el => { /* "title:common.close" pairs */ });
  document.documentElement.lang = locale;
}
```

JS builders migrate to `t(...)`: `textContent = t('endpoints.badge.online')`,
alerts become `alert(t('alert.agent_unreachable', {hostname}))`.
`innerHTML` templates interpolate `{placeholders}` filled *after* fetching
the translated skeleton: `t('endpoints.row.confirm').replace('{name}', esc(h))`
— the existing `esc()` XSS habit stays mandatory (see §8).

## 4. Architecture

```mermaid
flowchart TD
    subgraph Boot["GET / (server)"]
        C["resolve locale:<br/>query → user pref → cookie →<br/>Accept-Language → RMM_DEFAULT_LOCALE"]
        R["ui.html + bootstrap JSON<br/>+ inlined catalog (active locale)"]
        C --> R
    end
    B["Browser boot:<br/>merge catalog → t()/applyI18n → lang attr"]
    P["User picks language (Auth view)"]
    PREF["POST /api/v1/ui/prefs → cookie + users.locale"]
    LAZY["lazy fetch /api/v1/ui/catalog/{locale}<br/>(public, embed-backed)"]
    R --> B --> P --> PREF --> C
    P --> LAZY
```

Server-side pieces: a `locale` helper (chain above, ~40 lines), the two
public endpoints (`/ui/prefs`, `/ui/catalog/{locale}`), embed FS, one ALTER
in `schema.sql` migrations, one `<select>` in the Auth/Governance view.
Client pieces: `t()`, `applyI18n()` called once at boot **and at the end of
each `render*`/`switchView` body** (one-line hooks per view, not per
string), number/date/byte formatters via `Intl` bound to `locale`.

## 5. Migration mechanics (how strings actually get out)

The risky part of any i18n project is silent misses; we make them loud:

1. **Extractor/linter** `tools/i18nx` (Go, ~150 lines): parses `ui.html`;
   flags (a) visible text nodes inside tagged elements lacking
   `data-i18n`, (b) string literals matching a "looks user-facing English"
   heuristic (≥2 Latin words, sentence-ish) inside `innerHTML`/
   `textContent`/`alert(`/`confirm(` *on modified lines* (baseline-diff so
   day-zero debt doesn't block PRs, then baseline ratchets down per view);
   (c) catalog key drift (en↔es missing/extra, unused keys). `go test`/CI
   runs it.
2. **Per-view sweeps** (the P1–P3 slices below): tag markup → convert JS
   builders → run linter scoped-to-green → update baseline. Each view lands
   with both catalogs updated in the same PR (es authored with the team's
   native help — no MT-only PRs).
3. **Pseudo-locale `xx-pseudo`** (server-side transform, not a file):
   wraps every string (`⟦Save changes!⟧`-ish + length inflation ×1.3) —
   instantly exposes missed strings, truncation, and `lang`-dependent CSS
   breakage in the existing CDP tour (`node .lab/run-lab.mjs --locale
   xx-pseudo`).
4. **Smoke**: `ci/smoke_api.py --locale es` asserts the served bootstrap
   declares `es` and `es.json` is valid + key-synced (cheap server-side
   checks; visual parity stays in the tour).

## 6. Phased plan

| Phase | Deliverable | Est. touched |
|---|---|---|
| **P0 scaffold** | embed + bootstrap injection + locale chain + `t()`/`applyI18n` + `en.json` mirror of current strings + `es.json` stub + `<html lang>` dynamic + prefs endpoints + `users.locale` ALTER + `RMM_DEFAULT_LOCALE` | ~350 lines added, ui.html edits confined to boot |
| **P1 chrome** | nav sidebar, header chips, login modal, `common.*` buttons/tooltips — first fully-Spanish screen | ~80 keys |
| **P2 views A** | Endpoints & Fleet, Jobs & Activity (status enums via `enum.*`), live output panel | ~150 keys |
| **P3 views B–C** | Scripting+Studio, Software/Deployments, Inventory & Monitoring | ~250 keys |
| **P4 views D + server copy** | Security panels (ADMX/reg, Security&AD, JIT/AD, WU), Auth/Governance UI; **error codes**: add stable `code` to `writeErr` payloads for user-facing errors + `error.*` catalog keys (progressive, new/changed errors first) | ~250 keys + api touches |
| **P5 tooling gate** | `tools/i18nx` CI + pseudo-locale in tour + ratcheting baseline | tool only |

Total catalog estimate ~700–900 keys — consistent with 8k lines of UI.

## 7. Formatting & data boundaries (explicitly non-negotiable)

- **Storage/wire stay locale-free**: UTC timestamps, English enum values,
  dot-decimals in JSON; `Intl.DateTimeFormat/NumberFormat` render *at the
  edge* in the console only.
- Windows-specific human tokens (WU categories, chassis labels, AU-option
  summaries) are already canonicalized English in the agents → translate
  via `enum.*` maps; agents never learn about the technician's language.
- Event-log `message` text, script stdout, MSI logs: **not** translated —
  they're endpoint-OS artifacts; technicians read them in the machine's
  language (the winupdate PS layer already tolerates that).
- Dates in tooltips: absolute per user locale; relative ("2 min ago") uses
  `Intl.RelativeTimeFormat`.

## 8. Security & risk notes

- **XSS**: catalogs are trusted build artifacts (repo → `go:embed`), but
  the rule stands: `data-i18n` → `textContent` only; `data-i18n-html` (a
  *tiny* allowlist, e.g. strings embedding `<code>`) must keep interpolating
  through the page's existing `esc()` for dynamic parts.
- **Cache busting**: catalog JSONs are version-stamped (content hash in a
  query param emitted at boot) so a deploy can't strand a half-migrated UI.
- **Rollout safety**: with only `en` enabled, behavior is *bit-identical* to
  today (bootstrap adds nothing visible); `es` flips on per PR — instant
  revert = remove from `RMM_ENABLED_LOCALES`.
- **RTL readiness**: out of scope for en/es; keep a `dir` attribute driven
  off a small RTL-locale list so a future Arabic pass is a stylesheet
  problem, not an architecture one (current CSS uses physical props —
  flagged for that day, not now).

## 9. Open questions (need decisions before P0)

1. **Locale scope**: ship first with `en`+`es` only? (Recommendation: yes —
   the repo's bilingual evidence all points at ES.)
2. **Server error copy** in scope for P4 via `code`-keyed errors, or do
   Spanish-only technicians tolerate English error toasts initially?
3. **Whose Spanish**: peninsular (`vosotros`?) vs LatAm forms — one `es` or
   `es` + `es-419` from day one? (Affects only key sync cost.)
4. **Agent installer UX**: the Windows installer/enrollment CLI prints
   English to *technicians* too (e.g. `rmm-agent enroll` output) — include
   in a later phase or accept English?
5. **This docs folder**: translated (e.g. `docs/es/` mirror with a
   sync-check tool) is a *separate* small design — wanted as follow-up?

## See also

`docs/server/api.md` (route table incl. `GET /` embed serve, `writeErr`),
`docs/shared/entrypoints.md` (`envOr` boot pattern, new envs land there),
`docs/server/db.md` (`users`, inline migrations),
`docs/agent/winupdate.md` + `docs/agent/localusers.md`-adjacent locale-
tolerance precedent, `docs/shared/operations.md` (the `.lab` CDP harness
this design reuses for locale QA).
