package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/ad"
	"github.com/ivan/rmm/internal/server/bitlocker"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

const (
	// ADBitLockerVaultNS is the Valkey namespace holding transient AD BitLocker recovery passwords.
	ADBitLockerVaultNS = "adbl"
	// ADBitLockerVaultTTL bounds how long a fetched recovery password stays retrievable.
	ADBitLockerVaultTTL = 3 * time.Minute

	redactedSecretLine = ad.BitLockerSecretMarker + `{"redacted":true,"note":"stored in ephemeral vault"}`
)

// ScriptDispatchSpec describes a generic Ed25519-signed PowerShell job.
type ScriptDispatchSpec struct {
	AgentID        string
	OrgID          string
	Name           string
	Summary        string
	Body           string
	Env            map[string]string // secret env vars; always redacted in the stored payload
	TimeoutSeconds int
	RunAs          string
	// SecretOutput marks jobs whose stdout carries a secret: live streaming is suppressed.
	SecretOutput bool
	// Before runs after the job row exists but before dispatch (to attach domain-specific state).
	Before func(ctx context.Context, jobID string) error
}

// DispatchSignedScript creates, records and dispatches a signed PowerShell job.
// The stored payload never contains the values of Env.
func (h *Hub) DispatchSignedScript(ctx context.Context, spec ScriptDispatchSpec) (*db.Job, bool, error) {
	if spec.AgentID == "" {
		return nil, false, fmt.Errorf("no target agent")
	}
	if spec.RunAs == "" {
		spec.RunAs = "system"
	}
	if spec.TimeoutSeconds <= 0 {
		spec.TimeoutSeconds = 120
	}
	sp := protocol.ScriptJobPayload{
		Name:           spec.Name,
		Shell:          "powershell",
		RunAs:          spec.RunAs,
		Body:           spec.Body,
		Env:            spec.Env,
		TimeoutSeconds: spec.TimeoutSeconds,
		SignatureHex:   pki.SignScript(h.pki.ScriptPrivKey, "powershell", spec.Body),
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
	if len(sp.Env) > 0 {
		red := make(map[string]string, len(sp.Env))
		for k := range sp.Env {
			red[k] = "***REDACTED***"
		}
		safeScript.Env = red
	}
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   spec.OrgID,
		AgentID: spec.AgentID,
		Kind:    string(protocol.JobKindScript),
		Summary: spec.Summary,
		Payload: safeRaw,
	}
	if err := h.store.CreateJob(ctx, &j); err != nil {
		return nil, false, err
	}
	if spec.SecretOutput {
		h.secretJobs.Store(jobID, struct{}{})
	}
	if spec.Before != nil {
		if err := spec.Before(ctx, jobID); err != nil {
			h.secretJobs.Delete(jobID)
			return &j, false, err
		}
	}
	dispatchJob := j
	dispatchJob.Payload = raw
	dispatched, err := h.DispatchJob(ctx, &dispatchJob)
	if err != nil {
		return &j, false, err
	}
	return &j, dispatched, nil
}

// isSecretJob reports whether live output streaming must be suppressed for the job.
func (h *Hub) isSecretJob(jobID string) bool {
	_, ok := h.secretJobs.Load(jobID)
	return ok
}

// interceptADBitLockerSecret extracts a recovery password emitted by BuildFetchADBitLockerKeyScript,
// parks it in short-lived Valkey storage and returns stdout with the secret line redacted.
func (h *Hub) interceptADBitLockerSecret(ctx context.Context, jobID, stdout string) string {
	defer h.secretJobs.Delete(jobID)
	if !strings.Contains(stdout, ad.BitLockerSecretMarker) {
		return stdout
	}
	var sec ad.ADBitLockerSecretOutput
	if ad.ParseMarkedJSON(stdout, ad.BitLockerSecretMarker, &sec) && sec.RecoveryPassword != "" && h.vk != nil {
		raw, _ := json.Marshal(sec)
		if err := h.vk.SaveEphemeralSecret(ctx, ADBitLockerVaultNS, jobID, string(raw), ADBitLockerVaultTTL); err != nil {
			h.logger.Warn("failed to park AD BitLocker secret in vault", "job_id", jobID, "err", err)
		}
	}
	lines := strings.Split(stdout, "\n")
	for i, ln := range lines {
		if strings.Contains(ln, ad.BitLockerSecretMarker) {
			lines[i] = redactedSecretLine
		}
	}
	return strings.Join(lines, "\n")
}

// DispatchADBitLockerSecretFetch asks the AD connector for a live recovery password.
// The password is only ever stored in Valkey for ADBitLockerVaultTTL and is burned on first read.
func (h *Hub) DispatchADBitLockerSecretFetch(ctx context.Context, connectorAgentID, orgID, computerDN, objectGUID, recoveryKeyID, actor string) (*db.Job, bool, error) {
	body, err := ad.BuildFetchADBitLockerKeyScript(computerDN, objectGUID, recoveryKeyID)
	if err != nil {
		return nil, false, err
	}
	return h.DispatchSignedScript(ctx, ScriptDispatchSpec{
		AgentID:        connectorAgentID,
		OrgID:          orgID,
		Name:           "AD BitLocker Recovery Key Fetch",
		Summary:        "AD BitLocker key fetch (requested by " + actor + ")",
		Body:           body,
		TimeoutSeconds: 60,
		SecretOutput:   true,
	})
}

