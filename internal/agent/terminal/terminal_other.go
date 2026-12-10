//go:build !windows

package terminal

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

type pipeShellSession struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	closeOnce sync.Once
	mu        sync.Mutex
	closed    bool
}

func startPlatformPTY(
	_ context.Context,
	_ string,
	shell string,
	_, _ int,
	onOutput func([]byte),
	onClosed func(exitCode int, errMsg string),
) (ptySession, error) {
	sh := "/bin/bash"
	if strings.EqualFold(shell, "sh") {
		sh = "/bin/sh"
	} else if _, err := exec.LookPath("/bin/bash"); err != nil {
		sh = "/bin/sh"
	}
	cmd := exec.Command(sh)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", sh, err)
	}

	sess := &pipeShellSession{cmd: cmd, stdin: stdin}

	pump := func(r io.Reader) {
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				onOutput(chunk)
			}
			if err != nil {
				break
			}
		}
	}
	go pump(stdout)
	go pump(stderr)
	go func() {
		err := cmd.Wait()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		_ = sess.Close()
		onClosed(code, "")
	}()
	return sess, nil
}

func (s *pipeShellSession) Write(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.stdin == nil {
		return fmt.Errorf("terminal closed")
	}
	_, err := s.stdin.Write(data)
	return err
}

func (s *pipeShellSession) Resize(_, _ int) error {
	return nil
}

func (s *pipeShellSession) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		stdin := s.stdin
		s.stdin = nil
		s.mu.Unlock()
		if stdin != nil {
			_ = stdin.Close()
		}
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
	})
	return nil
}
