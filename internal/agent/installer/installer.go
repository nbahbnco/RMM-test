package installer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/ivan/rmm/pkg/versionutil"
)

type DeployOutcome struct {
	ExitCode         int
	RebootRequired   bool
	AlreadyInstalled bool
	TimedOut         bool
	FailureLogStored bool
}

// Deploy executes a stateful application deployment / upgrade workflow:
// 1. Pre-check DetectionRule with version-aware upgrade/pin evaluation (skips only if target version is satisfied and !ForceInstall)
// 2. Presigned artifact download with HTTP Range resume + SHA-256 verification
// 3. OS-native silent installation (MSI with 1618 retry / 3010 reboot detection, EXE, ZIP, Winget, MSIX, JAR, ClickOnce)
// 4. Post-install DetectionRule verification
func Deploy(
	parentCtx context.Context,
	job *protocol.AppDeployJobPayload,
	onChunk executor.OutputCallback,
) (*DeployOutcome, error) {
	if job == nil {
		return nil, errors.New("nil app_deploy payload")
	}

	// 1. Pre-install idempotency & version-upgrade check
	if !job.ForceInstall && job.DetectionRule != nil {
		installed, detectedVer, detail := CheckInstalled(job.DetectionRule)
		if installed {
			if versionutil.SatisfiesTarget(detectedVer, job.Version, job.VersionPinned) {
				emit(onChunk, "stdout", fmt.Sprintf("[detect] %s %s already satisfied (%s) — skipping install.\n", job.Name, job.Version, detail))
				return &DeployOutcome{
					ExitCode:         0,
					AlreadyInstalled: true,
				}, nil
			}
			emit(onChunk, "stdout", fmt.Sprintf("[detect] %s present at %q (%s), target version is %q (pinned=%v) — proceeding with upgrade/install.\n",
				job.Name, detectedVer, detail, job.Version, job.VersionPinned))
		}
	}

	timeout := time.Duration(job.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	workDir, err := os.MkdirTemp("", "rmm-pkg-*")
	if err != nil {
		return nil, fmt.Errorf("create staging dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	installerType := strings.ToLower(strings.TrimSpace(job.InstallerType))
	var stagedFile string

	skipDownload := installerType == "winget" ||
		(installerType == "clickonce" && job.DownloadURL == "" && hasClickOnceManifestArg(job.SilentArgs))

	// 2. Download & verify SHA-256 from artifact storage (for binary packages)
	if !skipDownload {
		if job.DownloadURL == "" {
			return nil, errors.New("download_url is required for binary package deployment")
		}
		fname := filepath.Base(job.Filename)
		if fname == "" || fname == "." {
			fname = "installer." + installerType
		}
		stagedFile = filepath.Join(workDir, fname)
		emit(onChunk, "stdout", fmt.Sprintf("[download] pulling %s (%d bytes)...\n", fname, job.SizeBytes))
		if err := DownloadWithResume(ctx, job.DownloadURL, stagedFile, job.SHA256, onChunk); err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return &DeployOutcome{ExitCode: -1, TimedOut: true}, fmt.Errorf("download timed out")
			}
			return &DeployOutcome{ExitCode: -1}, err
		}
		emit(onChunk, "stdout", fmt.Sprintf("[verify] SHA-256 verified (%s)\n", job.SHA256))
	}

	// 3. Invoke OS installer handler
	outcome, runErr := runPlatformInstaller(ctx, job, installerType, stagedFile, workDir, onChunk)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		if outcome == nil {
			outcome = &DeployOutcome{ExitCode: -1}
		}
		outcome.TimedOut = true
		return outcome, fmt.Errorf("installer exceeded timeout of %s", timeout)
	}
	if runErr != nil {
		return outcome, runErr
	}

	// 4. Post-install detection rule verification
	if job.DetectionRule != nil {
		installed, _, detail := CheckInstalled(job.DetectionRule)
		if !installed {
			return outcome, fmt.Errorf("installer exited %d, but post-install detection rule failed (%s)", outcome.ExitCode, job.DetectionRule.Type)
		}
		emit(onChunk, "stdout", fmt.Sprintf("[detect] post-install verification passed (%s)\n", detail))
	}

	return outcome, nil
}

func hasClickOnceManifestArg(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(a)), "MANIFEST_URL=") {
			val := strings.TrimSpace(a[len("MANIFEST_URL="):])
			if val != "" {
				return true
			}
		}
	}
	return false
}
