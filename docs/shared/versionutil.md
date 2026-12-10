# Module: `pkg/versionutil` — Version Comparison Made Forgiving

**Location:** `pkg/versionutil/version.go` · **Used by:** agent `installer` (did we already install this?), server `catalog` (upstream discovery)

## Why this module exists

Real-world Windows software versions are a mess, and the platform must make two
decisions that depend on comparing them:

1. **"Is the requested version already installed?"** — before running an installer
   (skip condition), by reading `DisplayVersion` from the registry Uninstall keys.
2. **"What is the latest upstream version?"** — when scanning vendor sites/GitHub/winget
   for updates, the platform must pick the maximum out of many candidate strings.

A naive string compare fails on nearly every real case (`1.10 < 1.9` lexically!). This
package provides small, dependency-free, *lenient* version semantics tuned to actual
vendor tag conventions rather than strict SemVer.

## The four primitives

### `Clean(raw)` — normalize a vendor label
Extracts a canonical dotted version out of whatever a vendor calls a release:
`"v2.56.1.windows.1" → "2.56.1"`, `"Audacity-4.0.2" → "4.0.2"`,
`"Greenshot-RELEASE-1.3.328" → "1.3.328"`, `"153.8.0esr" → "153.8.0"`.
It strips known noise: `.windows.N` packaging suffixes, `esr`/`-RELEASE` tails, and
letter prefixes like `v` or `Audacity-` (anything ending in `-`/`_`/`v` before the first
numeric run).

### `Segments(v)` — digit runs as integers
Pulls the integer components of the main version part (stopping at `-rc.1`-style
pre-release suffixes) into `[]int`, so comparisons are numeric, not lexical.

### `IsPreRelease(raw)` — marker sniffing
Flags `-alpha`, `-beta`, `-rc`, `-preview`, `-dev`, `-nightly` (dash *or* dot
separated). Used both to demote pre-releases in ordering and (in catalog) to avoid
auto-upgrading anyone onto a beta.

### `Compare(a, b)` — the total order
Numeric segment-wise comparison with zero-padding (`24.09.00.0 == 24.09`), the rule
**stable > pre-release** when numeric segments tie (`7.7.0 > 7.7.0-rc.1`), and a
lowercased-string fallback for strings with no numeric segments at all.

## The money function: `SatisfiesTarget(installed, target, pinned)`

This one function encodes the deployment skip logic shared by catalog and installer:

| Mode | Rule | Rationale |
| :--- | :--- | :--- |
| `target` empty or `"latest"` | any installed version satisfies | tracking-upgrade packages shouldn't reinstall on every check |
| `pinned == true` | every segment *specified by the target* must match exactly | a pin means "this exact version", so an upgrade must not silently satisfy it |
| `pinned == false` | `installed >= target` satisfies | after a fleet upgrade rolls out, hosts that already got it are skipped |

The pinned mode has a carefully tuned allowance for Windows MSI habits: installed
versions may carry **extra build segments** beyond the pin — `7.0.32.2400` satisfies
pinned `7.0.32` (vendor build suffix on a 3-part pin), and all-zero padding
(`24.09.00.0` for `24.09`) is always fine — but `1.2.1` does *not* satisfy a 2-part pin
of `1.2` (a real semantic difference). Legacy installers that register no
`DisplayVersion` at all are only rejected in pinned mode.

## How it fits with other modules

```
catalog/upstream.go ──Clean/Compare/IsPreRelease──▶ choose latest vendor version, build URL templates
installer (agent)   ──SatisfiesTarget──▶ skip or execute an app_deploy job
db/deployments      ──(metadata side)──▶ version_mode pinned/latest decides the `pinned` flag
```

## Gotchas & notes

- Intentionally *not* full SemVer: build metadata, `<`/`>=` ranges, etc. are out of scope
  — the platform always compares concrete versions.
- Pre-release demotion is coarse: it is substring-based, so a product literally named
  e.g. `arc-something` could in theory be misclassified; acceptable given the vendor set.
- Covered by `version_test.go`; worth extending before adding new vendor quirks.
