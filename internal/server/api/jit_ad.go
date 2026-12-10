package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/ad"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

func (s *Server) handleListJITADPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, ad.BuiltinRolePresets())
}

func (s *Server) enrichTenantADConfigOnline(cfg *db.TenantADConfig) {
	if cfg == nil {
		return
	}
	for i := range cfg.Candidates {
		cfg.Candidates[i].Online = s.hub.IsConnected(cfg.Candidates[i].AgentID)
	}
}

func (s *Server) handleListTenantADConfigs(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListTenantADConfigs(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range list {
		s.enrichTenantADConfigOnline(&list[i])
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetTenantADConfig(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("id")
	cfg, err := s.store.GetTenantADConfig(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "organization not found")
		return
	}
	s.enrichTenantADConfigOnline(cfg)
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateTenantADConfig(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("id")
	var req db.TenantADConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.OrgID = orgID
	out, err := s.store.UpsertTenantADConfig(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.enrichTenantADConfigOnline(out)
	s.store.WriteAudit(r.Context(), orgID, s.actorFromReq(r), "jit_ad.config_update", "tenant_ad_config", orgID, map[string]any{
		"connector_agent_id":     out.ConnectorAgentID,
		"domain_name":            out.DomainName,
		"jit_ou_dn":              out.JITOUDN,
		"require_tier0_approval": out.RequireTier0Approval,
		"expiry_action":          out.ExpiryAction,
	})
	writeJSON(w, http.StatusOK, out)
}

// resolveADConnector picks the configured AD Connector agent for an organization, or falls back to
// an online Domain Controller (or domain-joined Windows server) in that organization.
func (s *Server) resolveADConnector(cfg *db.TenantADConfig) (agentID string, hostname string, online bool, err error) {
	if cfg == nil {
		return "", "", false, fmt.Errorf("tenant Active Directory configuration not found")
	}
	if cfg.ConnectorAgentID != "" {
		for _, c := range cfg.Candidates {
			if c.AgentID == cfg.ConnectorAgentID {
				return c.AgentID, c.Hostname, s.hub.IsConnected(c.AgentID), nil
			}
		}
		return cfg.ConnectorAgentID, cfg.ConnectorHostname, s.hub.IsConnected(cfg.ConnectorAgentID), nil
	}
	// Auto-select online DC first, then any DC, then online domain-joined host
	for _, c := range cfg.Candidates {
		if c.IsDomainController && s.hub.IsConnected(c.AgentID) {
			return c.AgentID, c.Hostname, true, nil
		}
	}
	for _, c := range cfg.Candidates {
		if c.IsDomainController {
			return c.AgentID, c.Hostname, false, nil
		}
	}
	for _, c := range cfg.Candidates {
		if c.DomainJoined && s.hub.IsConnected(c.AgentID) {
			return c.AgentID, c.Hostname, true, nil
		}
	}
	return "", "", false, fmt.Errorf("no Active Directory Domain Controller or domain-joined Windows connector agent is available in organization %q", cfg.OrgName)
}

func (s *Server) handleDiscoverTenantAD(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("id")
	cfg, err := s.store.GetTenantADConfig(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "organization not found")
		return
	}
	connID, connHost, _, err := s.resolveADConnector(cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	scriptBody := ad.BuildDiscoverADScript()
	sp := protocol.ScriptJobPayload{
		Name:           "Tenant Active Directory Discovery",
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
		TimeoutSeconds: 60,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", scriptBody),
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
		OrgID:   orgID,
		AgentID: connID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("AD Discovery (%s via %s)", cfg.OrgName, connHost),
		Payload: raw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.SetADDiscoveryJob(r.Context(), orgID, connID, j.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dispatched, _ := s.hub.DispatchJob(r.Context(), &j)
	s.store.WriteAudit(r.Context(), orgID, s.actorFromReq(r), "jit_ad.discovery_started", "tenant_ad_config", orgID, map[string]any{
		"connector_agent_id": connID,
		"job_id":             j.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":        j,
		"dispatched": dispatched,
	})
}

func (s *Server) handleListJITADSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.store.ListJITADSessions(r.Context(), q.Get("org_id"), q.Get("status"), 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type createJITADReq struct {
	OrgID                string   `json:"org_id"`
	RolePreset           string   `json:"role_preset"`
	Groups               []string `json:"groups"`
	TargetAgentIDs       []string `json:"target_agent_ids"`
	TargetWorkstations   []string `json:"target_workstations"`
	RestrictWorkstations *bool    `json:"restrict_workstations"`
	TTLMinutes           int      `json:"ttl_minutes"`
	ExpiryAction         string   `json:"expiry_action"`
	Reason               string   `json:"reason"`
}

func (s *Server) dispatchJITADProvisionJob(
	r *http.Request,
	sess *db.JITADSession,
	cfg *db.TenantADConfig,
) (*db.Job, string, error) {
	password, err := ad.GenerateComplexPassword(20)
	if err != nil {
		return nil, "", err
	}
	var logonWS []string
	if sess.RestrictWorkstations {
		logonWS = sess.TargetWorkstations
	}
	scriptBody, err := ad.BuildProvisionJITUserScript(ad.ProvisionSpec{
		SAMAccountName:    sess.SAMAccountName,
		UserPrincipalName: sess.UserPrincipalName,
		DisplayName:       fmt.Sprintf("RMM JIT (%s)", sess.RequesterActor),
		Description:       fmt.Sprintf("RMM JIT by %s | %s | Expires %s", sess.RequesterActor, sess.Reason, sess.ExpiresAt.UTC().Format(time.RFC3339)),
		DomainDN:          cfg.DomainDN,
		OUDN:              sess.OUDN,
		Groups:            sess.Groups,
		ExpiresAtUTC:      sess.ExpiresAt,
		LogonWorkstations: logonWS,
	})
	if err != nil {
		return nil, "", err
	}

	sp := protocol.ScriptJobPayload{
		Name:           fmt.Sprintf("JIT AD Provision (%s)", sess.SAMAccountName),
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
		Env:            map[string]string{"RMM_JIT_PASS": password},
		TimeoutSeconds: 60,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", scriptBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindScript,
		IssuedAt: time.Now().UTC(),
		Script:   &sp,
	}
	raw, _ := json.Marshal(disp)
	// Strip ephemeral password from stored job payload in PostgreSQL!
	safeDisp := disp
	safeScript := sp
	safeScript.Env = map[string]string{"RMM_JIT_PASS": "***REDACTED***"}
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   sess.OrgID,
		AgentID: sess.ConnectorAgentID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("JIT AD Provision: %s (%s)", sess.SAMAccountName, strings.Join(sess.Groups, ", ")),
		Payload: safeRaw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		return nil, "", err
	}
	// Save ephemeral password in Valkey ONLY (expires with session TTL + 5m grace)
	if s.vk != nil {
		ttl := time.Until(sess.ExpiresAt) + 5*time.Minute
		if ttl < 10*time.Minute {
			ttl = 10 * time.Minute
		}
		_ = s.vk.SaveJITPassword(r.Context(), sess.ID, password, ttl)
	}
	// Dispatch with real in-memory Env payload (containing RMM_JIT_PASS) without persisting password to PostgreSQL
	dispatchJob := j
	dispatchJob.Payload = raw
	_, _ = s.hub.DispatchJob(r.Context(), &dispatchJob)
	return &j, password, nil
}

func (s *Server) handleCreateJITADSession(w http.ResponseWriter, r *http.Request) {
	var req createJITADReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.OrgID) == "" {
		req.OrgID = s.defaultOrg
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeErr(w, http.StatusBadRequest, "reason / ticket reference is required for JIT AD access")
		return
	}

	cfg, err := s.store.GetTenantADConfig(r.Context(), req.OrgID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "organization not found")
		return
	}
	if !cfg.Enabled {
		writeErr(w, http.StatusForbidden, "Active Directory JIT provisioning is disabled for this organization")
		return
	}
	connID, _, _, err := s.resolveADConnector(cfg)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error()+" — Active Directory is required for AD JIT users (local endpoint user management is a separate feature)")
		return
	}

	// Resolve groups from preset + explicit list
	groups := append([]string{}, req.Groups...)
	if req.RolePreset != "" {
		for _, p := range ad.BuiltinRolePresets() {
			if p.ID == req.RolePreset {
				groups = append(p.Groups, groups...)
				break
			}
		}
	}
	if len(groups) == 0 {
		writeErr(w, http.StatusBadRequest, "select a Windows Server Role preset or at least one Active Directory security group")
		return
	}

	ttlMin := req.TTLMinutes
	if ttlMin <= 0 {
		ttlMin = cfg.DefaultTTLMinutes
	}
	if ttlMin < 5 {
		ttlMin = 5
	}
	if ttlMin > cfg.MaxTTLMinutes {
		ttlMin = cfg.MaxTTLMinutes
	}

	expiryAction := strings.ToLower(strings.TrimSpace(req.ExpiryAction))
	if expiryAction != "disable" && expiryAction != "delete" {
		expiryAction = cfg.ExpiryAction
	}

	restrictWS := cfg.RestrictWorkstations
	if req.RestrictWorkstations != nil {
		restrictWS = *req.RestrictWorkstations
	}

	// Resolve target server hostnames from target_agent_ids
	workstations := append([]string{}, req.TargetWorkstations...)
	for _, aid := range req.TargetAgentIDs {
		if ag, err := s.store.GetAgent(r.Context(), aid); err == nil && ag != nil && ag.OrgID == cfg.OrgID {
			workstations = append(workstations, ag.Hostname)
		}
	}

	sam, err := ad.GenerateSAMAccountName(cfg.AccountPrefix)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	upn := sam
	if cfg.DomainName != "" {
		upn = sam + "@" + cfg.DomainName
	}

	isTier0 := ad.IsTier0Groups(groups)
	needsApproval := isTier0 && cfg.RequireTier0Approval

	sessCtx := sessionFromCtx(r.Context())
	requesterID := ""
	if sessCtx != nil {
		requesterID = sessCtx.UserID
	}
	requesterActor := s.actorFromReq(r)
	expiresAt := time.Now().UTC().Add(time.Duration(ttlMin) * time.Minute)

	newSess := &db.JITADSession{
		ID:                   uuid.NewString(),
		OrgID:                cfg.OrgID,
		ConnectorAgentID:     connID,
		RequesterID:          requesterID,
		RequesterActor:       requesterActor,
		Reason:               strings.TrimSpace(req.Reason),
		SAMAccountName:       sam,
		UserPrincipalName:    upn,
		DomainName:           cfg.DomainName,
		OUDN:                 cfg.JITOUDN,
		RolePreset:           req.RolePreset,
		Groups:               groups,
		IsTier0:              isTier0,
		TargetAgentIDs:       req.TargetAgentIDs,
		TargetWorkstations:   workstations,
		RestrictWorkstations: restrictWS,
		ExpiryAction:         expiryAction,
		Status:               "provisioning",
		TTLMinutes:           ttlMin,
		ExpiresAt:            expiresAt,
	}

	if needsApproval {
		newSess.Status = "pending_approval"
		created, err := s.store.CreateJITADSession(r.Context(), newSess)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.store.WriteAudit(r.Context(), cfg.OrgID, requesterActor, "jit_ad.approval_requested", "jit_ad_session", created.ID, map[string]any{
			"sam":    created.SAMAccountName,
			"groups": created.Groups,
			"reason": created.Reason,
			"tier0":  true,
		})
		writeJSON(w, http.StatusAccepted, map[string]any{
			"approval_required": true,
			"session":           created,
		})
		return
	}

	// Validate script generation before creating session row
	job, _, err := s.dispatchJITADProvisionJob(r, newSess, cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	newSess.ProvisionJobID = job.ID
	created, err := s.store.CreateJITADSession(r.Context(), newSess)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), cfg.OrgID, requesterActor, "jit_ad.requested", "jit_ad_session", created.ID, map[string]any{
		"sam":       created.SAMAccountName,
		"groups":    created.Groups,
		"ttl_min":   created.TTLMinutes,
		"reason":    created.Reason,
		"job_id":    job.ID,
		"connector": connID,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"session": created,
		"job":     job,
	})
}

func (s *Server) handleApproveJITADSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetJITADSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JIT AD session not found")
		return
	}
	if sess.Status != "pending_approval" {
		writeErr(w, http.StatusConflict, "session is already "+sess.Status)
		return
	}

	authSess := sessionFromCtx(r.Context())
	approverID := ""
	if authSess != nil {
		approverID = authSess.UserID
	}
	approverActor := s.actorFromReq(r)
	if (sess.RequesterID != "" && approverID != "" && sess.RequesterID == approverID) ||
		strings.EqualFold(strings.TrimSpace(sess.RequesterActor), strings.TrimSpace(approverActor)) {
		writeErr(w, http.StatusForbidden, "two-person Tier-0 approval required: requester cannot approve their own JIT AD request")
		return
	}

	cfg, err := s.store.GetTenantADConfig(r.Context(), sess.OrgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Reset expiry window from approval time
	sess.ExpiresAt = time.Now().UTC().Add(time.Duration(sess.TTLMinutes) * time.Minute)
	job, _, err := s.dispatchJITADProvisionJob(r, sess, cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.store.MarkJITADSessionProvisioning(r.Context(), sess.ID, approverID, approverActor, job.ID, sess.ExpiresAt)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), sess.OrgID, approverActor, "jit_ad.approved", "jit_ad_session", sess.ID, map[string]any{
		"requester": sess.RequesterActor,
		"sam":       sess.SAMAccountName,
		"groups":    sess.Groups,
		"job_id":    job.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"session": updated,
		"job":     job,
	})
}

