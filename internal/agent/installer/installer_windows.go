//go:build windows

package installer

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/ivan/rmm/pkg/versionutil"
	"golang.org/x/sys/windows/registry"
)

const (
	msiExitSuccess       = 0
	msiExitRebootNeeded  = 3010
	msiExitRebootInit    = 1641
	msiExitAlreadyActive = 1618
)

var uninstallRegPaths = []string{
	`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
	`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
}

// CheckInstalled evaluates Windows Registry Uninstall keys, MSI ProductCode, MSIX/AppX provisioned packages,
// or file existence rules, returning (present, detectedVersion, detail).
func CheckInstalled(rule *protocol.DetectionRule) (bool, string, string) {
	if rule == nil {
		return false, "", ""
	}
	switch strings.ToLower(strings.TrimSpace(rule.Type)) {
	case "registry_uninstall":
		needle := strings.ToLower(strings.TrimSpace(rule.DisplayNameContains))
		if needle == "" {
			return false, "", ""
		}
		found := false
		bestVer := ""
		bestDetail := ""
		for _, rootPath := range uninstallRegPaths {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, rootPath, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			subkeys, _ := k.ReadSubKeyNames(-1)
			_ = k.Close()
			for _, sub := range subkeys {
				sk, err := registry.OpenKey(registry.LOCAL_MACHINE, rootPath+`\`+sub, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				dispName, _, _ := sk.GetStringValue("DisplayName")
				dispVer, _, _ := sk.GetStringValue("DisplayVersion")
				_ = sk.Close()
				if dispName != "" && strings.Contains(strings.ToLower(dispName), needle) {
					if rule.ExactVersion != "" && !versionutil.SatisfiesTarget(dispVer, rule.ExactVersion, true) {
						continue
					}
					if !found || versionutil.Compare(dispVer, bestVer) > 0 {
						found = true
						bestVer = strings.TrimSpace(dispVer)
						bestDetail = fmt.Sprintf("%s (%s)", dispName, bestVer)
					}
				}
			}
		}
		return found, bestVer, bestDetail

	case "msi_product_code":
		code := strings.TrimSpace(rule.ProductCode)
		if code == "" {
			return false, "", ""
		}
		for _, rootPath := range uninstallRegPaths {
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, rootPath+`\`+code, registry.QUERY_VALUE)
			if err == nil {
				dispName, _, _ := sk.GetStringValue("DisplayName")
				dispVer, _, _ := sk.GetStringValue("DisplayVersion")
				_ = sk.Close()
				return true, strings.TrimSpace(dispVer), fmt.Sprintf("ProductCode %s (%s %s)", code, dispName, dispVer)
			}
		}
		return false, "", ""

	case "appx_package":
		needle := strings.TrimSpace(rule.DisplayNameContains)
		if needle == "" {
			return false, "", ""
		}
		ps := windowsPowerShellPath()
		script := fmt.Sprintf(
			`$p = Get-AppxProvisionedPackage -Online -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -like '*%s*' } | Select-Object -First 1; if (-not $p) { $p = Get-AppxPackage -AllUsers -ErrorAction SilentlyContinue | Where-Object { $_.Name -like '*%s*' } | Select-Object -First 1 }; if ($p) { Write-Output ($p.DisplayName + '|' + $p.Version) }`,
			psSingleQuote(needle), psSingleQuote(needle),
		)
		out, err := exec.Command(ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script).Output()
		if err != nil {
			return false, "", ""
		}
		line := strings.TrimSpace(string(out))
		if line == "" {
			return false, "", ""
		}
		parts := strings.SplitN(line, "|", 2)
		ver := ""
		if len(parts) == 2 {
			ver = strings.TrimSpace(parts[1])
		}
		return true, ver, fmt.Sprintf("MSIX %s (%s)", strings.TrimSpace(parts[0]), ver)

	case "file_exists":
		p := os.ExpandEnv(strings.TrimSpace(rule.FilePath))
		if p == "" {
			return false, "", ""
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true, "", p
		}
		return false, "", ""
	}
	return false, "", ""
}

func runPlatformInstaller(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	installerType string,
	stagedFile string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	switch installerType {
	case "msi":
		return runMSI(ctx, job, stagedFile, workDir, onChunk)
	case "exe":
		return runEXE(ctx, job, stagedFile, workDir, onChunk)
	case "zip":
		return runZIP(ctx, job, stagedFile, workDir, onChunk)
	case "winget":
		return runWinget(ctx, job, workDir, onChunk)
	case "msix":
		return runMSIX(ctx, job, stagedFile, workDir, onChunk)
	case "jar":
		return runJAR(ctx, job, stagedFile, workDir, onChunk)
	case "clickonce":
		return runClickOnce(ctx, job, stagedFile, workDir, onChunk)
	default:
		return &DeployOutcome{ExitCode: -1}, fmt.Errorf("unsupported Windows installer_type %q", installerType)
	}
}

func windowsPowerShellPath() string {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	return filepath.Join(sysRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`)
}

func psSingleQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func runMSI(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	msiPath string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	msiexec := filepath.Join(sysRoot, `System32\msiexec.exe`)
	logPath := filepath.Join(workDir, "msi_install.log")

	args := []string{"/i", msiPath, "/qn", "/norestart", "/l*v", logPath}
	args = append(args, job.SilentArgs...)

	const max1618Attempts = 6
	for attempt := 1; attempt <= max1618Attempts; attempt++ {
		emit(onChunk, "stdout", fmt.Sprintf("[msi] executing msiexec.exe /i %s /qn /norestart (attempt %d)...\n", filepath.Base(msiPath), attempt))
		code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
			ExePath: msiexec,
			Args:    args,
			WorkDir: workDir,
			RunAs:   "system",
		}, onChunk)
		if err != nil {
			uploaded := UploadFailureLog(context.Background(), job.FailureLogPutURL, logPath)
			return &DeployOutcome{ExitCode: code, FailureLogStored: uploaded}, err
		}

		if code == msiExitAlreadyActive && attempt < max1618Attempts {
			backoff := time.Duration(attempt*5) * time.Second
			emit(onChunk, "stdout", fmt.Sprintf("[msi] exit 1618 (another Windows Installer is busy); backing off %s before retry...\n", backoff))
			select {
			case <-ctx.Done():
				return &DeployOutcome{ExitCode: code}, ctx.Err()
			case <-time.After(backoff):
				continue
			}
		}

		if code == msiExitSuccess || slices.Contains(job.SuccessExitCodes, code) {
			emit(onChunk, "stdout", fmt.Sprintf("[msi] installation succeeded (exit code %d)\n", code))
			return &DeployOutcome{ExitCode: code}, nil
		}
		if code == msiExitRebootNeeded || code == msiExitRebootInit {
			emit(onChunk, "stdout", fmt.Sprintf("[msi] installation succeeded (exit code %d — reboot required)\n", code))
			return &DeployOutcome{ExitCode: code, RebootRequired: true}, nil
		}

		uploaded := UploadFailureLog(context.Background(), job.FailureLogPutURL, logPath)
		return &DeployOutcome{ExitCode: code, FailureLogStored: uploaded}, fmt.Errorf("msiexec failed with exit code %d", code)
	}
	return &DeployOutcome{ExitCode: msiExitAlreadyActive}, fmt.Errorf("msiexec remained busy (1618) after %d retries", max1618Attempts)
}

