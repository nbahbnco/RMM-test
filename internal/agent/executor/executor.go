package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

// OutputCallback receives live stdout/stderr text chunks as they arrive from the child process.
type OutputCallback func(stream string, data string)

type Runner struct {
	pinnedPubKeyHex string
}

func NewRunner(scriptSignPubKeyHex string) *Runner {
	return &Runner{pinnedPubKeyHex: scriptSignPubKeyHex}
}

// ExecuteScript verifies the Ed25519 signature, stages the script in a controlled workspace,
// executes it in an OS-isolated process tree (Windows Job Object / Unix process group), and cleans up.
func (r *Runner) ExecuteScript(
	parentCtx context.Context,
	job *protocol.ScriptJobPayload,
	onChunk OutputCallback,
) (exitCode int, timedOut bool, err error) {
	if job == nil {
		return -1, false, errors.New("nil script payload")
	}

	// 1. Strict Ed25519 cryptographic signature verification BEFORE writing or running anything.
	if err := pki.VerifyScript(r.pinnedPubKeyHex, job.Shell, job.Body, job.SignatureHex); err != nil {
		return -1, false, fmt.Errorf("security check rejected script: %w", err)
	}

	runAs := strings.ToLower(strings.TrimSpace(job.RunAs))
	if runAs == "" {
		runAs = "system"
	}

	// 2. Stage script file in an isolated per-job directory (avoiding C:\Windows\SystemTemp when running as active_user).
	baseDir, err := prepareStagingRoot(runAs)
	if err != nil {
		return -1, false, fmt.Errorf("prepare staging root: %w", err)
	}
	workDir, err := os.MkdirTemp(baseDir, "rmm-script-*")
	if err != nil {
		return -1, false, fmt.Errorf("create temp script dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	shell := strings.ToLower(strings.TrimSpace(job.Shell))
	ext, content := formatScriptFile(shell, job.Body)
	scriptPath := filepath.Join(workDir, "script"+ext)
	if err := os.WriteFile(scriptPath, content, 0o755); err != nil {
		return -1, false, fmt.Errorf("write staged script: %w", err)
	}

	timeout := time.Duration(job.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	exePath, cmdArgs, err := resolveShellInvocation(shell, scriptPath, job.Args)
	if err != nil {
		return -1, false, err
	}

	code, runErr := RunIsolatedCommand(ctx, CommandSpec{
		ExePath: exePath,
		Args:    cmdArgs,
		WorkDir: workDir,
		Env:     job.Env,
		RunAs:   runAs,
	}, onChunk)

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return -1, true, fmt.Errorf("script exceeded timeout of %s (entire process tree terminated)", timeout)
	}
	return code, false, runErr
}

// CommandSpec describes a process invocation isolated inside a Windows Job Object or Unix process group.
type CommandSpec struct {
	ExePath string
	Args    []string
	WorkDir string
	Env     map[string]string
	RunAs   string // system | active_user
}

func formatScriptFile(shell, body string) (ext string, content []byte) {
	switch shell {
	case "pwsh", "powershell":
		// Prepend UTF-8 BOM so Windows PowerShell 5.1 reliably parses UTF-8 characters.
		crlf := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")
		bom := []byte{0xEF, 0xBB, 0xBF}
		return ".ps1", append(bom, []byte(crlf)...)
	case "cmd":
		crlf := "@echo off\r\n" + strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")
		return ".cmd", []byte(crlf)
	default:
		lf := strings.ReplaceAll(body, "\r\n", "\n")
		return ".sh", []byte(lf)
	}
}
