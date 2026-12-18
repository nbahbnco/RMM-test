//go:build !windows

package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

func prepareStagingRoot(runAs string) (string, error) {
	return "", nil
}

func resolveShellInvocation(shell, scriptPath string, extraArgs []string) (string, []string, error) {
	switch shell {
	case "bash":
		p, err := exec.LookPath("bash")
		if err != nil {
			return "", nil, errors.New("bash not found")
		}
		return p, append([]string{scriptPath}, extraArgs...), nil
	case "sh":
		return "/bin/sh", append([]string{scriptPath}, extraArgs...), nil
	case "pwsh":
		p, err := exec.LookPath("pwsh")
		if err != nil {
			return "", nil, errors.New("pwsh not found")
		}
		return p, append([]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-File", scriptPath}, extraArgs...), nil
	default:
		return "", nil, fmt.Errorf("shell %q is not supported on Unix endpoints", shell)
	}
}

func RunIsolatedCommand(ctx context.Context, spec CommandSpec, onChunk OutputCallback) (int, error) {
	cmd := exec.Command(spec.ExePath, spec.Args...)
	cmd.Dir = spec.WorkDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	env := os.Environ()
	for k, v := range spec.Env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return -1, err
	}

	if err := cmd.Start(); err != nil {
		return -1, err
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		readChunks(stdoutPipe, "stdout", onChunk)
	}()
	go func() {
		defer wg.Done()
		readChunks(stderrPipe, "stderr", onChunk)
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		<-waitCh //nolint:errcheck // process was killed after context cancellation
		wg.Wait()
		return -1, ctx.Err()
	case err := <-waitCh:
		wg.Wait()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				return exitErr.ExitCode(), nil
			}
			return -1, err
		}
		return 0, nil
	}
}

func readChunks(r io.Reader, streamName string, onChunk OutputCallback) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 && onChunk != nil {
			onChunk(streamName, string(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}