func (s *Server) handleRejectJITADSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	authSess := sessionFromCtx(r.Context())
	approverID := ""
	if authSess != nil {
		approverID = authSess.UserID
	}
	approverActor := s.actorFromReq(r)
	updated, err := s.store.RejectJITADSession(r.Context(), id, approverID, approverActor, body.Note)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), updated.OrgID, approverActor, "jit_ad.rejected", "jit_ad_session", updated.ID, map[string]any{
		"requester": updated.RequesterActor,
		"sam":       updated.SAMAccountName,
		"note":      body.Note,
	})
	writeJSON(w, http.StatusOK, map[string]any{"session": updated})
}

func (s *Server) handleRevealJITADPassword(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetJITADSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JIT AD session not found")
		return
	}
	if sess.Status != "active" && sess.Status != "provisioning" {
		writeErr(w, http.StatusGone, "session is no longer active")
		return
	}
	pw, err := s.vk.GetJITPassword(r.Context(), sess.ID)
	if err != nil || pw == "" {
		writeErr(w, http.StatusGone, "ephemeral password has already expired or been burned")
		return
	}
	s.store.WriteAudit(r.Context(), sess.OrgID, s.actorFromReq(r), "jit_ad.password_revealed", "jit_ad_session", sess.ID, map[string]any{
		"sam": sess.SAMAccountName,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"sam_account_name":    sess.SAMAccountName,
		"user_principal_name": sess.UserPrincipalName,
		"domain_name":         sess.DomainName,
		"password":            pw,
		"expires_at":          sess.ExpiresAt,
	})
}

