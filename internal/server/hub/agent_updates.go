package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/protocol"
)

// ReconcileAgentUpdates dispatches the next pending signed A/B self-update for an online agent.
func (h *Hub) ReconcileAgentUpdates(ctx context.Context, agentID string) (*db.Job, error) {
	if !h.IsConnected(agentID) {
		return nil, nil
	}

	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()

	if !h.IsConnected(agentID) {
		return nil, nil
	}

	dep, err := h.store.NextEligibleAgentUpdateForAgent(ctx, agentID)
	if err != nil || dep == nil {
		return nil, err
	}

	rel, err := h.store.GetAgentRelease(ctx, dep.ReleaseID)
	if err != nil {
		return nil, err
	}

	url, err := h.s3.PresignGet(ctx, rel.S3Key, presignTTL)
	if err != nil {
		return nil, fmt.Errorf("presign agent release: %w", err)
	}

	jobID := uuid.NewString()
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindAgentUpdate,
		IssuedAt: time.Now().UTC(),
		AgentUpdate: &protocol.AgentUpdateJobPayload{
			ReleaseID:    rel.ID,
			Version:      rel.Version,
			OS:           rel.OS,
			Arch:         rel.Arch,
			Filename:     rel.Filename,
			DownloadURL:  url,
			SHA256:       rel.SHA256,
			SizeBytes:    rel.SizeBytes,
			SignatureHex: rel.SignatureHex,
		},
	}
	raw, _ := json.Marshal(disp)
	j := db.Job{
		ID:      jobID,
		OrgID:   dep.OrgID,
		AgentID: dep.AgentID,
		Kind:    string(protocol.JobKindAgentUpdate),
		Summary: fmt.Sprintf("Agent A/B Self-Update -> v%s (attempt %d/%d)", rel.Version, dep.Attempts+1, dep.MaxAttempts),
		Payload: raw,
	}
	if err := h.store.CreateJob(ctx, &j); err != nil {
		return nil, err
	}
	if err := h.store.MarkAgentUpdateInProgress(ctx, dep.ID, jobID); err != nil {
		return nil, err
	}

	dispatched, err := h.DispatchJob(ctx, &j)
	if err != nil || !dispatched {
		_ = h.store.RecordAgentUpdateJobOutcome(ctx, jobID, false, false, "failed to push agent_update frame to endpoint")
		return nil, err
	}
	h.logger.Info("dispatched signed A/B agent self-update", "agent_id", agentID, "target_version", rel.Version, "job_id", jobID)
	return &j, nil
}
