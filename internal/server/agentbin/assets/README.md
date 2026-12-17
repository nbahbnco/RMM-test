# Built-in Agent & Bundled RustDesk Assets

Stage compiled `rmm-agent` binaries and the bundled Windows RustDesk MSI in this directory before building `cmd/rmm-server` so they are embedded directly into the server binary via `//go:embed assets`:

- `rmm-agent-windows-amd64.exe`
- `rmm-agent-linux-amd64` (optional)
- `rmm-rustdesk-windows-amd64.msi` (preferred: isolated `RMMRustDesk` sidecar fork built via `third_party/rustdesk-fork/build-fork.sh`)
- `rustdesk-windows-amd64.msi` (fallback: upstream RustDesk MSI staged automatically by `./scripts/build-server.sh`)

Use `./scripts/build-server.sh` to stage RustDesk, cross-compile the agent, and embed everything into `bin/rmm-server`.
Compiled binaries (`rmm-agent-*`) and installers (`*.msi`) are git-ignored to avoid bloating repository history.
