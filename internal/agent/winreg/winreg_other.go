//go:build !windows

package winreg

import (
	"context"
	"fmt"
	"runtime"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

func applyPlatformRegistry(
	_ context.Context,
	_ *protocol.RegistryJobPayload,
	_ executor.OutputCallback,
) (*Outcome, error) {
	return &Outcome{ExitCode: -1}, fmt.Errorf("windows registry / ADMX policies are not supported on %s", runtime.GOOS)
}