func runEXE(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	exePath string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	args := job.SilentArgs
	if len(args) == 0 {
		args = []string{"/S"}
	}
	emit(onChunk, "stdout", fmt.Sprintf("[exe] running %s %s...\n", filepath.Base(exePath), strings.Join(args, " ")))
	code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: exePath,
		Args:    args,
		WorkDir: workDir,
		RunAs:   "system",
	}, onChunk)
	if err != nil {
		return &DeployOutcome{ExitCode: code}, err
	}
	if code == 0 || slices.Contains(job.SuccessExitCodes, code) {
		return &DeployOutcome{ExitCode: code}, nil
	}
	if code == msiExitRebootNeeded || code == msiExitRebootInit {
		return &DeployOutcome{ExitCode: code, RebootRequired: true}, nil
	}
	return &DeployOutcome{ExitCode: code}, fmt.Errorf("installer exited with non-zero code %d", code)
}

func runZIP(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	zipPath string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	extractDir := filepath.Join(workDir, "extracted")
	if err := extractZipSafe(zipPath, extractDir); err != nil {
		return &DeployOutcome{ExitCode: -1}, fmt.Errorf("extract zip: %w", err)
	}
	entryScript := filepath.Join(extractDir, "install.ps1")
	if len(job.SilentArgs) > 0 {
		entryScript = filepath.Join(extractDir, job.SilentArgs[0])
	}
	if _, err := os.Stat(entryScript); err != nil {
		return &DeployOutcome{ExitCode: -1}, fmt.Errorf("zip bundle missing entrypoint %s", filepath.Base(entryScript))
	}

	psExe := windowsPowerShellPath()
	code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: psExe,
		Args:    []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", entryScript},
		WorkDir: extractDir,
		RunAs:   "system",
	}, onChunk)
	if err != nil {
		return &DeployOutcome{ExitCode: code}, err
	}
	if code != 0 && !slices.Contains(job.SuccessExitCodes, code) {
		return &DeployOutcome{ExitCode: code}, fmt.Errorf("zip install script exited with code %d", code)
	}
	return &DeployOutcome{ExitCode: code}, nil
}

