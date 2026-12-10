# Module: `internal/server/catalog` — YAML Deployment Templates & Upstream Discovery

**Location:** `internal/server/catalog/` — `templates.go` (template engine),
`upstream.go` (version discovery, 1170 lines), `builtin/` (5 installer + 22 package
YAML blueprints, `//go:embed`)

## Why this module exists

"Deploy 7-Zip to all workstations" must not require writing Go. This module turns
software deployment into *data*: a package is a small YAML document describing where the
installer comes from, how to run it silently, how to detect it, and how to find newer
versions from the vendor. Two engines live side by side:

1. **The template engine** (`templates.go`) — parses YAML docs, resolves `extends`
   inheritance chains, and produces fully-merged `Template` structs.
2. **The upstream resolver** (`upstream.go`) — asks the real world ("what is 7-Zip's
   latest version, and what URL is its installer today?") across five provider kinds,
   with automatic inference so even upstream-less templates participate.

## Built-ins & sources

- `builtin/installers/*.yaml` (`kind: installer`): `msi`, `innosetup`, `nsis`, `winget`,
  `zip` — pure behavioral profiles: installer type, canonical silent args, success exit
  codes, default timeout, shared parameters.
- `builtin/packages/*.yaml` (`kind: package`): 22 vendor blueprints (7-Zip, Firefox ESR,
  Chrome, VS Code, Git, RustDesk, WireGuard, Zabbix/Glpi/Wazuh agents, …) — each
  `extends` an installer profile and adds URLs, filename, detection rule, upstream block.
- Both trees are embedded read-only (`builtinFS`, `ensureBuiltins` parses once via
  `sync.Once`; `ReadOnly: true` propagates to API/UI enforcement — clone-to-edit only).
- **Custom templates**: raw YAML TEXT rows from `deployment_templates` (edited in the
  Template Studio), injected per-resolve via `CustomSource` — the engine never touches
  the DB itself; `api/upstream.go` supplies the pool.

## The inheritance engine (`resolveSlug`)

Resolution is recursive parent-first with a **cycle-detection stack** (a cycle errors
with the full `a -> b -> a` path). The merge rules encode careful judgment:

- Scalars (`installer_type`, `version`, `download_url`, `filename`, `winget_id`,
  `timeout_seconds`): child overrides parent when set; timeout defaults to 600 s.
- `category`/`description` are *not* inherited from installer profiles (so `msi`
  boilerplate never pollutes package metadata).
- **`silent_args` merge additively** — parent flags + child extras, de-duplicated;
  `replace_silent_args: true` flips to full replacement for genuinely alien installers.
- **Parameters merge by key** (`mergeParameters`): child overrides same-key parent
  definitions (recording `inherited_from` for UI display), child can `exclude_parameters`
  inherited noise; labels get normalized for display.
- **Upstream inheritance guard:** a child that points at a *different* `download_url` or
  `winget_id` than its parent deliberately does **not** inherit the parent's upstream
  block (7-Zip's updater logic must not leak into a clone pointed elsewhere) — but
  auto-*inference* still runs at the end for any package still lacking upstream.

`PreviewAndValidate` is the Template Studio's "validate" button: parse + resolve +
`validateResolvedTemplate` (needs download URL or winget ID, known installer type,
valid upstream config) without touching the DB.

## Upstream discovery (`upstream.go`)

**Five providers**, each resolving either *latest* or an exact *pinned* version into an
`UpstreamResolution{Version, DownloadURL, Filename, …}`:

| Provider | Mechanism |
| :--- | :--- |
| `github_release` | `/releases/latest` with fallback to `/releases?per_page=15` (handles binaries still uploading when a tag is created); asset matched by wildcard pattern; pinned mode queries `/releases/tags/<tag>` and can walk tag lists. |
| `web_regex` | Fetch a vendor page, scan all matches of `version_regex`, take the **semantic maximum** via `versionutil` (pre-releases skipped). |
| `json_api` | GET JSON, extract version (and optionally URL) by dot-path (`extractJSONPath`, e.g. `releases.0.version`). |
| `winget` | Query live `winget-pkgs` manifests for the newest manifest version of a `winget_id`; pinning passes `--version` through to the agent. |
| `auto_url` | Last-resort heuristics for arbitrary vendor URLs: follow redirects + `Content-Disposition` (`probeURLHeaders`) and scrape parent directory listings (`probeDirectoryListing`) for embedded versions, then synthesize a `{{version}}` URL template. |

Design details worth knowing:

- **Version macros** — `expandVersionMacros` renders `{{version}}`,
  `{{version_compact}}` (`1.2.3 → 123`), `{{version_major}}`, `{{version_major_minor}}`,
  `{{version_underscores}}` into download/filename templates, which is how vendors like
  7-Zip (`7z123-x64.msi`) or LibreOffice-style schemes are pinned declaratively.
- **`InferUpstream`** — for any package with no authored upstream: GitHub URLs →
  `github_release` (asset pattern derived from the current filename with wildcards);
  `winget_id` → `winget`; otherwise `auto_url`. Marked `AutoInferred` (and intentionally
  not inherited down `extends` chains, see above).
- **Caching + fallback** — the `Resolver` keeps a TTL cache per (slug, pinned) and on a
  live upstream failure can `buildStaticFallback` to the template's authored URL, so
  transient vendor-site outages never block a deployment that already knows a working
  artifact location. Timeouts are conservative; a shared `DefaultResolver` is reused.
- `versionutil` does all version ordering — the resolver never string-compares.

## From template to running installer (`api/upstream.go` orchestrates)

```
GET  /templates/{slug}/upstream          → Resolver.Resolve (latest or test-pin)
POST /templates/{slug}/instantiate       → stream resolved artifact → storage.UploadArtifact
                                            → packages row (version_mode latest|pinned, sha256, s3_key)
POST /packages/check-updates             → concurrent Resolve for all → update_available flags
POST /packages/{id}/upgrade              → fetch new version to S3 → flip package release →
                                            agent_deployments: installed→target, attempts=0 →
                                            hub reconciler rolls out (online now, offline on connect)
```

`ResolveArgs`/`interpolateMacros` close the loop at dispatch time (called by the hub):
silent args + per-endpoint parameter overrides are merged, endpoint macros
(`{{device.hostname}}`, `{{device.id}}`, `{{org.id}}`, `{{org.name}}`,
`{{device.groups}}`, `{{device.org_groups}}`) are interpolated, and `ArgFormat` templates
(e.g. `/S /D={{path}}`) render the final argv — values go through argv arrays, never
shell strings.

## Gotchas & notes

- Templates are *blueprints*; `packages` rows are *instantiations*. Editing a template
  never redeploys anything — only upgrades on the package row roll out.
- `slug` is regex-validated (`slugPattern`) and doubles as the `extends` foreign key —
  renaming a custom template breaks children, hence `PUT` validates the whole pool.
- Upstream probing needs egress from the *server*; air-gapped installs still work via
  custom uploads + `buildStaticFallback`, but `check-updates` will just fail politely.
