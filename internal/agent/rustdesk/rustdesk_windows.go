//go:build windows

package rustdesk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/config"
)

var windowsCandidates = []Installation{
	{ExePath: `C:\Program Files\RMMRustDesk\rmm-rustdesk.exe`, ServiceName: "RMMRustDesk", Sidecar: true},
	{ExePath: `C:\Program Files\RMMRustDesk\RMMRustDesk.exe`, ServiceName: "RMMRustDesk", Sidecar: true},
	{ExePath: `C:\Program Files\RustDesk\rustdesk.exe`, ServiceName: "RustDesk", Sidecar: false},
}

// FindInstallation locates the preferred RustDesk installation on Windows,
// favoring the isolated RMMRustDesk sidecar fork over a vanilla RustDesk installation.
func FindInstallation() (Installation, bool) {
	for _, c := range windowsCandidates {
		if info, err := os.Stat(c.ExePath); err == nil && !info.IsDir() {
			return c, true
		}
	}
	return Installation{}, false
}

// FindSidecar locates only the isolated RMMRustDesk sidecar installation.
func FindSidecar() (Installation, bool) {
	for _, c := range windowsCandidates {
		if !c.Sidecar {
			continue
		}
		if info, err := os.Stat(c.ExePath); err == nil && !info.IsDir() {
			return c, true
		}
	}
	return Installation{}, false
}

// findCoLocatedMSI checks whether a bundled RustDesk MSI was installed alongside rmm-agent.exe
// (e.g. by the WiX MSI installer), preferring the isolated sidecar fork if present.
func findCoLocatedMSI() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, name := range []string{
		"rmm-rustdesk-bundle.msi",
		"rmm-rustdesk-windows-amd64.msi",
		"rustdesk-bundle.msi",
		"rustdesk-windows-amd64.msi",
	} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			return p
		}
	}
	return ""
}

// ReadPeerID queries the detected RustDesk binary for its Peer ID.
func ReadPeerID() string {
	inst, ok := FindInstallation()
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, inst.ExePath, "--get-id")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}

