# RMM Agent — WiX Windows MSI Installer

Builds a native x64 Windows Installer (`.msi`) package (`rmm-agent-windows-amd64.msi`) from [rmm-agent.wxs](rmm-agent.wxs) that:

1. Installs `rmm-agent.exe` into `C:\Program Files\RMMAgent\`.
2. Embeds the bundled RustDesk MSI (`rmm-rustdesk-bundle.msi` if the isolated sidecar fork is staged, otherwise `rustdesk-bundle.msi`) alongside `rmm-agent.exe` for offline-capable setup.
3. Registers the `RMMAgent` Windows service natively via MSI `ServiceInstall` / `ServiceControl` (clean start, stop, upgrade, and uninstall).
4. Enrolls against the control plane during installation when `SERVER` and `TOKEN` MSI properties are provided, starts `RMMAgent`, and lets the service install/configure RustDesk asynchronously after Windows Installer releases its `_MSIExecute` mutex (avoiding MSI Error 1618).

## Building the MSI

From the repository root (works on Linux using `wixl` / Docker `alpine:3.21` + `msitools`, or on Windows using WiX Toolset `candle` + `light`):

```bash
./scripts/build-msi.sh
```

Output:
- `bin/rmm-agent-windows-amd64.msi`
- `internal/server/agentbin/assets/rmm-agent-windows-amd64.msi` (embedded in `rmm-server` and served at `GET /api/v1/agent-installer/windows/amd64`)

## Silent CLI / GPO / Intune Installation

### Full enroll + start + bundled RustDesk (default)

```powershell
msiexec /i rmm-agent-windows-amd64.msi /qn /norestart `
  SERVER="https://192.168.100.187:8443" `
  TOKEN="rmm_tok_..."
```

### Custom state directory or opt out of automatic RustDesk install

```powershell
msiexec /i rmm-agent-windows-amd64.msi /qn /norestart `
  SERVER="https://192.168.100.187:8443" `
  TOKEN="rmm_tok_..." `
  STATE_DIR="C:\ProgramData\RMMAgent" `
  WITH_RUSTDESK="0"
```

### Golden-image pre-staging (install binary & service without enrolling yet)

```powershell
msiexec /i rmm-agent-windows-amd64.msi /qn /norestart
```

### Clean silent uninstall

```powershell
msiexec /x rmm-agent-windows-amd64.msi /qn /norestart
```
