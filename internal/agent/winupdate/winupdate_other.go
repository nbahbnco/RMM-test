//go:build !windows

package winupdate

import (
	"context"
	"errors"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

func IsSupported() bool {
	return false
}

func runPlatformWinUpdate(
	_ context.Context,
	_ string,
	_ *protocol.WinUpdateJobPayload,
	_ executor.OutputCallback,
) (*Outcome, error) {
	return &Outcome{ExitCode: -1}, errors.New("windows update agent (WUA) is only supported on Windows endpoints")
}
