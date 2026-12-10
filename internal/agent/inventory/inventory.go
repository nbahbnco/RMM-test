package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

// Outcome captures the result of an on-demand inventory scan job.
type Outcome struct {
	ExitCode int
	TimedOut bool
	Report   *protocol.InventoryReportPayload
}

// Sampler maintains stateful deltas (such as CPU times and Event Log bookmarks) between periodic telemetry ticks.
type Sampler struct {
	state platformSamplerState
}

// NewSampler creates a stateful telemetry sampler.
func NewSampler() *Sampler {
	return &Sampler{}
}

// CollectTelemetry collects lightweight CPU, RAM, fixed-disk, stopped automatic services, and recent critical events.
func (s *Sampler) CollectTelemetry(ctx context.Context) (*protocol.TelemetryPayload, error) {
	return s.collectPlatformTelemetry(ctx)
}

// BackgroundInventory performs a full hardware, disk, security, software, service, and event log inventory snapshot.
func BackgroundInventory(ctx context.Context) (*protocol.InventoryReportPayload, error) {
	req := &protocol.InventoryJobPayload{
		IncludeSoftware: true,
		IncludeServices: true,
		IncludeEvents:   true,
		TimeoutSeconds:  90,
	}
	out, err := ExecuteScanJob(ctx, "", req, nil)
	if err != nil {
		return nil, err
	}
	return out.Report, nil
}

// ExecuteScanJob executes an on-demand inventory scan job with optional live stdout streaming.
func ExecuteScanJob(
	ctx context.Context,
	jobID string,
	req *protocol.InventoryJobPayload,
	onChunk executor.OutputCallback,
) (*Outcome, error) {
	if req == nil {
		req = &protocol.InventoryJobPayload{
			IncludeSoftware: true,
			IncludeServices: true,
			IncludeEvents:   true,
			TimeoutSeconds:  90,
		}
	}
	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	emit := func(line string) {
		if onChunk != nil {
			onChunk("stdout", line+"\n")
		}
	}

	emit("[inventory] starting endpoint asset & security posture scan...")
	rep, err := collectPlatformInventory(runCtx, jobID, req, emit)
	if err != nil {
		timedOut := runCtx.Err() == context.DeadlineExceeded
		if onChunk != nil {
			onChunk("stderr", fmt.Sprintf("[inventory] error: %v\n", err))
		}
		return &Outcome{ExitCode: 1, TimedOut: timedOut}, err
	}

	if rep.CollectedAt.IsZero() {
		rep.CollectedAt = time.Now().UTC()
	}
	rep.TriggerJobID = jobID
	normalizeReport(rep)

	emit(fmt.Sprintf("[inventory] complete: %s %s | RAM=%dMB | Disks=%d | Software=%d | Services=%d | Events=%d",
		rep.Hardware.Manufacturer, rep.Hardware.Model, rep.Hardware.TotalRAMMB,
		len(rep.Disks), len(rep.Software), len(rep.Services), len(rep.RecentEvents)))

	return &Outcome{
		ExitCode: 0,
		Report:   rep,
	}, nil
}

func normalizeReport(rep *protocol.InventoryReportPayload) {
	if rep.Hardware.IPAddresses == nil {
		rep.Hardware.IPAddresses = []string{}
	}
	if rep.Hardware.MACAddresses == nil {
		rep.Hardware.MACAddresses = []string{}
	}
	if rep.Disks == nil {
		rep.Disks = []protocol.DiskInventory{}
	}
	if rep.Security.LocalAdmins == nil {
		rep.Security.LocalAdmins = []string{}
	}
	if rep.Software == nil {
		rep.Software = []protocol.InstalledSoftware{}
	}
	if rep.Services == nil {
		rep.Services = []protocol.ServiceInfo{}
	}
	if rep.RecentEvents == nil {
		rep.RecentEvents = []protocol.EventLogEntry{}
	}
}