func runMSIX(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	msixPath string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	provisionAllUsers := true
	var licensePath string
	var depPaths []string

	for _, a := range job.SilentArgs {
		trimmed := strings.TrimSpace(a)
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, "PROVISION="):
			val := strings.ToLower(strings.TrimSpace(trimmed[len("PROVISION="):]))
			provisionAllUsers = val != "false" && val != "0" && val != "no"
		case strings.HasPrefix(upper, "LICENSE_PATH="):
			licensePath = strings.TrimSpace(trimmed[len("LICENSE_PATH="):])
		case strings.HasPrefix(upper, "DEPENDENCY_PATHS="):
			raw := strings.TrimSpace(trimmed[len("DEPENDENCY_PATHS="):])
			for _, p := range strings.Split(raw, ",") {
				if p = strings.TrimSpace(p); p != "" {
					depPaths = append(depPaths, p)
				}
			}
		}
	}

	var script strings.Builder
	script.WriteString("$ErrorActionPreference = 'Stop'; ")
	if provisionAllUsers {
		fmt.Fprintf(&script, "$params = @{ Online = $true; PackagePath = '%s' }; ", psSingleQuote(msixPath))
		if licensePath != "" {
			fmt.Fprintf(&script, "$params.LicensePath = '%s'; ", psSingleQuote(licensePath))
		} else {
			script.WriteString("$params.SkipLicense = $true; ")
		}
		if len(depPaths) > 0 {
			quoted := make([]string, len(depPaths))
			for i, d := range depPaths {
				quoted[i] = "'" + psSingleQuote(d) + "'"
			}
			fmt.Fprintf(&script, "$params.DependencyPackagePath = @(%s); ", strings.Join(quoted, ","))
		}
		script.WriteString("Add-AppxProvisionedPackage @params | Out-Null")
		emit(onChunk, "stdout", fmt.Sprintf("[msix] provisioning %s machine-wide via Add-AppxProvisionedPackage...\n", filepath.Base(msixPath)))
	} else {
		fmt.Fprintf(&script, "$params = @{ Path = '%s' }; ", psSingleQuote(msixPath))
		if len(depPaths) > 0 {
			quoted := make([]string, len(depPaths))
			for i, d := range depPaths {
				quoted[i] = "'" + psSingleQuote(d) + "'"
			}
			fmt.Fprintf(&script, "$params.DependencyPath = @(%s); ", strings.Join(quoted, ","))
		}
		script.WriteString("Add-AppxPackage @params")
		emit(onChunk, "stdout", fmt.Sprintf("[msix] installing %s via Add-AppxPackage...\n", filepath.Base(msixPath)))
	}

	code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: windowsPowerShellPath(),
		Args:    []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script.String()},
		WorkDir: workDir,
		RunAs:   "system",
	}, onChunk)
	if err != nil {
		return &DeployOutcome{ExitCode: code}, err
	}
	if code == 0 || slices.Contains(job.SuccessExitCodes, code) {
		return &DeployOutcome{ExitCode: code}, nil
	}
	if code == msiExitRebootNeeded {
		return &DeployOutcome{ExitCode: code, RebootRequired: true}, nil
	}
	return &DeployOutcome{ExitCode: code}, fmt.Errorf("msix deployment failed with exit code %d", code)
}

