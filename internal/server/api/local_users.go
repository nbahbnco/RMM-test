package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/localusers"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

func (s *Server) handleLocalUsersOverview(w http.ResponseWriter, r *http.Request) {
	orgFilter := r.URL.Query().Get("org_id")
	if orgFilter != "" && !reqCanAccessOrg(r, orgFilter) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	rows, err := s.store.ListLocalUsersOverview(r.Context(), orgFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.LocalUsersOverviewRow, 0, len(rows))
	for _, row := range rows {
		if reqCanAccessOrg(r, row.OrgID) {
			scoped = append(scoped, row)
		}
	}
	rows = scoped
	var scanned, lapsActive, lapsDue, totalAdmins int
	now := time.Now().UTC()
	for i := range rows {
		rows[i].Online = s.hub.IsConnected(rows[i].AgentID)
		if rows[i].ScanStatus == "ready" {
			scanned++
		}
		totalAdmins += rows[i].AdminCount
		if rows[i].LAPSStatus == "active" && rows[i].LAPSHasPassword {
			lapsActive++
			if rows[i].LAPSExpiresAt != nil && rows[i].LAPSExpiresAt.Before(now) {
				lapsDue++
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_hosts":       len(rows),
		"scanned_hosts":     scanned,
		"laps_active_hosts": lapsActive,
		"laps_due_hosts":    lapsDue,
		"total_admins":      totalAdmins,
		"endpoints":         rows,
	})
}

func (s *Server) handleGetAgentLocalUsers(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	snap, err := s.store.GetLocalUserSnapshot(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, snap.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	snap.Online = s.hub.IsConnected(agentID)
	laps, _ := s.store.GetAgentLocalLAPS(r.Context(), agentID)
	if laps != nil {
		laps.Online = snap.Online
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshot": snap,
		"laps":     laps,
	})
}

func (s *Server) handleScanAgentLocalUsers(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !strings.EqualFold(ag.OS, "windows") {
		writeErr(w, http.StatusBadRequest, "local Windows user enumeration is supported on Windows endpoints only")
		return
	}
	scriptBody := localusers.BuildScanLocalUsersScript()
	sp := protocol.ScriptJobPayload{
		Name:           "Scan Local Users & Groups",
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
		OrgID:   ag.OrgID,
		AgentID: ag.ID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("Local Users & Groups Scan (%s)", ag.Hostname),
		Payload: raw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.SetLocalUserScanJob(r.Context(), ag.ID, ag.OrgID, j.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dispatched, _ := s.hub.DispatchJob(r.Context(), &j)
	s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "local_users.scan_started", "agent", ag.ID, map[string]any{
		"job_id": j.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":        j,
		"dispatched": dispatched,
	})
}

type createLocalUserReq struct {
	Username             string   `json:"username"`
	FullName             string   `json:"full_name"`
	Description          string   `json:"description"`
	Password             string   `json:"password"`
	PasswordNeverExpires bool     `json:"password_never_expires"`
	Groups               []string `json:"groups"`
}

func (s *Server) handleCreateAgentLocalUser(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !s.hub.IsConnected(ag.ID) {
		writeErr(w, http.StatusConflict, "agent must be online to create a local user (ephemeral password is never persisted in PostgreSQL)")
		return
	}
	var req createLocalUserReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pw := strings.TrimSpace(req.Password)
	generated := false
	if pw == "" {
		pw, err = localusers.GeneratePassword(20)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		generated = true
	}
	scriptBody, err := localusers.BuildCreateLocalUserScript(localusers.CreateUserSpec{
		Username:             req.Username,
		FullName:             req.FullName,
		Description:          req.Description,
		PasswordNeverExpires: req.PasswordNeverExpires,
		Groups:               req.Groups,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	sp := protocol.ScriptJobPayload{
		Name:           fmt.Sprintf("Create Local User (%s)", req.Username),
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
		Env:            map[string]string{"RMM_LOCAL_PASS": pw},
		TimeoutSeconds: 60,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", scriptBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{JobID: jobID, Kind: protocol.JobKindScript, IssuedAt: time.Now().UTC(), Script: &sp}
	raw, _ := json.Marshal(disp)

	safeDisp := disp
	safeScript := sp
	safeScript.Env = map[string]string{"RMM_LOCAL_PASS": "***REDACTED***"}
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   ag.OrgID,
		AgentID: ag.ID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("Create Local User: %s on %s", req.Username, ag.Hostname),
		Payload: safeRaw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.vk != nil {
		_ = s.vk.SaveEphemeralSecret(r.Context(), "local_user", j.ID, pw, 10*time.Minute)
	}
	dispatchJob := j
	dispatchJob.Payload = raw
	dispatched, _ := s.hub.DispatchJob(r.Context(), &dispatchJob)

	s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "local_users.create", "agent", ag.ID, map[string]any{
		"username": req.Username,
		"groups":   req.Groups,
		"job_id":   j.ID,
	})
	resp := map[string]any{
		"job":                j,
		"dispatched":         dispatched,
		"username":           req.Username,
		"generated_password": generated,
	}
	if generated {
		resp["ephemeral_password"] = pw
	}
	writeJSON(w, http.StatusAccepted, resp)
}

type localUserActionReq struct {
	Username string `json:"username"`
	Action   string `json:"action"` // enable | disable | unlock | reset_password | delete | add_group | remove_group
	Group    string `json:"group,omitempty"`
	Password string `json:"password,omitempty"`
}

func (s *Server) handleAgentLocalUserAction(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	var req localUserActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	scriptBody, err := localusers.BuildManageLocalUserScript(localusers.ManageUserSpec{
		Username: req.Username,
		Action:   action,
		Group:    req.Group,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	var pw string
	var generated bool
	env := map[string]string{}
	safeEnv := map[string]string{}
	if action == "reset_password" {
		if !s.hub.IsConnected(ag.ID) {
			writeErr(w, http.StatusConflict, "agent must be online to reset password (ephemeral password is never persisted in PostgreSQL)")
			return
		}
		pw = strings.TrimSpace(req.Password)
		if pw == "" {
			pw, err = localusers.GeneratePassword(20)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			generated = true
		}
		env["RMM_LOCAL_PASS"] = pw
		safeEnv["RMM_LOCAL_PASS"] = "***REDACTED***"
	}

	sp := protocol.ScriptJobPayload{
		Name:           fmt.Sprintf("Local User %s (%s)", action, req.Username),
		Shell:          "powershell",
		RunAs:          "system",
		Body:           scriptBody,
		Env:            env,
		TimeoutSeconds: 60,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", scriptBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{JobID: jobID, Kind: protocol.JobKindScript, IssuedAt: time.Now().UTC(), Script: &sp}
	raw, _ := json.Marshal(disp)

	safeDisp := disp
	safeScript := sp
	safeScript.Env = safeEnv
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   ag.OrgID,
		AgentID: ag.ID,
		Kind:    string(protocol.JobKindScript),
		Summary: fmt.Sprintf("Local User %s: %s (%s)", action, req.Username, ag.Hostname),
		Payload: safeRaw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if action == "reset_password" && s.vk != nil {
		_ = s.vk.SaveEphemeralSecret(r.Context(), "local_user", j.ID, pw, 10*time.Minute)
	}
	dispatchJob := j
	dispatchJob.Payload = raw
	dispatched, _ := s.hub.DispatchJob(r.Context(), &dispatchJob)

	s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "local_users."+action, "agent", ag.ID, map[string]any{
		"username": req.Username,
		"group":    req.Group,
		"job_id":   j.ID,
	})
	resp := map[string]any{
		"job":        j,
		"dispatched": dispatched,
		"action":     action,
		"username":   req.Username,
	}
	if generated {
		resp["ephemeral_password"] = pw
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (s *Server) handleListLocalLAPSPolicies(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListLocalLAPSPolicies(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpdateLocalLAPSPolicy(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("id")
	var req db.LocalLAPSPolicy
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.OrgID = orgID
	out, err := s.store.UpsertLocalLAPSPolicy(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), orgID, s.actorFromReq(r), "local_laps.policy_update", "organization", orgID, map[string]any{
		"enabled":          out.Enabled,
		"managed_username": out.ManagedUsername,
		"rotation_days":    out.RotationDays,
		"auto_rotate":      out.AutoRotate,
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetAgentLocalLAPS(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	st, err := s.store.GetAgentLocalLAPS(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, st.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	st.Online = s.hub.IsConnected(agentID)
	writeJSON(w, http.StatusOK, st)
}

type rotateLocalLAPSReq struct {
	ManagedUsername string `json:"managed_username,omitempty"`
	CreateIfMissing *bool  `json:"create_if_missing,omitempty"`
	PasswordLength  int    `json:"password_length,omitempty"`
}

func (s *Server) handleRotateAgentLocalLAPS(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, ag.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	if !strings.EqualFold(ag.OS, "windows") {
		writeErr(w, http.StatusBadRequest, "Local LAPS is supported on Windows endpoints only")
		return
	}
	var req rotateLocalLAPSReq
	_ = json.NewDecoder(r.Body).Decode(&req)

	pol, _ := s.store.GetLocalLAPSPolicy(r.Context(), ag.OrgID)
	username := strings.TrimSpace(req.ManagedUsername)
	createIfMissing := true
	pwLen := 20
	if pol != nil {
		if username == "" {
			username = pol.ManagedUsername
		}
		createIfMissing = pol.CreateIfMissing
		if pol.PasswordLength >= 14 {
			pwLen = pol.PasswordLength
		}
	}
	if req.CreateIfMissing != nil {
		createIfMissing = *req.CreateIfMissing
	}
	if req.PasswordLength >= 14 {
		pwLen = req.PasswordLength
	}
	if username == "" {
		username = "rmm-laps-admin"
	}

	j, dispatched, err := s.hub.DispatchLocalLAPSRotate(r.Context(), ag.ID, ag.OrgID, username, createIfMissing, pwLen, s.actorFromReq(r))
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "local_laps.rotate_started", "agent", ag.ID, map[string]any{
		"username": username,
		"job_id":   j.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":        j,
		"dispatched": dispatched,
		"username":   username,
	})
}

func (s *Server) handleRevealAgentLocalLAPS(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	st, err := s.store.GetAgentLocalLAPS(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, st.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	if !st.HasPassword || st.PasswordEnc == "" {
		writeErr(w, http.StatusNotFound, "no Local LAPS password has been rotated for this endpoint yet")
		return
	}
	aesKey := localusers.DeriveLAPSKey(s.pki.ScriptPrivKey)
	pw, err := localusers.OpenSecret(aesKey, st.PasswordEnc)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to decrypt stored Local LAPS credential")
		return
	}
	actor := s.actorFromReq(r)
	_ = s.store.RecordLocalLAPSReveal(r.Context(), agentID, actor)
	s.store.WriteAudit(r.Context(), st.OrgID, actor, "local_laps.password_revealed", "agent", agentID, map[string]any{
		"username": st.ManagedUsername,
		"hostname": st.Hostname,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":        st.AgentID,
		"hostname":        st.Hostname,
		"username":        st.ManagedUsername,
		"password":        pw,
		"last_rotated_at": st.LastRotatedAt,
		"expires_at":      st.ExpiresAt,
		"reveal_count":    st.RevealCount + 1,
	})
}
