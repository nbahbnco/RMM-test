package winupdate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

// Outcome summarizes the result of a Windows Update scan or installation run.
type Outcome struct {
	ExitCode        int
	TimedOut        bool
	RebootRequired  bool
	AlreadyUpToDate bool
	InstalledCount  int
	FailedCount     int
	Report          *protocol.WinUpdateReportPayload
}

// Execute runs a Windows Update scan or installation task inside an isolated OS process tree.
func Execute(
	parentCtx context.Context,
	jobID string,
	req *protocol.WinUpdateJobPayload,
	onChunk executor.OutputCallback,
) (*Outcome, error) {
	if req == nil {
		return &Outcome{ExitCode: -1}, errors.New("nil win_update job payload")
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "scan"
	}
	if action != "scan" && action != "install" {
		return &Outcome{ExitCode: -1}, fmt.Errorf("unsupported win_update action %q (expected 'scan' or 'install')", req.Action)
	}
	req.Action = action

	timeoutSec := req.TimeoutSeconds
	if timeoutSec <= 0 {
		if action == "install" {
			timeoutSec = 2700 // 45 minutes default for cumulative updates
		} else {
			timeoutSec = 300 // 5 minutes default for WUA catalog scan
		}
	}

	ctx, cancel := context.WithTimeout(parentCtx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	out, err := runPlatformWinUpdate(ctx, jobID, req, onChunk)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		if out == nil {
			out = &Outcome{ExitCode: -1}
		}
		out.TimedOut = true
		return out, fmt.Errorf("windows update %s exceeded timeout of %ds", action, timeoutSec)
	}
	return out, err
}

// BackgroundScan performs a read-only periodic compliance scan if supported on the current OS.
func BackgroundScan(ctx context.Context) (*protocol.WinUpdateReportPayload, error) {
	out, err := Execute(ctx, "", &protocol.WinUpdateJobPayload{
		Action:         "scan",
		TimeoutSeconds: 240,
	}, nil)
	if err != nil {
		return nil, err
	}
	if out == nil || out.Report == nil {
		return nil, errors.New("empty windows update scan report")
	}
	return out.Report, nil
}