// EnsureInstalledAndConfigured downloads and silently installs the bundled RustDesk MSI
// (when needed or when the server ships the isolated sidecar fork), applies the self-hosted
// relay --config string, and starts the Windows service.
func EnsureInstalledAndConfigured(
	ctx context.Context,
	st *config.State,
	paths config.Paths,
	logf func(format string, args ...any),
) (*InstallResult, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if st == nil {
		return nil, errors.New("agent state is required to install/configure RustDesk")
	}

	res := &InstallResult{}
	_, hasExisting := FindInstallation()
	installerURL := ResolveInstallerURL(st)
	localMSI := findCoLocatedMSI()

	needInstall := false
	if _, hasSidecar := FindSidecar(); hasSidecar {
		res.AlreadyPresent = true
	} else if localMSI != "" {
		if !hasExisting || strings.Contains(strings.ToLower(filepath.Base(localMSI)), "rmm-rustdesk") {
			needInstall = true
		} else {
			res.AlreadyPresent = true
		}
	} else if installerURL != "" {
		if !hasExisting {
			needInstall = true
		} else {
			// Vanilla RustDesk is already present; check whether the server ships the isolated sidecar fork.
			if meta, err := ProbeInstaller(ctx, installerURL, paths.CAFile); err == nil && meta.Sidecar {
				logf("vanilla RustDesk detected; server ships isolated RMMRustDesk sidecar MSI — installing side-by-side")
				needInstall = true
			} else {
				res.AlreadyPresent = true
			}
		}
	} else if hasExisting {
		res.AlreadyPresent = true
	}

	if needInstall {
		if err := os.MkdirAll(paths.Dir, 0o700); err != nil {
			return nil, fmt.Errorf("prepare agent state dir: %w", err)
		}
		msiPath := localMSI
		msiLog := filepath.Join(paths.Dir, "rustdesk-msi.log")
		if msiPath != "" {
			logf("using co-located bundled RustDesk MSI: %s", msiPath)
		} else {
			msiPath = filepath.Join(paths.Dir, "rustdesk-bundle.msi")
			defer func() { _ = os.Remove(msiPath) }()

			logf("downloading bundled RustDesk MSI from %s", installerURL)
			meta, err := DownloadInstaller(ctx, installerURL, paths.CAFile, msiPath)
			if err != nil {
				return nil, err
			}
			logf("verified RustDesk MSI (sha256=%s, sidecar=%v); running silent msiexec install", meta.SHA256[:12], meta.Sidecar)
		}

		// Retry up to 8 times if Windows Installer returns exit code 1618
		// ("Another installation is already in progress", e.g., right after rmm-agent.msi finishes).
		var lastErr error
		for attempt := 1; attempt <= 8; attempt++ {
			installCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
			cmd := exec.CommandContext(
				installCtx,
				"msiexec.exe",
				"/i", msiPath,
				"/qn",
				"/norestart",
				"CREATESTARTMENUSHORTCUTS=N",
				"CREATEDESKTOPSHORTCUTS=N",
				"/l*v", msiLog,
			)
			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out
			err := cmd.Run()
			cancel()
			if err == nil {
				lastErr = nil
				break
			}
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code := exitErr.ExitCode()
				if code == 3010 {
					logf("msiexec completed with exit code 3010 (reboot recommended)")
					lastErr = nil
					break
				}
				if code == 1618 && attempt < 8 {
					logf("msiexec busy (exit 1618, attempt %d/8); retrying in 5s...", attempt)
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(5 * time.Second):
					}
					continue
				}
			}
			lastErr = fmt.Errorf("msiexec failed: %w (see %s)", err, msiLog)
			break
		}
		if lastErr != nil {
			return nil, lastErr
		}
		res.Installed = true
	}

	inst, ok := FindInstallation()
	if !ok {
		return res, errors.New("RustDesk executable was not found after installation")
	}
	res.ExePath = inst.ExePath
	res.ServiceName = inst.ServiceName
	res.Sidecar = inst.Sidecar

	if cfg := strings.TrimSpace(st.RustDeskConfig); cfg != "" {
		logf("applying self-hosted relay configuration to %s", inst.ExePath)
		cfgCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		cmd := exec.CommandContext(cfgCtx, inst.ExePath, "--config", cfg)
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return res, fmt.Errorf("apply RustDesk --config failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		res.Configured = true
		// Restart the service so it immediately reloads the newly written relay configuration.
		restartWindowsService(ctx, inst.ServiceName)
	}

	if err := ensureWindowsServiceRunning(ctx, inst.ServiceName); err != nil {
		res.Warning = fmt.Sprintf("service %s could not be started (expected on headless Server Core): %v", inst.ServiceName, err)
		logf("warning: %s", res.Warning)
	} else {
		res.ServiceStarted = true
	}

	// Poll briefly for Peer ID generation once the service is up.
	if res.ServiceStarted {
		for i := 0; i < 6; i++ {
			if id := ReadPeerID(); id != "" {
				res.PeerID = id
				break
			}
			select {
			case <-ctx.Done():
				return res, nil
			case <-time.After(1 * time.Second):
			}
		}
	}

	return res, nil
}

func restartWindowsService(ctx context.Context, svcName string) {
	stopCtx, cancelStop := context.WithTimeout(ctx, 15*time.Second)
	_ = exec.CommandContext(stopCtx, "sc.exe", "stop", svcName).Run()
	cancelStop()
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Second):
	}
	startCtx, cancelStart := context.WithTimeout(ctx, 15*time.Second)
	_ = exec.CommandContext(startCtx, "sc.exe", "start", svcName).Run()
	cancelStart()
}

func ensureWindowsServiceRunning(ctx context.Context, svcName string) error {
	qCtx, cancelQ := context.WithTimeout(ctx, 10*time.Second)
	out, err := exec.CommandContext(qCtx, "sc.exe", "query", svcName).CombinedOutput()
	cancelQ()
	if err == nil && strings.Contains(strings.ToUpper(string(out)), "RUNNING") {
		return nil
	}

	sCtx, cancelS := context.WithTimeout(ctx, 15*time.Second)
	out, err = exec.CommandContext(sCtx, "sc.exe", "start", svcName).CombinedOutput()
	cancelS()
	if err != nil {
		// Error 1056: An instance of the service is already running.
		if strings.Contains(string(out), "1056") {
			return nil
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