// handleADMgmtJobOutcome persists results of BitLocker scans, AD directory syncs,
// AD BitLocker metadata syncs and GPO backups.
func (h *Hub) handleADMgmtJobOutcome(ctx context.Context, jobID string, succeeded bool, stdout, stderr, errMsg string) {
	combinedErr := strings.TrimSpace(errMsg)
	if combinedErr == "" {
		combinedErr = strings.TrimSpace(stderr)
	}
	if combinedErr == "" && !succeeded {
		combinedErr = strings.TrimSpace(stdout)
	}
	if len(combinedErr) > 1000 {
		combinedErr = combinedErr[:1000]
	}

	// 1. Endpoint BitLocker scan / setup / backup / rotate
	if strings.Contains(stdout, bitlocker.ScanMarker) || !succeeded {
		scan, parsed := bitlocker.ParseScanOutput(stdout)
		emsg := ""
		if !succeeded {
			emsg = combinedErr
		} else if !parsed {
			emsg = "BitLocker script did not emit " + bitlocker.ScanMarker
		}
		if agentID, orgID, action, matched, _ := h.store.CompleteAgentBitLockerJob(ctx, jobID, succeeded && parsed, scan, emsg); matched {
			ev := "bitlocker." + action + "_succeeded"
			meta := map[string]any{"job_id": jobID}
			if emsg != "" {
				ev = "bitlocker." + action + "_failed"
				meta["error"] = emsg
			}
			h.store.WriteAudit(ctx, orgID, "system:agent", ev, "agent", agentID, meta)
			return
		}
	}

	// 2. AD directory sync
	var dir ad.DirectorySyncOutput
	dirParsed := succeeded && ad.ParseMarkedJSON(stdout, ad.DirSyncMarker, &dir)
	var dirPtr *ad.DirectorySyncOutput
	if dirParsed {
		dirPtr = &dir
	}
	dirErr := combinedErr
	if succeeded && !dirParsed {
		dirErr = "AD directory sync script did not emit " + ad.DirSyncMarker
	}
	if orgID, matched, _ := h.store.CompleteADDirectorySyncJob(ctx, jobID, dirParsed, dirPtr, dirErr); matched {
		if dirParsed {
			h.store.WriteAudit(ctx, orgID, "system:agent", "ad_mgmt.directory_synced", "organization", orgID, map[string]any{
				"job_id": jobID, "users": len(dir.Users), "groups": len(dir.Groups), "computers": len(dir.Computers), "gpos": len(dir.GPOs),
			})
			h.raiseTier0DriftAudit(ctx, orgID)
		} else {
			h.store.WriteAudit(ctx, orgID, "system:agent", "ad_mgmt.directory_sync_failed", "organization", orgID, map[string]any{"job_id": jobID, "error": dirErr})
		}
		return
	}

	// 3. AD BitLocker metadata sync (no secrets)
	var meta ad.ADBitLockerMetaOutput
	metaParsed := succeeded && ad.ParseMarkedJSON(stdout, ad.BitLockerMetaMarker, &meta)
	var metaPtr *ad.ADBitLockerMetaOutput
	if metaParsed {
		metaPtr = &meta
	}
	metaErr := combinedErr
	if succeeded && !metaParsed {
		metaErr = "AD BitLocker metadata script did not emit " + ad.BitLockerMetaMarker
	}
	if orgID, matched, _ := h.store.CompleteADBitLockerSyncJob(ctx, jobID, metaParsed, metaPtr, metaErr); matched {
		action := "ad_mgmt.bitlocker_synced"
		m := map[string]any{"job_id": jobID, "items": len(meta.Items)}
		if !metaParsed {
			action = "ad_mgmt.bitlocker_sync_failed"
			m = map[string]any{"job_id": jobID, "error": metaErr}
		}
		h.store.WriteAudit(ctx, orgID, "system:agent", action, "organization", orgID, m)
		return
	}

	// 4. GPO backup
	var gpo ad.GPOBackupOutput
	gpoParsed := succeeded && ad.ParseMarkedJSON(stdout, ad.GPOBackupMarker, &gpo)
	var gpoPtr *ad.GPOBackupOutput
	if gpoParsed {
		gpoPtr = &gpo
	}
	gpoErr := combinedErr
	if succeeded && !gpoParsed {
		gpoErr = "GPO backup script did not emit " + ad.GPOBackupMarker
	}
	if orgID, matched, _ := h.store.CompleteADGPOBackupJob(ctx, jobID, gpoParsed, gpoPtr, gpoErr); matched {
		action := "ad_mgmt.gpo_backup_completed"
		m := map[string]any{"job_id": jobID, "gpo": gpo.GPOName, "sha256": gpo.SHA256}
		if !gpoParsed {
			action = "ad_mgmt.gpo_backup_failed"
			m = map[string]any{"job_id": jobID, "error": gpoErr}
		}
		h.store.WriteAudit(ctx, orgID, "system:agent", action, "organization", orgID, m)
	}
}

// raiseTier0DriftAudit writes a high-severity audit record when privileged group membership
// deviates from the stored baseline (JIT-managed accounts are excluded by the store).
func (h *Hub) raiseTier0DriftAudit(ctx context.Context, orgID string) {
	snap, err := h.store.GetADDirectorySnapshot(ctx, orgID)
	if err != nil || snap == nil {
		return
	}
	for _, d := range snap.PrivilegedDrift {
		if !d.BaselineConfigured || len(d.UnexpectedMembers) == 0 {
			continue
		}
		h.store.WriteAudit(ctx, orgID, "system:ad_drift", "ad_mgmt.tier0_drift_detected", "ad_group", d.GroupName, map[string]any{
			"unexpected_members": d.UnexpectedMembers,
			"active_jit_members": d.ActiveJITMembers,
		})
	}
}
