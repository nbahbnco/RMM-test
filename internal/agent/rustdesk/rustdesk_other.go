//go:build !windows

package rustdesk

import (
	"context"

	"github.com/ivan/rmm/internal/agent/config"
)

func FindInstallation() (Installation, bool) {
	return Installation{}, false
}

func FindSidecar() (Installation, bool) {
	return Installation{}, false
}

func ReadPeerID() string {
	return ""
}

func EnsureInstalledAndConfigured(
	_ context.Context,
	_ *config.State,
	_ config.Paths,
	_ func(format string, args ...any),
) (*InstallResult, error) {
	return &InstallResult{
		Warning: "bundled RustDesk auto-install is only implemented on Windows",
	}, nil
}
