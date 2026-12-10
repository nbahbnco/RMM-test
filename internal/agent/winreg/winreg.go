package winreg

import (
	"context"
	"fmt"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

// Outcome summarizes a Windows Registry / ADMX policy execution run on an endpoint.
type Outcome struct {
	ExitCode     int
	AppliedCount int
	FailedCount  int
}

// Execute applies a batch of compiled ADMX and/or custom Windows Registry operations.
func Execute(
	ctx context.Context,
	req *protocol.RegistryJobPayload,
	onChunk executor.OutputCallback,
) (*Outcome, error) {
	if req == nil || len(req.Operations) == 0 {
		return &Outcome{ExitCode: -1}, fmt.Errorf("registry job contains zero operations")
	}
	return applyPlatformRegistry(ctx, req, onChunk)
}
