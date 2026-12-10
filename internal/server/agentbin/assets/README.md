# Built-in Agent Binaries

Stage compiled `rmm-agent` binaries in this directory before building `cmd/rmm-server` so they are embedded directly into the server binary via `//go:embed assets`:

- `rmm-agent-windows-amd64.exe`
- `rmm-agent-linux-amd64` (optional)

Use `./scripts/build-server.sh` to cross-compile the agent and embed it automatically into `bin/rmm-server`.
Compiled binaries (`rmm-agent-*`) are git-ignored to avoid bloating repository history.
