# Design & Architecture Plan: IBM Carbon v11 Branding & Interface Framework

> **Status:** Branding specification accepted (**IBM Carbon Design System v11**).
> **Phase 1** (removing the 5 experimental themes and applying Carbon v11 tokens, UI Shell, geometry, and `g10`/`g100` color modes to `internal/server/api/ui.html`) is implemented alongside this document.
> **Phase 2** (migrating the console from single-file vanilla JS to **React + TypeScript + Vite + `@carbon/react`**, compiled and embedded into `rmm-server` via `//go:embed`) is the recommended architectural follow-up — see [§4 Interface Framework Evaluation](#4-interface-framework-evaluation).

---

## 1. Brand Direction

Previously, the technician console (`internal/server/api/ui.html`) shipped six experimental theme prototypes (`windows11`, `macos27`, `material`, `bootstrap`, `enterprise`, `swiss`) behind a runtime dropdown so visual directions could be compared side by side.

The platform now standardizes on a single, permanent product identity grounded in the **IBM Carbon Design System (v11)**:

- **High-density operational clarity:** An RMM console is used all day by technicians scanning fleets, patch compliance, alerts, registry trees, Active Directory objects, and live terminal output. Carbon's productive layout, hairline borders, flat layering, and tabular numerals maximize scan speed and minimize visual fatigue.
- **Zero visual gimmickry:** No glassmorphism, ambient gradients, pill-shaped chrome, or floating shadows. Sharp `0px` structural geometry signals precision infrastructure tooling.
- **Two first-class Carbon themes (Light & Dark):**
  - **Carbon Gray 10 (`g10`)** — Light workspace (`#f4f4f4` background, `#ffffff` Layer 01 tiles) paired with Carbon's signature persistent dark Global Header (`#161616`) and dark SideNav rail (`#161616`).
  - **Carbon Gray 100 (`g100`)** — Dark workspace (`#161616` background, `#262626` Layer 01 tiles, `#393939` Layer 02 surfaces) for NOC / low-light operations.
- **Zero-CDN / air-gapped operation:** All styling, icons, and future self-hosted `IBM Plex` font assets ship inside the `rmm-server` binary — zero external font/script CDN requests at runtime.

---

## 2. IBM Carbon v11 Design Tokens

All console colors derive strictly from the IBM Carbon v11 Gray, Blue, Red, Green, Yellow, and Purple scales.

### 2.1 Surface & Layering Model

Carbon replaces drop-shadows with a deterministic **Layering Model** where each nested container steps up one surface token:

| Semantic Role | Carbon Token | Light (`g10`) | Dark (`g100`) | Console Usage |
| :--- | :--- | :--- | :--- | :--- |
| Global Header & Left Rail | `$ui-shell` | `#161616` (Gray 100) | `#161616` (Gray 100) | 48px top header bar, 256px SideNav |
| Shell Border / Divider | `$border-subtle-00` (dark) | `#393939` (Gray 80) | `#393939` (Gray 80) | Header bottom rule, SideNav right rule |
| Workspace Canvas | `$background` | `#f4f4f4` (Gray 10) | `#161616` (Gray 100) | Page background behind tiles |
| Primary Container | `$layer-01` | `#ffffff` (White) | `#262626` (Gray 90) | Cards/Tiles, KPI tiles, Modals, Tables |
| Nested / Secondary Surface | `$layer-02` | `#f4f4f4` (Gray 10) | `#393939` (Gray 80) | Inset boxes, sub-panels, inputs on Layer 01 |
| Hover Surface | `$layer-hover-01` | `#e8e8e8` | `#333333` | Table row hover, clickable tile hover |
| Selected Surface | `$layer-selected-01` | `#e0e0e0` (Gray 20) | `#393939` (Gray 80) | Selected table rows, active list items |
| Subtle Border | `$border-subtle-01` | `#e0e0e0` (Gray 20) | `#393939` (Gray 80) | Row dividers, tile borders |
| Strong Border | `$border-strong-01` | `#8d8d8d` (Gray 50) | `#6f6f6f` (Gray 60) | Input bottom borders, structural dividers |

### 2.2 Typography & Text Hierarchy

| Role | Light (`g10`) | Dark (`g100`) |
| :--- | :--- | :--- |
| `$text-primary` | `#161616` (Gray 100) | `#f4f4f4` (Gray 10) |
| `$text-secondary` | `#525252` (Gray 70) | `#c6c6c6` (Gray 30) |
| `$text-helper` / `$text-placeholder` | `#6f6f6f` (Gray 60) | `#8d8d8d` (Gray 50) |
| `$link-primary` | `#0f62fe` (Blue 60) | `#78a9ff` (Blue 40) |

- **Font families:**
  - Sans: `"IBM Plex Sans", -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif`
  - Mono: `"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`
  - *(Phase 2 bundles `@ibm/plex` WOFF2 Latin subsets directly into the embedded static bundle so `IBM Plex Sans` and `IBM Plex Mono` render identically even on offline networks.)*
- **Productive type scale:**
  - Page title (`productive-heading-03`): `20px` / `400`–`500` weight, `1.4` line-height
  - Card/Tile heading (`productive-heading-02`): `16px` / `600` weight
  - Body (`body-compact-01`): `14px` / `400` weight, `1.43` line-height
  - Field labels & table headers (`label-01`): `12px` / `400`–`600` weight, `0.02em` tracking
  - Code, tokens, hashes, PIDs, exit codes (`code-01`): `12px` `IBM Plex Mono`
  - **Tabular numerals:** `font-variant-numeric: tabular-nums` enforced across KPI values, tables, memory/CPU readouts, and timestamps.

### 2.3 Interactive & Support Semantics

| Role | Carbon Palette | Light (`g10`) | Dark (`g100`) |
| :--- | :--- | :--- | :--- |
| Primary Interactive | Blue 60 / Blue 60 hover Blue 60h | `#0f62fe` → `#0353e9` | `#0f62fe` → `#0353e9` |
| Interactive Text / Focus | Blue 60 / Blue 40 | `#0f62fe` | `#78a9ff` (focus `#ffffff`) |
| Secondary Button | Gray 80 / Gray 70 | `#393939` → `#4c4c4c` (`#ffffff` text) | `#6f6f6f` → `#606060` (`#ffffff` text) |
| Success / Online / Compliant | Green 60 / Green 50 | `#198038` (tag bg `#defbe6`, text `#0e6027`) | `#42be65` (tag bg `#044317`, text `#a7f0ba`) |
| Error / Danger / Critical | Red 60 / Red 50 | `#da1e28` (tag bg `#ffd7d9`, text `#a2191f`) | `#fa4d56` (tag bg `#750e13`, text `#ffb3b8`) |
| Warning / Pending / Reboot | Yellow 30 / Orange 40 | `#f1c21b` (tag bg `#fcf4d6`, text `#684e00`) | `#f1c21b` (tag bg `#483700`, text `#fddc69`) |
| Accent / Purple / Custom | Purple 60 / Purple 40 | `#8a3ffc` (tag bg `#e8daff`, text `#491d8b`) | `#be95ff` (tag bg `#491d8b`, text `#e8daff`) |

### 2.4 Geometry, Focus & Motion

- **Zero corner radius (`0px`)** on all structural surfaces: cards/tiles, KPIs, buttons, text inputs, selects, textareas, tabs, tables, side nav items, modals, tooltips, and drawers.
- **Status Tags (`.badge`, `.pill-tag`)**: Carbon's signature high-contrast rounded tag (`border-radius: 9999px`, `12px`, no heavy drop-shadows, clear contrast ratio `>= 4.5:1`).
- **Focus rings:** High-visibility `2px solid var(--focus)` (`#0f62fe` in `g10`, `#ffffff` in `g100`) with `-2px` inset on buttons/tabs/nav items — matching Carbon keyboard accessibility guidelines.
- **Productive motion:** `cubic-bezier(0.2, 0, 0.38, 0.9)` at `70ms` (hover/active) and `110ms` (panel transitions).

---

## 3. UI Shell & Component Rules

1. **Carbon Global UI Shell Header (`48px` fixed top bar, `#161616`, `1px solid #393939` bottom border):**
   - Left: Product identity lockup (`RMM` light + **Console** bold in IBM Plex Sans) and active view breadcrumb/context.
   - Right: Carbon header utility actions — global selected-target pill, operator auth indicator, enrollment token pill, **Light (`g10`) / Dark (`g100`)** mode toggle button (replacing the 6-theme dropdown), Output Drawer button, and Refresh button.
2. **Carbon Left SideNav (`256px` fixed under the 48px Global Header, `#161616`):**
   - Full-bleed flat nav items (`border-radius: 0`, `32px`–`36px` height), `3px solid #0f62fe` left accent indicator on the active route, `#262626`/`#353535` active/hover fills, subtle `1px solid #393939` group separators, and compact high-contrast count tags.
3. **Carbon Inputs & Selects:**
   - Filled `$field-01` background (`#f4f4f4` on white tiles in `g10`; `#393939` on Gray 90 tiles in `g100`), borderless top/sides, `1px solid $border-strong` bottom border, switching to `2px solid $focus` full outline on `:focus`.
4. **Carbon Buttons:**
   - `0px` border-radius, crisp `400`–`500` weight, `min-height: 32px` (compact `sm` for dense toolbars) / `36px` (standard):
     - **Primary**: `#0f62fe` fill, `#ffffff` text, `#0353e9` hover.
     - **Secondary**: `#393939` (`g10`) / `#525252` (`g100`) fill, `#ffffff` text, or subtle ghost-bordered secondary for inline table actions.
     - **Danger**: `#da1e28` fill on hover / red-accented destructive action.
5. **Carbon Line Tabs (`.subtabs`):**
   - Horizontal strip with `1px solid $border-subtle` baseline; active tab has `2px solid #0f62fe` bottom indicator and primary text weight `600`, `0px` radius.
6. **Carbon Data Tables:**
   - `#e0e0e0` (`g10`) / `#393939` (`g100`) header bar with crisp `12px` `600` weight headers, `1px solid $border-subtle` horizontal rules, `tabular-nums`, hover highlight, and left-border `#0f62fe` accent on selected rows.
7. **Carbon Slide-Up Live Output Drawer & ConPTY Terminal:**
   - Always anchored to Carbon Gray 100 (`#161616`) / `#0f0f0f` console surface with `IBM Plex Mono`, crisp `#393939` top rule, and `#0f62fe` active stream indicator.

---

## 4. Interface Framework Evaluation

### 4.1 Current Architecture Snapshot

Today the entire technician console lives in a **single embedded HTML file** (`internal/server/api/ui.html`):

| Metric | Current Value |
| :--- | :--- |
| File size | **12,658 lines** (~550 KB) in one file |
| Top-level views | **16 full views** (Endpoints, Orgs & Groups, Remote Scripting, Software & Deployments, YAML Studio, ADMX Templates, Registry Editor, Security Baselines, Windows Updates, AD & JIT, Endpoint Security & AD Mgmt, Live Troubleshooting, Inventory & Monitoring, Jobs & Activity, OIDC & Auth, Settings) |
| Modals & global chrome | **5+ modals**, global target selector, auth modal, slide-up SSE Live Output Drawer |
| JavaScript surface | **~7,300 lines of global-scope vanilla JS** (`564+` functions/WebSocket/SSE/`innerHTML` blocks), zero type safety, zero automated UI tests |
| Interactive complex widgets | Hand-rolled `<pre>` ConPTY terminal (`#liveTermScreen`), plain `<textarea>` YAML/PowerShell editors, custom ADMX category/policy tree, custom live Registry tree browser, inline SVG telemetry sparklines |
| Planned cross-cutting epics | Full console i18n `en` + `es` ([translations.md](translations.md)), Carbon v11 standardization |

### 4.2 Framework Options Evaluated

| Criterion | A. Single-File Vanilla JS (`ui.html`) | B. **React + TypeScript + Vite + `@carbon/react`** *(Recommended)* | C. `@carbon/web-components` + Vite | D. HTMX + Go `html/template` |
| :--- | :--- | :--- | :--- | :--- |
| **IBM Carbon v11 Fidelity** | Manual CSS imitation only; no real Carbon component behaviors | **Official IBM first-class target** (`@carbon/react` + `@carbon/icons-react` + `@carbon/styles` + `@ibm/plex`) | Official IBM package, but smaller ecosystem and lags `@carbon/react` on complex `DataTable`/forms | Manual CSS only |
| **Maintainability across 16 views** | Past its maintainability cliff at 12.6k LOC in one global file; high regression & XSS risk from `innerHTML` string templates | Modular per-view TypeScript components, shared typed API client, strict compile-time checks, component reuse | Modular TS, good encapsulation, slightly more boilerplate for complex form/table state | Awkward for heavily stateful client workflows |
| **RMM-Critical Widgets (ConPTY, YAML/PS Editor, Trees)** | `<pre>` cannot render VT100/ANSI colors, cursor positioning, or PowerShell progress bars; `<textarea>` has no syntax/linting | Drop-in **`@xterm/xterm`** (+ `addon-fit`), **CodeMirror 6** (YAML/PowerShell), Carbon **`TreeView`** (ADMX, AD OUs, Registry, File Browser), Carbon **`DataTable`** batch-action toolbars | Works with `xterm.js`/CodeMirror, less ergonomic wrapper glue | Poor fit for persistent WS ConPTY, multi-stream SSE drawers, client-side ADMX compilation, and live global selection |
| **Deployment Model (Single Static Go Binary, Zero CDN)** | Native `//go:embed ui.html` | **Preserved 100%** via `//go:embed dist/*` built in a `node:22-alpine` stage of `Dockerfile` (zero Node at runtime!) | Preserved via `//go:embed dist/*` | Native Go binary |
| **Accessibility (WCAG AA, Keyboard, Focus Traps)** | Hand-rolled; modals, tooltips, and menus lack full ARIA/focus-trap guarantees | Built into `@carbon/react` components out of the box | Built into Carbon web components | Manual |
| **Synergy with i18n (`docs/design/translations.md`)** | Requires custom `t()`/`applyI18n` + Go string extractor over `innerHTML` | Standard typed `t()` hook + compile-time key checking; avoids migrating ~800 strings twice if sequenced together | Standard TS i18n | Server-side templates |
| **Delivery Cost** | Immediate (hours) | Multi-phase epic (1–2 weeks incremental migration) | Multi-phase epic | Full server-side rewrite |

### 4.3 Recommendation

**The current single-file vanilla JS approach is no longer the most appropriate framework for the console's actual scope and trajectory.** It was the right bootstrap choice for Phases 0–4, but at **12,658 lines across 16 enterprise views** — with real-time WebSockets (ConPTY), SSE streaming, complex policy/registry/AD trees, RBAC gating, and upcoming i18n — continuing to build on global-scope `innerHTML` templates creates compounding maintenance, accessibility, and UX debt.

**Recommended target architecture:** **React + TypeScript + Vite + official `@carbon/react` + `@carbon/icons-react` + self-hosted `@ibm/plex` + `@xterm/xterm`**, compiled to static assets and embedded directly inside `rmm-server` via `//go:embed` (`web/dist/`).

- Preserves the **single static Go binary** and **zero-CDN air-gapped** guarantees (`Dockerfile` adds a `node:22-alpine` builder stage before the Go builder stage; final Alpine image stays identical with only `/usr/local/bin/rmm-server`).
- Directly fulfills the architecture already anticipated in `README.md` §3 and `docs/server/api.md`.
- Gives authentic IBM Carbon v11 components (especially `UIShell`, `DataTable` with batch actions for selected endpoints, `TreeView` for ADMX/AD/Registry/Files, `ComposedModal`, and `InlineNotification`) and upgrades the Live Terminal from `<pre>` to a true VT100/ANSI emulator (`@xterm/xterm`).
- **Sequencing note with [translations.md](translations.md):** If Phase 2 (React + `@carbon/react`) is approved, implement i18n directly inside the new React views rather than migrating ~800 hardcoded strings inside `ui.html` first and then rewriting them again.

---

## 5. Phased Implementation Plan

### Phase 1 — Pure IBM Carbon v11 Branding in Current Console *(Implemented Now)*

Deliver the visual branding immediately with zero downtime or API breakage across all 16 existing views:

1. **Remove discarded theme prototypes:** Delete `windows11`, `macos27`, `material`, `bootstrap`, and `swiss` CSS palettes, structural overrides, theme dropdowns (`#themeSelect`, `#settingsThemeSelect`), and `rmm_ui_theme` persistence.
2. **Lock identity to IBM Carbon v11 (`g10` Light & `g100` Dark):**
   - Replace the token table with authentic Carbon v11 tokens (`g10` Light default + `g100` Dark, preserving `rmm_ui_mode` and `prefers-color-scheme` detection).
   - Apply Carbon `0px` sharp structural geometry, flat layering (`--shadow-card: none`), Carbon bottom-border inputs, Carbon line tabs, Carbon Primary/Secondary/Danger buttons, high-contrast Carbon Tags, Carbon 2px focus outlines, and `tabular-nums`.
   - Upgrade the layout chrome to the **Carbon UI Shell**: 48px persistent dark `#161616` Global Header bar + 256px `#161616` SideNav with 3px `#0f62fe` active left accent bar and crisp section dividers.
   - Update `viewSettings` Appearance card to show **IBM Carbon Design System (v11)** with `Gray 10 (Light)` / `Gray 100 (Dark)` theme switcher.

### Phase 2 — Framework Migration to `web/` (`React + TypeScript + Vite + @carbon/react`)

Incremental migration without breaking the running console during transition:

| Stage | Scope | Deliverable |
| :--- | :--- | :--- |
| **2.0 Scaffold & Embed** | `web/` (Vite + React + TS + `@carbon/react` + `@carbon/icons-react` + `@ibm/plex` + `@xterm/xterm`), Go `//go:embed` static SPA handler, `Dockerfile` multi-stage Node build + `Makefile` target | Authenticated Carbon `UIShell` + global target store + SSE Output Drawer + typed API client |
| **2.1 Core Operations** | Endpoints & Fleet (`DataTable` w/ batch actions), Organizations & Groups, Jobs & Activity, Settings | Replaces primary daily-driver views |
| **2.2 Live Support & Observability** | Live Troubleshooting (**real `@xterm/xterm` ConPTY**, Task Manager, Services, File Browser `TreeView`, RustDesk JIT) + Inventory & Monitoring | Biggest UX upgrade over vanilla `ui.html` |
| **2.3 Automation & Policy** | Remote Scripting (CodeMirror 6), Software & Deployments, YAML Template Studio (CodeMirror 6), ADMX Templates (`TreeView`), Registry Editor, Security Baselines | Modular policy & deployment workflows |
| **2.4 Security, AD & Governance** | Windows Updates, Active Directory & JIT, Endpoint Security & AD Mgmt (BitLocker + Local Users/LAPS), OIDC/Auth/4-Eyes/Audit Logs | Full feature parity |
| **2.5 Cutover & i18n** | Remove legacy `ui.html`, enable `en` + `es` catalogs (per [translations.md](translations.md)), update `.lab/run-lab.mjs` to recapture all Carbon console screenshots in `docs/images/` | Single modern Carbon v11 React SPA embedded in `rmm-server` |
