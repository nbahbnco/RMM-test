//go:build !windows

package service

import (
	"context"
	"errors"
	"log/slog"
)

// IsServiceSession reports false on non-Windows platforms (run under systemd/foreground).
func IsServiceSession() bool {
	return false
}

// Install is only supported for the Windows Service Control Manager.
func Install(_ string) error {
	return errors.New("windows service install is not supported on this OS; use systemd or 'rmm-agent run'")
}

// Uninstall is only supported for the Windows Service Control Manager.
func Uninstall() error {
	return errors.New("windows service uninstall is not supported on this OS")
}

// Start is only supported for the Windows Service Control Manager.
func Start() error {
	return errors.New("windows service start is not supported on this OS")
}

// Stop is only supported for the Windows Service Control Manager.
func Stop() error {
	return errors.New("windows service stop is not supported on this OS")
}

// RunAsService is only invoked when running under Windows SCM.
func RunAsService(_ *slog.Logger, _ func(context.Context) error) error {
	return errors.New("windows service runner is not supported on this OS")
}