func runJAR(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	jarPath string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	var javaPath string
	var forwardArgs []string
	hasAutoOrOptions := false

	for _, a := range job.SilentArgs {
		trimmed := strings.TrimSpace(a)
		if strings.HasPrefix(strings.ToUpper(trimmed), "JAVA_PATH=") {
			javaPath = strings.TrimSpace(trimmed[len("JAVA_PATH="):])
			continue
		}
		if trimmed == "-auto" || trimmed == "-options" {
			hasAutoOrOptions = true
		}
		forwardArgs = append(forwardArgs, a)
	}
	if hasAutoOrOptions {
		filtered := make([]string, 0, len(forwardArgs))
		for _, a := range forwardArgs {
			if strings.TrimSpace(a) == "-options-system" {
				continue
			}
			filtered = append(filtered, a)
		}
		forwardArgs = filtered
	}

	javaExe, err := resolveJavaWindows(javaPath)
	if err != nil {
		return &DeployOutcome{ExitCode: -1}, err
	}
	args := append([]string{"-jar", jarPath}, forwardArgs...)
	emit(onChunk, "stdout", fmt.Sprintf("[jar] running %s %s...\n", filepath.Base(javaExe), strings.Join(args, " ")))
	code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: javaExe,
		Args:    args,
		WorkDir: workDir,
		RunAs:   "system",
	}, onChunk)
	if err != nil {
		return &DeployOutcome{ExitCode: code}, err
	}
	if code == 0 || slices.Contains(job.SuccessExitCodes, code) {
		return &DeployOutcome{ExitCode: code}, nil
	}
	return &DeployOutcome{ExitCode: code}, fmt.Errorf("jar installer exited with code %d", code)
}

