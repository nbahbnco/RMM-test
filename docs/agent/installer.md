# Module: `internal/agent/installer` — application deployment engine

## Why this module exists

"Install this app on 40 laptops" is the single most common RMM ask, and the
naive version (download → run silent installer) fails in the field in
predictable ways: flaky Wi-Fi mid-download, MSI database busy because
Windows Update is mid-install, installers that "succeed" but didn't, and no
way to tell "already installed" from "silently failed". This module encodes
all of that field knowledge into one idempotent pipeline.

## What it is

`Deploy()` (OS-neutral orchestration) + `runPlatformInstaller` per OS +
`downloader.go`. Dispatched by the client as an `app_deploy` job; reuses
`executor.RunIsolatedCommand` for every process it spawns (same job-object
kill-tree guarantees as scripts — see `docs/agent/executor`).

## The four-phase pipeline

```mermaid
flowchart TD
    A["1 pre-check<br/>DetectionRule + version eval"] -->|satisfied & !Force| B["already_installed ✔ (no download)"]
    A -->|missing or upgrade needed| C["2 download<br/>presigned S3 GET + Range resume + SHA-256"]
    C --> D["3 install<br/>msi | exe | zip | winget"]
    D --> E["4 post-check<br/>re-run DetectionRule"]
    E -->|rule fails| F["failed (exit reported)"]
    E -->|ok| G["succeeded (+reboot_required?)"]
```

**Phase 1 — idempotency & versioning.** `CheckInstalled` evaluates the
package's `DetectionRule` (Windows): scan both `Uninstall` registry trees
(incl. `WOW6432Node`) for `DisplayNameContains`, exact `msi_product_code`
key, or `file_exists` (with `%ENV%` expansion). When something *is* present,
`versionutil.SatisfiesTarget(detected, target, pinned)` decides:
target satisfied → skip entirely (`already_installed`, no bytes moved);
present-but-older → proceed as upgrade; pinned exact mismatch → still
install (downgrade/pin semantics live in `docs/shared/versionutil`).
`ForceInstall` bypasses the pre-check.

**Phase 2 — download (`DownloadWithResume`).** Presigned SeaweedFS S3 URL
(see `docs/server/storage`): up to 4 attempts; a partial file on disk is
resumed with `Range: bytes=N-` (206 → append, 200 → truncate & restart,
416 → already complete); final **SHA-256 must match the catalog digest**
before anything is executed. The agent trusts the *hash*, not the storage
server.

**Phase 3 — platform installers (Windows):**

| Type | Behavior |
|---|---|
| `msi` | `msiexec /i … /qn /norestart /l*v log` + `SilentArgs`; **exit 1618** (installer service busy) → up to 6 linear-backoff retries; **3010/1641** → success + `reboot_required`; custom `SuccessExitCodes` honored; on failure the **verbose MSI log is uploaded to S3** via the job's presigned PUT URL (`FailureLogStored`) |
| `exe` | `SilentArgs` or NSIS-default `/S`; 3010 also means reboot |
| `zip` | safe-extract (**zip-slip blocked**), entrypoint `install.ps1` (or `SilentArgs[0]`) run under SYSTEM PowerShell |
| `winget` | `install --id X --exact --silent --scope machine --accept-*…`, `--version` when pinned (≠ "latest"), `--force` when forced; winget's "no applicable upgrade" code `0x8A15002B` maps to success; `winget.exe` resolved from `WindowsApps\DesktopAppInstaller` because SYSTEM's PATH often lacks it |

**Phase 4 — post-verification.** The detection rule runs *again*: an
installer that exits 0 but doesn't satisfy its own rule is reported
**failed**. Success in this system means "provably installed", not
"process exited well".

## Outcome fields → server

`DeployOutcome{ExitCode, RebootRequired, AlreadyInstalled, TimedOut,
FailureLogStored}` rides the `job.result` envelope into `jobs`/
`app_install` state — the console's per-endpoint "installed / already
there / needs reboot / log available" badges come from exactly these bools.

## Gotchas & notes

- Default timeout is **15 min** (vs 5 for scripts) — MSI chains are slow.
- Everything installs as **SYSTEM**; per-user (user-context) installs are a
  known gap — `--scope machine` on winget reflects that stance.
- Staging dir is `%TEMP%\rmm-pkg-*`, removed on return — the MSI log
  uploaded on failure is the *only* forensic artifact kept (in S3).
- `emit()` lines (`[detect] …`, `[download] …`) stream as job stdout so an
  operator watching live output can see *why* something was skipped.
- Unix (`installer_unix.go`) supports `sh`-style packages with far simpler
  install handling; Windows is the product surface.

## See also

`docs/server/catalog` (where packages + detection rules + presigned URLs
originate), `docs/shared/versionutil` (version satisfaction rules),
`docs/agent/executor` (isolated spawning), `docs/server/storage` (S3 +
presign TTLs).