func (s *Server) handleBurnJITADPassword(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetJITADSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JIT AD session not found")
		return
	}
	if s.vk != nil {
		_ = s.vk.BurnJITPassword(r.Context(), sess.ID)
	}
	s.store.WriteAudit(r.Context(), sess.OrgID, s.actorFromReq(r), "jit_ad.password_burned", "jit_ad_session", sess.ID, map[string]any{
		"sam": sess.SAMAccountName,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"burned": true})
}

func (s *Server) handleExtendJITADSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		AddMinutes int `json:"add_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.AddMinutes <= 0 {
		req.AddMinutes = 30
	}
	sess, err := s.store.GetJITADSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JIT AD session not found")
		return
	}
	if sess.Status != "active" {
		writeErr(w, http.StatusConflict, "only active sessions can be extended")
		return
	}
	cfg, _ := s.store.GetTenantADConfig(r.Context(), sess.OrgID)
	maxTTL := 480
	if cfg != nil && cfg.MaxTTLMinutes > 0 {
		maxTTL = cfg.MaxTTLMinutes
	}
	if sess.TTLMinutes+req.AddMinutes > maxTTL {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("extension exceeds tenant max TTL (%d minutes)", maxTTL))
		return
	}
	newExp := sess.ExpiresAt.Add(time.Duration(req.AddMinutes) * time.Minute)
	scriptBody, err := ad.BuildExtendJITUserScript(ad.ExtendSpec{
		SAMAccountName:    sess.SAMAccountName,
		DistinguishedName: sess.ADDistinguishedName,
		NewExpiresAtUTC:   newExp,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sp := protocol.ScriptJobPayload{
		Name:           fmt.Sprintf("JIT AD Extend (%s +%dm)", sess.SAMAccountName, req.AddMinutes),
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
		TimeoutSeconds: 45,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", scriptBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{JobID: jobID, Kind: protocol.JobKindScript, IssuedAt: time.Now().UTC(), Script: &sp}
	raw, _ := json.Marshal(disp)
	j := db.Job{
		ID:      jobID,
		OrgID:   sess.OrgID,
		AgentID: sess.ConnectorAgentID,
		Kind:    string(protocol.JobKindScript),
		Summary: sp.Name,
		Payload: raw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.hub.DispatchJob(r.Context(), &j)
	updated, err := s.store.UpdateJITADSessionExpiry(r.Context(), sess.ID, newExp, req.AddMinutes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), sess.OrgID, s.actorFromReq(r), "jit_ad.extended", "jit_ad_session", sess.ID, map[string]any{
		"sam":            sess.SAMAccountName,
		"add_minutes":    req.AddMinutes,
		"new_expires_at": newExp,
	})
	writeJSON(w, http.StatusOK, map[string]any{"session": updated, "job": j})
}

func (s *Server) handleRevokeJITADSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetJITADSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JIT AD session not found")
		return
	}
	if sess.Status != "active" && sess.Status != "provisioning" {
		writeErr(w, http.StatusConflict, "session cannot be revoked in status "+sess.Status)
		return
	}
	actor := s.actorFromReq(r)
	job, err := s.hub.DispatchJITADRevoke(r.Context(), sess, actor)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.store.GetJITADSession(r.Context(), sess.ID)
	s.store.WriteAudit(r.Context(), sess.OrgID, actor, "jit_ad.revoke_requested", "jit_ad_session", sess.ID, map[string]any{
		"sam":           sess.SAMAccountName,
		"expiry_action": sess.ExpiryAction,
		"job_id":        job.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{"session": updated, "job": job})
}
