package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/localusers"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

// DispatchLocalLAPSRotate generates a fresh complex password, seals it with AES-256-GCM in pending_password_enc,
// and dispatches an Ed25519-signed PowerShell rotation job with the secret injected strictly in-memory via RMM_LAPS_PASS.
func (h *Hub) DispatchLocalLAPSRotate(
	ctx context.Context,
	agentID, orgID, managedUsername string,
	createIfMissing bool,
	passwordLength int,
	actor string,
) (*db.Job, bool, error) {
	if !h.IsConnected(agentID) {
		return nil, false, fmt.Errorf("agent %s is offline; Local LAPS rotation requires an online mTLS connection (plaintext password is never queued in PostgreSQL)", agentID)
	}
	if strings.TrimSpace(managedUsername) == "" {
		managedUsername = "rmm-laps-admin"
	}
	pw, err := localusers.GeneratePassword(passwordLength)
	if err != nil {
		return nil, false, err
	}
	aesKey := localusers.DeriveLAPSKey(h.pki.ScriptPrivKey)
	encPw, err := localusers.SealSecret(aesKey, pw)
	if err != nil {
		return nil, false, err
	}
	scriptBody, err := localusers.BuildRotateLocalLAPSScript(localusers.RotateLAPSSpec{
		ManagedUsername: managedUsername,
		CreateIfMissing: createIfMissing,
	})
	if err != nil {
		return nil, false, err
	}

	sp := protocol.ScriptJobPayload{
		Name:           fmt.Sprintf("Local LAPS Rotate (%s)", managedUsername),
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
		Env:            map[string]string{"RMM_LAPS_PASS": pw},
		TimeoutSeconds: 60,
		SignatureHex:   pki.SignScript(h.pki.ScriptPrivKey, "powershell", scriptBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindScript,
		IssuedAt: time.Now().UTC(),
		Script:   &sp,
	}
	raw, _ := json.Marshal(disp)

	safeDisp := disp
	safeScript := sp
	safeScript.Env = map[string]string{"RMM_LAPS_PASS": "***REDACTED***"}
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   orgID,
		AgentID: agentID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("Local LAPS Rotate: %s", managedUsername),
		Payload: safeRaw,
	}
	if err := h.store.CreateJob(ctx, &j); err != nil {
		return nil, false, err
	}
	if err := h.store.BeginLocalLAPSRotation(ctx, agentID, orgID, managedUsername, encPw, j.ID, actor); err != nil {
		return nil, false, err
	}

	dispatchJob := j
	dispatchJob.Payload = raw
	dispatched, err := h.DispatchJob(ctx, &dispatchJob)
	if err != nil {
		return &j, false, err
	}
	return &j, dispatched, nil
}

// ReconcileDueLocalLAPS rotates Local LAPS passwords automatically for online Windows endpoints
// whose organization has enabled Local LAPS auto_rotate.
func (h *Hub) ReconcileDueLocalLAPS(ctx context.Context) {
	due, err := h.store.ListDueLocalLAPSAgents(ctx)
	if err != nil || len(due) == 0 {
		return
	}
	for _, item := range due {
		if !h.IsConnected(item.AgentID) {
			continue
		}
		j, dispatched, err := h.DispatchLocalLAPSRotate(
			ctx, item.AgentID, item.OrgID, item.ManagedUsername, item.CreateIfMissing, item.PasswordLength, "system:auto_laps",
		)
		if err == nil && dispatched && j != nil {
			h.logger.Info("dispatched automatic Local LAPS rotation",
				"agent_id", item.AgentID,
				"hostname", item.Hostname,
				"username", item.ManagedUsername,
				"job_id", j.ID,
			)
		}
	}
}

func (h *Hub) handleLocalUsersJobOutcome(ctx context.Context, jobID string, succeeded bool, stdout, stderr, errMsg string) {
	combinedErr := strings.TrimSpace(errMsg)
	if combinedErr == "" {
		combinedErr = strings.TrimSpace(stderr)
	}
	if combinedErr == "" && !succeeded {
		combinedErr = strings.TrimSpace(stdout)
	}

	// 1. Local Users & Groups Scan
	scan, parsedScan := localusers.ParseScanOutput(stdout)
	if agentID, orgID, matched, _ := h.store.CompleteLocalUserScanJob(
		ctx, jobID, succeeded && parsedScan, scan,
		func() string {
			if !succeeded {
				return combinedErr
			}
			if !parsedScan {
				return "local user scan script did not emit RMM_LOCAL_USERS_JSON"
			}
			return ""
		}(),
	); matched {
		action := "local_users.scan_failed"
		meta := map[string]any{"job_id": jobID, "error": combinedErr}
		if succeeded && parsedScan && scan != nil {
			action = "local_users.scan_succeeded"
			meta = map[string]any{"job_id": jobID, "users": len(scan.Users), "groups": len(scan.Groups)}
		}
		h.store.WriteAudit(ctx, orgID, "system:agent", action, "agent", agentID, meta)
		return
	}

	// 2. Local LAPS Rotation
	lapsOut, parsedLAPS := localusers.ParseLAPSOutput(stdout)
	if st, matched, _ := h.store.CompleteLocalLAPSRotationJob(
		ctx, jobID, succeeded && parsedLAPS, lapsOut,
		func() string {
			if !succeeded {
				return combinedErr
			}
			if !parsedLAPS {
				return "Local LAPS rotation script did not emit RMM_LOCAL_LAPS_JSON"
			}
			return ""
		}(),
	); matched && st != nil {
		if succeeded && parsedLAPS {
			h.store.WriteAudit(ctx, st.OrgID, st.LastRotatedBy, "local_laps.rotated", "agent", st.AgentID, map[string]any{
				"username":   st.ManagedUsername,
				"sid":        st.AccountSID,
				"expires_at": st.ExpiresAt,
				"job_id":     jobID,
			})
		} else {
			h.store.WriteAudit(ctx, st.OrgID, st.LastRotatedBy, "local_laps.rotate_failed", "agent", st.AgentID, map[string]any{
				"username": st.ManagedUsername,
				"error":    st.LastError,
				"job_id":   jobID,
			})
		}
	}
}
