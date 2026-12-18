# RMMRustDesk — Isolated Sidecar Fork Recipe (AGPL-3.0)

This directory contains a minimal, reproducible patcher and build recipe to compile an isolated **RMMRustDesk** Windows MSI sidecar from upstream [rustdesk/rustdesk](https://github.com/rustdesk/rustdesk).

## Why a Sidecar Fork?

Vanilla RustDesk installs into `C:\Program Files\RustDesk\rustdesk.exe`, registers the `RustDesk` Windows service, binds `\\.\pipe\RustDesk\*` named pipes, and reads `%AppData%\RustDesk\config\RustDesk2.toml`. If an endpoint already has a user-managed or third-party RustDesk installation, configuring a self-hosted relay or rotating a JIT password on vanilla RustDesk would interfere with that existing installation.

Changing upstream RustDesk's `APP_NAME` constant to `RMMRustDesk` and giving the WiX MSI a distinct `UpgradeCode` GUID isolates every runtime surface:

| Surface | Vanilla RustDesk | RMMRustDesk Sidecar |
|---|---|---|
| Install directory | `C:\Program Files\RustDesk\` | `C:\Program Files\RMMRustDesk\` |
| Binary | `rustdesk.exe` | `rmm-rustdesk.exe` |
| Windows service | `RustDesk` | `RMMRustDesk` |
| Named IPC pipe | `\\.\pipe\RustDesk\*` | `\\.\pipe\RMMRustDesk\*` |
| Config directory | `...\AppData\Roaming\RustDesk\config\` | `...\AppData\Roaming\RMMRustDesk\config\` |
| MSI `UpgradeCode` | Upstream RustDesk GUID | `9A6F3B12-7E4C-4B61-A53E-84D1F0C92E77` |

Both the RMM agent (`internal/agent/rustdesk`) and the server's JIT handler (`handleRustDeskJIT`) automatically prefer `RMMRustDesk` when present and fall back to vanilla `RustDesk` when using the standard upstream MSI. When `rmm-rustdesk-windows-amd64.msi` is staged in `internal/server/agentbin/assets/`, `rmm-agent.exe install` detects `X-RustDesk-Sidecar: true` and installs it side-by-side even if vanilla RustDesk is already installed on the machine.

## AGPL-3.0 License Compliance

- Upstream RustDesk is licensed under **AGPL-3.0**.
- RMM invokes RustDesk strictly as a **separate sidecar process** over CLI (`--config`, `--password`, `--get-id`) and never links RustDesk code into the Go RMM control plane or agent.
- Whenever you distribute a compiled `rmm-rustdesk-windows-amd64.msi` built with this recipe, you **must** make the exact corresponding patched RustDesk source code (upstream tag + this patch script) available to recipients under AGPL-3.0.

## Building & Staging the Sidecar MSI

Building RustDesk for Windows requires a Windows build host (or Windows VM) with:
- Rust + Cargo (`rustup`), MSVC Build Tools, LLVM/Clang
- `vcpkg` with RustDesk's native C/C++ dependencies (libvpx, libyuv, opus, aom, etc.)
- Flutter SDK (matching upstream `rustdesk` tag)
- WiX Toolset (`wix` / `candle` + `light`) for MSI packaging

```bash
# On a Windows MSYS2 / Git Bash build host (or cross-env):
RUSTDESK_TAG=1.5.3 ./third_party/rustdesk-fork/build-fork.sh
```

Or apply the patches to an existing checkout manually:

```bash
python3 third_party/rustdesk-fork/apply-rmm-sidecar.py --src /path/to/rustdesk
```

Once built, copy the resulting MSI to:

```text
internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi
```

Then run `./scripts/build-server.sh` (or `docker build`). Both automatically detect `rmm-rustdesk-windows-amd64.msi` and embed it in `rmm-server` in preference to the vanilla upstream MSI.
