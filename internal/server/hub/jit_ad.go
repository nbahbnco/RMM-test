package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/ad"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

// DispatchJITADRevoke creates and dispatches an Ed25519-signed AD revocation job for a JIT session
// and immediately burns its ephemeral password from Valkey.
func (h *Hub) DispatchJITADRevoke(ctx context.Context, sess *db.JITADSession, revokedBy string) (*db.Job, error) {
	if sess == nil {
		return nil, fmt.Errorf("nil JIT AD session")
	}
	if h.vk != nil {
		_ = h.vk.BurnJITPassword(ctx, sess.ID)
	}
	if sess.ConnectorAgentID == "" {
		return nil, fmt.Errorf("no AD connector agent associated with session")
	}

	scriptBody, err := ad.BuildRevokeJITUserScript(ad.RevokeSpec{
		SAMAccountName:    sess.SAMAccountName,
		DistinguishedName: sess.ADDistinguishedName,
		ExpiryAction:      sess.ExpiryAction,
	})
	if err != nil {
		return nil, err
	}

	sp := protocol.ScriptJobPayload{
		Name:           fmt.Sprintf("JIT AD Revoke (%s)", sess.SAMAccountName),
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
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
	j := db.Job{
		ID:      jobID,
		OrgID:   sess.OrgID,
		AgentID: sess.ConnectorAgentID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("JIT AD Revoke (%s): %s", sess.ExpiryAction, sess.SAMAccountName),
		Payload: raw,
	}
	if err := h.store.CreateJob(ctx, &j); err != nil {
		return nil, err
	}
	if _, err := h.store.MarkJITADSessionRevoking(ctx, sess.ID, revokedBy, j.ID); err != nil {
		return nil, err
	}
	_, _ = h.DispatchJob(ctx, &j)
	return &j, nil
}

// ReconcileExpiredJITADSessions checks for active JIT AD sessions whose TTL has elapsed
// and automatically dispatches signed AD cleanup/revocation jobs to their tenant's DC connector.
func (h *Hub) ReconcileExpiredJITADSessions(ctx context.Context) {
	expired, err := h.store.ListExpiredActiveJITADSessions(ctx)
	if err != nil || len(expired) == 0 {
		return
	}
	for i := range expired {
		sess := &expired[i]
		if sess.ConnectorAgentID == "" || !h.IsConnected(sess.ConnectorAgentID) {
			// Burn Valkey password immediately even if DC agent is temporarily offline;
			// AD KDC native AccountExpirationDate already blocks logon at expiry time.
			if h.vk != nil {
				_ = h.vk.BurnJITPassword(ctx, sess.ID)
			}
			continue
		}
		if j, err := h.DispatchJITADRevoke(ctx, sess, "system:ttl_expired"); err == nil {
			h.logger.Info("dispatched automatic TTL expiration revoke for JIT AD session",
				"session_id", sess.ID,
				"sam", sess.SAMAccountName,
				"job_id", j.ID,
			)
		}
	}
}

func (h *Hub) handleJITADJobOutcome(ctx context.Context, jobID string, succeeded bool, stdout, stderr, errMsg string) {
	combinedErr := strings.TrimSpace(errMsg)
	if combinedErr == "" {
		combinedErr = strings.TrimSpace(stderr)
	}
	if combinedErr == "" && !succeeded {
		combinedErr = strings.TrimSpace(stdout)
	}

	// 1. Check AD Discovery job completion
	var disc ad.DiscoveryOutput
	if succeeded && ad.ParseMarkedJSON(stdout, "RMM_AD_DISCOVERY_JSON=", &disc) {
		if orgID, matched, _ := h.store.CompleteADDiscoveryJob(
			ctx, jobID, true,
			disc.DomainName, disc.ForestName, disc.DomainDN, disc.SiteName,
			disc.DomainControllers, disc.OUs, disc.Groups, "",
		); matched {
			h.store.WriteAudit(ctx, orgID, "system:ad_connector", "jit_ad.discovery_succeeded", "tenant_ad_config", orgID, map[string]any{
				"domain":      disc.DomainName,
				"domain_dn":   disc.DomainDN,
				"dc_count":    len(disc.DomainControllers),
				"ou_count":    len(disc.OUs),
				"group_count": len(disc.Groups),
			})
			return
		}
	} else if !succeeded {
		if orgID, matched, _ := h.store.CompleteADDiscoveryJob(ctx, jobID, false, "", "", "", "", nil, nil, nil, combinedErr); matched {
			h.store.WriteAudit(ctx, orgID, "system:ad_connector", "jit_ad.discovery_failed", "tenant_ad_config", orgID, map[string]any{
				"error": combinedErr,
			})
			return
		}
	}

	// 2. Check JIT AD Provision job completion
	var prov ad.ProvisionOutput
	parsedProv := succeeded && ad.ParseMarkedJSON(stdout, "RMM_JIT_RESULT_JSON=", &prov)
	if sess, matched, _ := h.store.CompleteJITADProvisionJob(
		ctx, jobID, succeeded && parsedProv,
		prov.DistinguishedName, prov.ObjectGUID, prov.SID, prov.UserPrincipalName,
		func() string {
			if !succeeded {
				return combinedErr
			}
			if !parsedProv {
				return "AD provisioning script did not emit RMM_JIT_RESULT_JSON"
			}
			return ""
		}(),
	); matched && sess != nil {
		if sess.Status == "active" {
			h.store.WriteAudit(ctx, sess.OrgID, sess.RequesterActor, "jit_ad.provisioned", "jit_ad_session", sess.ID, map[string]any{
				"sam":        sess.SAMAccountName,
				"domain":     sess.DomainName,
				"dn":         sess.ADDistinguishedName,
				"groups":     sess.Groups,
				"expires_at": sess.ExpiresAt,
			})
		} else {
			if h.vk != nil {
				_ = h.vk.BurnJITPassword(ctx, sess.ID)
			}
			h.store.WriteAudit(ctx, sess.OrgID, sess.RequesterActor, "jit_ad.provision_failed", "jit_ad_session", sess.ID, map[string]any{
				"sam":   sess.SAMAccountName,
				"error": sess.LastError,
			})
		}
		return
	}

	// 3. Check JIT AD Revoke job completion
	if sess, matched, _ := h.store.CompleteJITADRevokeJob(ctx, jobID, succeeded, combinedErr); matched && sess != nil {
		if h.vk != nil {
			_ = h.vk.BurnJITPassword(ctx, sess.ID)
		}
		action := "jit_ad." + sess.Status
		h.store.WriteAudit(ctx, sess.OrgID, sess.RevokedBy, action, "jit_ad_session", sess.ID, map[string]any{
			"sam":           sess.SAMAccountName,
			"expiry_action": sess.ExpiryAction,
			"error":         sess.LastError,
		})
	}
}
