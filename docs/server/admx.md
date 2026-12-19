# Module: `internal/server/admx` — Group Policy (.admx/.adml) Parser & Registry Compiler

**Location:** `internal/server/admx/` — `admx.go` (XML parser), `compiler.go`
(policy selections → registry ops + `.reg` rendering), `presets.go` (baseline presets),
`builtin/` (embedded bundles: `windows-security-baseline`, `common-browser-baseline`,
`google-chrome`, `microsoft-edge`, `mozilla-firefox`, `brave-browser`)

## Why this module exists

Windows security configuration is expressed in Group Policy ADMX — Microsoft's own XML
schema for "this policy writes these registry values." Rather than inventing a bespoke
policy DSL, the platform parses **authentic Microsoft `.admx` + `.adml` files** and
compiles them into the same `protocol.RegistryOperation` stream that the arbitrary
registry engine uses. Consequences:

- Built-in baselines stay *auditable against Microsoft documentation* — the shipped
  `windows-security-baseline.admx` names the same LGP registry paths a GPO editor would.
- Any vendor's ADMX can be uploaded and instantly appears in the GUI with categories,
  explanations, and typed input widgets — zero code per vendor.
- Everything converges on one execution path (the agent's `winreg` engine), so ADMX and
  hand-written registry edits get identical delivery, verification, and rollout machinery.

Two-stage architecture: **parse** (XML → normalized model) and **compile** (user
selections + free-form registry ops → deterministic ordered registry operations).

## Stage 1 — parsing (`admx.go`)

`ParseBundle(slug, name, vendor, admxXML, admlXML, readOnly, updatedAt)` walks standard
Group Policy XML:

- **`policyDefinitions`**: supported-on / explainText strings, `<category>` hierarchies
  (flattened to breadcrumb paths for the GUI's left sidebar), `<policy>` definitions
  with class (Machine/User), scope, and `<elements>` (the actual registry bindings:
  `text`, `multiText`, `decimal`, `longDecimal`, `boolean`, `enum`, `list` — including
  numbered (`ExtensionInstallForcelist.1…`) and explicit-key list subtypes).
- **`enabledValue`/`disabledValue`** and **`enabledList`/`disabledList`** action lists
  (policies that must write *multiple* values to "turn on") are captured as
  `ValueSpec`/`ValueActionItem` structures — the compiler later replays them literally.
- **`.adml` resource bundles** resolve `$(string.*)` localization for names/explanations
  and `$(presentation.*)` widgets (`parsePresentationWidgets` maps dropdowns/textboxes
  onto their underlying elements), so the console renders Microsoft's own wording.
- **Template grouping** (`resolveTemplateGroup`): built-ins are tagged `windows` /
  `browser` for the GUI switcher; uploads land in `custom`. The console's ADMX
  Templates list renders a tag chip per template (`Global` for the common browser
  baseline, `Browser`, `Windows`, `Custom`) plus an All/Browser/Windows/Custom filter.
- **`recommended_state`** per policy: explicit attribute when authored, else
  `inferRecommendedState` heuristics off the explain text — this powers the console's
  "Recommended Baseline" badges and "Apply Recommended in View".

**Hidden built-in:** `windows-security-baseline` remains embedded and compilable
(`ResolveOne`/`CompileBundle`/`CompileBaseline` all resolve it) but is *not listed*
in the console's ADMX template browser — Windows hardening is configured through the
dedicated Security Baselines section, whose engine compiles its pillars against this
bundle. Teams that prefer Microsoft's official ADMX can upload it as a custom
template. The console filters the slug out client-side (`HIDDEN_TEMPLATE_SLUGS`).

**Built-ins vs custom:** the six embedded bundles (`builtinFS`, `builtinVendors/Groups/
Order` maps for display ordering) are always parsed via `LoadAll` alongside custom rows
fetched from `admx_templates`; custom sources are pure pass-through — the module stays
DB-free (the API supplies sources, exactly like catalog/`CustomSource`).

## Stage 2 — compiling (`compiler.go`)

`CompileBundle(selections, rawRegistryOps, defaultScope)` produces the final ordered
`[]protocol.RegistryOperation` sent in `registry_apply` jobs:

- **`compileSinglePolicy`** — for `enabled`/`disabled` choices: emit the policy's
  `enabledValue`/`disabledValue` (or full `enabledList`/`disabledList`) ops, plus
  **universal fan-out**: `enabledList`/`disabledList` items carry their own
  `key`/`valueName`, so one policy can write the same setting to several registry
  roots (the `common-browser-baseline` template uses this to apply one homepage /
  password-manager / DoH setting to Chrome, Edge, Brave and Firefox). List-item
  string values support `{element:<id>}` interpolation from the technician's input;
  items that interpolate to empty are skipped (e.g. an optional DoH provider URL).
  `list` elements additionally accept a `fanout="key1;key2;…"` attribute that
  duplicates their numbered values into extra registry subkeys — the universal
  URL block/allow policies use it to write the same pattern list into the
  Chrome/Edge/Brave `URLBlocklist`/`URLAllowlist` subkeys and Firefox's
  `WebsiteFilter\Block` at once (cleanup deletes every fan-out subkey).
  **`cleanupElementsOps`** — delete leftover values for elements *not* configured, so
  switching a policy can't leave stale half-state behind (the classic GPO headache).
  `enforced`/element-driven policies compile each configured element through
  `compileElement`, which type-checks against the element schema (enum membership,
  decimal ranges, list item shapes like `HardenedPaths` key=value pairs).
- **`resolveScopeHive`** — policy class (User vs Machine) + requested scope
  (`user`/`machine`) map to `HKCU`/`HKLM` (with the agent translating HKCU to the active
  user's `HKU\<SID>`).
- **`NormalizeAndValidateOperation`** — every raw operation (hive allowlist HKLM/HKCU/
  HKCR/HKU, path normalization, value-type coercion, `WOW6432` flag) is validated here,
  so malformed intent is rejected at the API edge, not on the endpoint.
- **Precedence** — `orderedSelections` stably sorts `common-browser-baseline`
  selections to the front of the compile, so vendor-specific browser templates
  (compiled later) override the same registry targets: the global template is the
  fallback, vendor templates win.
- **Determinism** — same selections ⇒ byte-identical op list (sorted, de-duplicated,
  last-write-wins): what the preview shows is exactly what deploys.
- **`RenderRegFile`** — the same op stream rendered as authentic
  `Windows Registry Editor Version 5.00` text (hex encodings for `REG_MULTI_SZ`/
  `REG_BINARY`/UTF-16 strings): the "preview/export `.reg`" feature, useful for
  comparing against GPO-edited machines with `reg compare` workflows.

## Presets (`presets.go`)

`BuiltinPresets()` returns three hard-coded `PolicySelection` lists against
`windows-security-baseline` — **win11-workstation-baseline** (55 policies→87 ops),
**windows-server-member-baseline** (56→88), **strict-ransomware-asr-baseline** (66→112)
— encoding Microsoft SCT recommendations as *selections*, not as a separate policy
source. The GUI loads one, technician tweaks from there; everything downstream is
identical to hand-built selections.

## End-to-end flow

```
GET /api/v1/admx/templates            ← LoadAll(builtins + custom rows)
GUI picks policies (+custom reg ops) →POST /api/v1/registry/preview → CompileBundle → ops + .reg text
POST /registry/policies               ← save selection/op bundle as reusable profile
POST /registry/deploy                 ← rows in registry_deployments (per agent)
hub reconciler                        ← RegistryJobPayload{Operations} → agent winreg engine
```

## Gotchas & notes

- Parsing is intentionally *lenient on unknown elements* (ignored) but *strict on policy
  value bindings* — an ADMX we can't faithfully compile must not silently half-apply.
- `admx.ParseBundle` (this module) and `pki.ParseBundle` share a name by coincidence —
  unrelated functions.
- ADMX *enforcement* semantics (GPO refresh cycles, loopback, security filtering) are
  deliberately out of scope: this is "registry state compiler", not a DC GPO engine —
  the agent applies the compiled state directly, which is actually more deterministic.
- `windows-security-baseline` covers 61 policies across 10 SCT domains; it's curated,
  not the full ~1500-policy Microsoft baseline — extend the .admx and presets file
  together.
