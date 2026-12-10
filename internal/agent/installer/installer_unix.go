//go:build !windows

package installer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

func CheckInstalled(rule *protocol.DetectionRule) (bool, string, string) {
	if rule == nil {
		return false, "", ""
	}
	if strings.EqualFold(rule.Type, "file_exists") && rule.FilePath != "" {
		p := os.ExpandEnv(rule.FilePath)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true, "", p
		}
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
	case "jar":
		return runUnixJAR(ctx, job, stagedFile, workDir, onChunk)
	default:
		return &DeployOutcome{ExitCode: -1}, fmt.Errorf("installer_type %q is not yet implemented on Unix endpoints", installerType)
	}
}

func runUnixJAR(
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

	javaExe, err := resolveJavaUnix(javaPath)
	if err != nil {
		return &DeployOutcome{ExitCode: -1}, err
	}
	args := append([]string{"-jar", jarPath}, forwardArgs...)
	emit(onChunk, "stdout", fmt.Sprintf("[jar] running %s %s...\n", javaExe, strings.Join(args, " ")))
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

func resolveJavaUnix(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		}
		return "", fmt.Errorf("configured JAVA_PATH %q not found", explicit)
	}
	if home := strings.TrimSpace(os.Getenv("JAVA_HOME")); home != "" {
		cand := filepath.Join(home, "bin", "java")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	if p, err := exec.LookPath("java"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("java runtime not found on PATH or JAVA_HOME")
}