func resolveJavaWindows(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		}
		return "", fmt.Errorf("configured JAVA_PATH %q not found", explicit)
	}
	if home := strings.TrimSpace(os.Getenv("JAVA_HOME")); home != "" {
		cand := filepath.Join(home, "bin", "java.exe")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	if p, err := exec.LookPath("java.exe"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("java.exe not found on endpoint PATH or JAVA_HOME")
}

func runClickOnce(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	stagedFile string,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	var manifestURL string
	runAs := "active_user"
	var extraArgs []string

	for _, a := range job.SilentArgs {
		trimmed := strings.TrimSpace(a)
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, "MANIFEST_URL="):
			manifestURL = strings.TrimSpace(trimmed[len("MANIFEST_URL="):])
		case strings.HasPrefix(upper, "RUN_AS="):
			val := strings.ToLower(strings.TrimSpace(trimmed[len("RUN_AS="):]))
			if val == "system" || val == "active_user" {
				runAs = val
			}
		default:
			if trimmed != "" {
				extraArgs = append(extraArgs, a)
			}
		}
	}

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}

	target := manifestURL
	if target == "" {
		target = stagedFile
	}
	if target == "" {
		return &DeployOutcome{ExitCode: -1}, fmt.Errorf("clickonce deployment requires a staged setup.exe/.application file or MANIFEST_URL")
	}

	var exePath string
	var args []string
	if manifestURL != "" || strings.HasSuffix(strings.ToLower(target), ".application") {
		exePath = filepath.Join(sysRoot, `System32\rundll32.exe`)
		args = []string{"dfshim.dll,ShOpenVerbApplication", target}
		emit(onChunk, "stdout", fmt.Sprintf("[clickonce] invoking dfshim.dll for %s (run_as=%s)...\n", target, runAs))
	} else {
		exePath = target
		args = extraArgs
		emit(onChunk, "stdout", fmt.Sprintf("[clickonce] executing bootstrapper %s (run_as=%s)...\n", filepath.Base(target), runAs))
	}

	code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: exePath,
		Args:    args,
		WorkDir: workDir,
		RunAs:   runAs,
	}, onChunk)
	if err != nil {
		return &DeployOutcome{ExitCode: code}, err
	}
	if code == 0 || slices.Contains(job.SuccessExitCodes, code) {
		return &DeployOutcome{ExitCode: code}, nil
	}
	return &DeployOutcome{ExitCode: code}, fmt.Errorf("clickonce deployment exited with code %d", code)
}

func runWinget(
	ctx context.Context,
	job *protocol.AppDeployJobPayload,
	workDir string,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	if strings.TrimSpace(job.WingetID) == "" {
		return &DeployOutcome{ExitCode: -1}, fmt.Errorf("winget_id is required for winget deployments")
	}
	wingetExe, err := resolveWingetForSystem()
	if err != nil {
		return &DeployOutcome{ExitCode: -1}, err
	}
	args := []string{
		"install",
		"--id", job.WingetID,
		"--exact",
		"--silent",
		"--accept-package-agreements",
		"--accept-source-agreements",
		"--disable-interactivity",
		"--scope", "machine",
	}
	if job.VersionPinned && strings.TrimSpace(job.Version) != "" && !strings.EqualFold(strings.TrimSpace(job.Version), "latest") {
		args = append(args, "--version", strings.TrimSpace(job.Version))
	}
	if job.ForceInstall {
		args = append(args, "--force")
	}
	args = append(args, job.SilentArgs...)
	emit(onChunk, "stdout", fmt.Sprintf("[winget] invoking %s for package %s (version=%s, pinned=%v)...\n", wingetExe, job.WingetID, job.Version, job.VersionPinned))
	code, err := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: wingetExe,
		Args:    args,
		WorkDir: workDir,
		RunAs:   "system",
	}, onChunk)
	if err != nil {
		return &DeployOutcome{ExitCode: code}, err
	}
	// Winget returns -1978335189 (0x8A15002B) when no newer upgrade is applicable / already installed.
	if code == 0 || uint32(code) == 0x8A15002B || slices.Contains(job.SuccessExitCodes, code) {
		return &DeployOutcome{ExitCode: 0}, nil
	}
	return &DeployOutcome{ExitCode: code}, fmt.Errorf("winget exited with code %d (0x%X)", code, uint32(code))
}

// resolveWingetForSystem locates winget.exe inside WindowsApps so NT AUTHORITY\SYSTEM can run it reliably.
func resolveWingetForSystem() (string, error) {
	matches, _ := filepath.Glob(`C:\Program Files\WindowsApps\Microsoft.DesktopAppInstaller_*_x64__8wekyb3d8bbwe\winget.exe`)
	if len(matches) > 0 {
		return matches[len(matches)-1], nil
	}
	if p, err := exec.LookPath("winget.exe"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("winget.exe (DesktopAppInstaller) not found on endpoint")
}

func extractZipSafe(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)

	for _, f := range r.File {
		target := filepath.Join(destDir, f.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) && filepath.Clean(target) != filepath.Clean(destDir) {
			return fmt.Errorf("zip slip path traversal blocked: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}
