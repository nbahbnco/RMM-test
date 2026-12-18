package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/server/ad"
	"github.com/ivan/rmm/internal/server/bitlocker"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
)

// ---------------------------------------------------------------------------
// shared helpers
// ---------------------------------------------------------------------------

// adConnectorForOrg resolves the online AD connector agent for an organization or writes a 4xx.
func (s *Server) adConnectorForOrg(w http.ResponseWriter, r *http.Request, orgID string) (*db.TenantADConfig, string, bool) {
	if strings.TrimSpace(orgID) == "" {
		writeErr(w, http.StatusBadRequest, "org_id is required")
		return nil, "", false
	}
	cfg, err := s.store.GetTenantADConfig(r.Context(), orgID)
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "no Active Directory configuration for this organization (run AD discovery first)")
		return nil, "", false
	}
	agentID, _, online, err := s.resolveADConnector(cfg)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return nil, "", false
	}
	if !online {
		writeErr(w, http.StatusConflict, "the AD connector agent is offline")
		return nil, "", false
	}
	return cfg, agentID, true
}

type adDispatch struct {
	OrgID       string
	ConnectorID string
	Name        string
	Summary     string
	Body        string
	Env         map[string]string
	Timeout     int
	AuditAction string
	AuditType   string
	AuditID     string
	AuditMeta   map[string]any
	Before      func(ctx context.Context, jobID string) error
	Extra       map[string]any // merged into the 202 response
}

// dispatchADJob signs and dispatches an AD script to the org connector and writes the 202 response.
func (s *Server) dispatchADJob(w http.ResponseWriter, r *http.Request, d adDispatch) {
	if d.Timeout <= 0 {
		d.Timeout = 180
	}
	j, dispatched, err := s.hub.DispatchSignedScript(r.Context(), hub.ScriptDispatchSpec{
		AgentID:        d.ConnectorID,
		OrgID:          d.OrgID,
		Name:           d.Name,
		Summary:        d.Summary,
		Body:           d.Body,
		Env:            d.Env,
		TimeoutSeconds: d.Timeout,
		Before:         d.Before,
	})
	if err != nil && j == nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	meta := map[string]any{}
	for k, v := range d.AuditMeta {
		meta[k] = v
	}
	meta["job_id"] = j.ID
	auditType := d.AuditType
	if auditType == "" {
		auditType = "organization"
	}
	auditID := d.AuditID
	if auditID == "" {
		auditID = d.OrgID
	}
	s.store.WriteAudit(r.Context(), d.OrgID, s.actorFromReq(r), d.AuditAction, auditType, auditID, meta)
	resp := map[string]any{"job": j, "dispatched": dispatched}
	for k, v := range d.Extra {
		resp[k] = v
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func decodeBody(r *http.Request, dst any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(dst)
}

// ---------------------------------------------------------------------------
// Endpoint BitLocker (per agent)
// ---------------------------------------------------------------------------

func (s *Server) handleBitLockerOverview(w http.ResponseWriter, r *http.Request) {
	orgFilter := r.URL.Query().Get("org_id")
	if orgFilter != "" && !reqCanAccessOrg(r, orgFilter) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	rows, err := s.store.ListBitLockerOverview(r.Context(), orgFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.AgentBitLockerState, 0, len(rows))
	for _, row := range rows {
		if reqCanAccessOrg(r, row.OrgID) {
			scoped = append(scoped, row)
		}
	}
	rows = scoped
	counts := map[string]int{}
	for i := range rows {
		rows[i].Online = s.hub.IsConnected(rows[i].AgentID)
		counts[rows[i].ComplianceState]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_hosts": len(rows),
		"by_state":    counts,
		"endpoints":   rows,
	})
}

func (s *Server) handleGetAgentBitLocker(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetAgentBitLockerState(r.Context(), r.PathValue("id"))
	if err != nil || st == nil {
		writeErr(w, http.StatusNotFound, "no BitLocker state for this agent")
		return
	}
	if !reqCanAccessOrg(r, st.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	st.Online = s.hub.IsConnected(st.AgentID)
	writeJSON(w, http.StatusOK, st)
}

// dispatchBitLockerJob runs a BitLocker script on a Windows agent and records state.
func (s *Server) dispatchBitLockerJob(w http.ResponseWriter, r *http.Request, action, name, body string) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !strings.EqualFold(ag.OS, "windows") {
		writeErr(w, http.StatusBadRequest, "BitLocker management is supported on Windows endpoints only")
		return
	}
	j, dispatched, err := s.hub.DispatchSignedScript(r.Context(), hub.ScriptDispatchSpec{
		AgentID:        ag.ID,
		OrgID:          ag.OrgID,
		Name:           name,
		Summary:        fmt.Sprintf("%s (%s)", name, ag.Hostname),
		Body:           body,
		TimeoutSeconds: 300,
		Before: func(ctx context.Context, jobID string) error {
			return s.store.SetAgentBitLockerJob(ctx, ag.ID, ag.OrgID, action, jobID)
		},
	})
	if err != nil && j == nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "bitlocker."+action+"_started", "agent", ag.ID, map[string]any{"job_id": j.ID})
	writeJSON(w, http.StatusAccepted, map[string]any{"job": j, "dispatched": dispatched})
}

func (s *Server) handleScanAgentBitLocker(w http.ResponseWriter, r *http.Request) {
	s.dispatchBitLockerJob(w, r, "scan", "BitLocker Scan", bitlocker.BuildScanBitLockerScript())
}

type bitlockerSetupReq struct {
	MountPoint         string `json:"mount_point"`
	ApplyFVEADPolicy   *bool  `json:"apply_fve_ad_policy"`
	EncryptionMethod   string `json:"encryption_method"`
	UsedSpaceOnly      bool   `json:"used_space_only"`
	RequireADBackup    bool   `json:"require_ad_backup"`
	BackupToADIfJoined *bool  `json:"backup_to_ad_if_joined"`
}

func (s *Server) handleSetupAgentBitLocker(w http.ResponseWriter, r *http.Request) {
	var req bitlockerSetupReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	tr := true
	if req.ApplyFVEADPolicy == nil {
		req.ApplyFVEADPolicy = &tr
	}
	if req.BackupToADIfJoined == nil {
		req.BackupToADIfJoined = &tr
	}
	body, err := bitlocker.BuildSetupBitLockerScript(bitlocker.SetupSpec{
		MountPoint:         req.MountPoint,
		ApplyFVEADPolicy:   *req.ApplyFVEADPolicy,
		EncryptionMethod:   req.EncryptionMethod,
		UsedSpaceOnly:      req.UsedSpaceOnly,
		RequireADBackup:    req.RequireADBackup,
		BackupToADIfJoined: *req.BackupToADIfJoined,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dispatchBitLockerJob(w, r, "setup", "BitLocker Setup", body)
}

type bitlockerVolumeReq struct {
	MountPoint string `json:"mount_point"`
	BackupToAD *bool  `json:"backup_to_ad"`
}

func (s *Server) handleBackupAgentBitLockerToAD(w http.ResponseWriter, r *http.Request) {
	var req bitlockerVolumeReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	body, err := bitlocker.BuildBackupBitLockerToADScript(req.MountPoint)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dispatchBitLockerJob(w, r, "backup", "BitLocker Backup Recovery Key to AD", body)
}

func (s *Server) handleRotateAgentBitLockerKey(w http.ResponseWriter, r *http.Request) {
	var req bitlockerVolumeReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	backup := true
	if req.BackupToAD != nil {
		backup = *req.BackupToAD
	}
	body, err := bitlocker.BuildRotateRecoveryKeyScript(req.MountPoint, backup)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dispatchBitLockerJob(w, r, "rotate", "BitLocker Rotate Recovery Key", body)
}

// ---------------------------------------------------------------------------
// AD directory
// ---------------------------------------------------------------------------

func (s *Server) handleGetADDirectory(w http.ResponseWriter, r *http.Request) {
	orgID := r.URL.Query().Get("org_id")
	if orgID == "" {
		writeErr(w, http.StatusBadRequest, "org_id is required")
		return
	}
	snap, err := s.store.GetADDirectorySnapshot(r.Context(), orgID)
	if err != nil || snap == nil {
		writeErr(w, http.StatusNotFound, "no AD directory snapshot yet; trigger a sync first")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

type orgReq struct {
	OrgID string `json:"org_id"`
}

func (s *Server) handleSyncADDirectory(w http.ResponseWriter, r *http.Request) {
	var req orgReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD Directory Sync", Summary: "AD directory sync",
		Body: ad.BuildSyncDirectoryScript(), Timeout: 300,
		AuditAction: "ad_mgmt.directory_sync_started",
		Before: func(ctx context.Context, jobID string) error {
			return s.store.SetADDirectorySyncJob(ctx, req.OrgID, jobID)
		},
	})
}

type baselineReq struct {
	OrgID      string              `json:"org_id"`
	Baseline   map[string][]string `json:"baseline"`
	UseCurrent bool                `json:"use_current"`
}

func (s *Server) handleSaveADPrivilegedBaseline(w http.ResponseWriter, r *http.Request) {
	var req baselineReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.OrgID == "" {
		writeErr(w, http.StatusBadRequest, "org_id is required")
		return
	}
	baseline := req.Baseline
	if req.UseCurrent {
		snap, err := s.store.GetADDirectorySnapshot(r.Context(), req.OrgID)
		if err != nil || snap == nil || snap.SyncedAt == nil {
			writeErr(w, http.StatusNotFound, "no AD directory snapshot yet; trigger a sync first")
			return
		}
		baseline = map[string][]string{}
		for _, d := range snap.PrivilegedDrift {
			baseline[d.GroupName] = d.CurrentMembers
		}
	}
	if len(baseline) == 0 {
		writeErr(w, http.StatusBadRequest, "baseline is empty")
		return
	}
	if err := s.store.SaveADPrivilegedBaseline(r.Context(), req.OrgID, baseline); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), req.OrgID, s.actorFromReq(r), "ad_mgmt.privileged_baseline_saved", "organization", req.OrgID, map[string]any{
		"groups": len(baseline), "from_current": req.UseCurrent,
	})
	writeJSON(w, http.StatusOK, map[string]any{"saved_groups": len(baseline)})
}

// ---------------------------------------------------------------------------
// AD object lifecycle
// ---------------------------------------------------------------------------

type adCreateUserReq struct {
	OrgID                 string   `json:"org_id"`
	SAMAccountName        string   `json:"sam_account_name"`
	UserPrincipalName     string   `json:"user_principal_name"`
	DisplayName           string   `json:"display_name"`
	Email                 string   `json:"email"`
	Department            string   `json:"department"`
	Title                 string   `json:"title"`
	OUDN                  string   `json:"ou_dn"`
	Groups                []string `json:"groups"`
	ChangePasswordAtLogon *bool    `json:"change_password_at_logon"`
	Password              string   `json:"password"`
}

func (s *Server) handleCreateADUser(w http.ResponseWriter, r *http.Request) {
	var req adCreateUserReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	chg := true
	if req.ChangePasswordAtLogon != nil {
		chg = *req.ChangePasswordAtLogon
	}
	body, err := ad.BuildCreateADUserScript(ad.CreateADUserSpec{
		SAMAccountName: req.SAMAccountName, UserPrincipalName: req.UserPrincipalName,
		DisplayName: req.DisplayName, Email: req.Email, Department: req.Department,
		Title: req.Title, OUDN: req.OUDN, Groups: req.Groups, ChangePasswordAtLogon: chg,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pw := req.Password
	generated := false
	if pw == "" {
		pw, err = ad.GenerateComplexPassword(20)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		generated = true
	}
	extra := map[string]any{"sam_account_name": req.SAMAccountName}
	if generated {
		extra["initial_password"] = pw // returned once, never stored
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD Create User", Summary: "AD create user " + req.SAMAccountName,
		Body: body, Env: map[string]string{"RMM_AD_PASS": pw},
		AuditAction: "ad_mgmt.user_create", AuditType: "ad_user", AuditID: req.SAMAccountName,
		AuditMeta: map[string]any{"sam_account_name": req.SAMAccountName, "ou_dn": req.OUDN, "groups": req.Groups},
		Extra:     extra,
	})
}

type adUserActionReq struct {
	OrgID                 string `json:"org_id"`
	SAMAccountName        string `json:"sam_account_name"`
	Action                string `json:"action"` // enable|disable|unlock|reset_password|move_ou|offboard
	TargetOUDN            string `json:"target_ou_dn"`
	ChangePasswordAtLogon *bool  `json:"change_password_at_logon"`
	Password              string `json:"password"`
}

func (s *Server) handleADUserAction(w http.ResponseWriter, r *http.Request) {
	var req adUserActionReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	chg := true
	if req.ChangePasswordAtLogon != nil {
		chg = *req.ChangePasswordAtLogon
	}
	body, err := ad.BuildManageADUserScript(ad.ManageADUserSpec{
		SAMAccountName: req.SAMAccountName, Action: req.Action,
		TargetOUDN: req.TargetOUDN, ChangePasswordAtLogon: chg,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var env map[string]string
	extra := map[string]any{}
	if req.Action == "reset_password" {
		pw := req.Password
		if pw == "" {
			if pw, err = ad.GenerateComplexPassword(20); err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			extra["new_password"] = pw // returned once, never stored
		}
		env = map[string]string{"RMM_AD_PASS": pw}
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD User " + req.Action, Summary: fmt.Sprintf("AD user %s: %s", req.Action, req.SAMAccountName),
		Body: body, Env: env,
		AuditAction: "ad_mgmt.user_" + req.Action, AuditType: "ad_user", AuditID: req.SAMAccountName,
		AuditMeta: map[string]any{"sam_account_name": req.SAMAccountName, "target_ou_dn": req.TargetOUDN},
		Extra:     extra,
	})
}

type adGroupMemberReq struct {
	OrgID     string `json:"org_id"`
	Group     string `json:"group"`
	MemberSAM string `json:"member_sam"`
	Action    string `json:"action"` // add | remove
}

func (s *Server) handleADGroupMember(w http.ResponseWriter, r *http.Request) {
	var req adGroupMemberReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	body, err := ad.BuildManageADGroupMemberScript(req.Group, req.MemberSAM, req.Action)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD Group Member " + req.Action, Summary: fmt.Sprintf("AD group %s: %s %s", req.Group, req.Action, req.MemberSAM),
		Body:        body,
		AuditAction: "ad_mgmt.group_member_" + req.Action, AuditType: "ad_group", AuditID: req.Group,
		AuditMeta: map[string]any{"group": req.Group, "member": req.MemberSAM},
	})
}

type adComputerActionReq struct {
	OrgID        string `json:"org_id"`
	ComputerName string `json:"computer_name"`
	Action       string `json:"action"`
	TargetOUDN   string `json:"target_ou_dn"`
}

func (s *Server) handleADComputerAction(w http.ResponseWriter, r *http.Request) {
	var req adComputerActionReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	body, err := ad.BuildManageADComputerScript(req.ComputerName, req.Action, req.TargetOUDN)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD Computer " + req.Action, Summary: fmt.Sprintf("AD computer %s: %s", req.Action, req.ComputerName),
		Body:        body,
		AuditAction: "ad_mgmt.computer_" + req.Action, AuditType: "ad_computer", AuditID: req.ComputerName,
		AuditMeta: map[string]any{"computer": req.ComputerName, "target_ou_dn": req.TargetOUDN},
	})
}

type adRestoreReq struct {
	OrgID      string `json:"org_id"`
	ObjectGUID string `json:"object_guid"`
}

func (s *Server) handleADRestoreObject(w http.ResponseWriter, r *http.Request) {
	var req adRestoreReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	body, err := ad.BuildRestoreADObjectScript(req.ObjectGUID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD Recycle Bin Restore", Summary: "AD restore object " + req.ObjectGUID,
		Body:        body,
		AuditAction: "ad_mgmt.object_restore", AuditType: "ad_object", AuditID: req.ObjectGUID,
	})
}

// ---------------------------------------------------------------------------
// GPO backups
// ---------------------------------------------------------------------------

func (s *Server) handleListADGPOBackups(w http.ResponseWriter, r *http.Request) {
	orgFilter := r.URL.Query().Get("org_id")
	if orgFilter != "" && !reqCanAccessOrg(r, orgFilter) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	list, err := s.store.ListADGPOBackups(r.Context(), orgFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.ADGPOBackup, 0, len(list))
	for _, b := range list {
		if reqCanAccessOrg(r, b.OrgID) {
			scoped = append(scoped, b)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": scoped})
}

type adGPOBackupReq struct {
	OrgID   string `json:"org_id"`
	GPOGUID string `json:"gpo_guid"`
	GPOName string `json:"gpo_name"`
}

func (s *Server) handleCreateADGPOBackup(w http.ResponseWriter, r *http.Request) {
	var req adGPOBackupReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := ad.ValidateGUID(req.GPOGUID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	guid := strings.Trim(strings.ToLower(req.GPOGUID), "{}")
	key := fmt.Sprintf("ad-gpo-backups/%s/%s-%d.zip", req.OrgID, guid, time.Now().UTC().Unix())
	putURL, err := s.s3.PresignPut(r.Context(), key, 45*time.Minute)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "presign failed: "+err.Error())
		return
	}
	body, err := ad.BuildBackupGPOScript(req.GPOGUID, putURL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := s.actorFromReq(r)
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD GPO Backup", Summary: "AD GPO backup " + guid,
		Body: body, Timeout: 300,
		AuditAction: "ad_mgmt.gpo_backup_started", AuditType: "ad_gpo", AuditID: guid,
		Before: func(ctx context.Context, jobID string) error {
			_, err := s.store.CreateADGPOBackup(ctx, db.ADGPOBackup{
				OrgID: req.OrgID, GPOGUID: guid, GPOName: req.GPOName, S3Key: key, BackedUpBy: actor, JobID: jobID,
			})
			return err
		},
	})
}

func (s *Server) handleDownloadADGPOBackup(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.GetADGPOBackup(r.Context(), r.PathValue("id"))
	if err != nil || b == nil {
		writeErr(w, http.StatusNotFound, "GPO backup not found")
		return
	}
	if !reqCanAccessOrg(r, b.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	if b.Status != "completed" {
		writeErr(w, http.StatusConflict, "GPO backup is not completed (status: "+b.Status+")")
		return
	}
	u, err := s.s3.PresignGet(r.Context(), b.S3Key, 10*time.Minute)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), b.OrgID, s.actorFromReq(r), "ad_mgmt.gpo_backup_download", "ad_gpo", b.GPOGUID, map[string]any{"backup_id": b.ID})
	writeJSON(w, http.StatusOK, map[string]any{"url": u, "expires_in_seconds": 600, "sha256": b.SHA256})
}

// ---------------------------------------------------------------------------
// AD BitLocker escrow
// ---------------------------------------------------------------------------

func (s *Server) handleListADBitLockerEscrow(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	orgFilter := q.Get("org_id")
	if orgFilter != "" && !reqCanAccessOrg(r, orgFilter) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	list, err := s.store.ListADBitLockerEscrow(r.Context(), orgFilter, q.Get("computer"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.ADBitLockerEscrowRecord, 0, len(list))
	for _, rec := range list {
		if reqCanAccessOrg(r, rec.OrgID) {
			scoped = append(scoped, rec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": scoped})
}

func (s *Server) handleSyncADBitLocker(w http.ResponseWriter, r *http.Request) {
	var req orgReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	cfg, connector, ok := s.adConnectorForOrg(w, r, req.OrgID)
	if !ok {
		return
	}
	s.dispatchADJob(w, r, adDispatch{
		OrgID: req.OrgID, ConnectorID: connector,
		Name: "AD BitLocker Metadata Sync", Summary: "AD BitLocker escrow metadata sync",
		Body: ad.BuildSyncADBitLockerMetadataScript(cfg.DomainDN), Timeout: 300,
		AuditAction: "ad_mgmt.bitlocker_sync_started",
		Before: func(ctx context.Context, jobID string) error {
			return s.store.SetADBitLockerSyncJob(ctx, req.OrgID, jobID)
		},
	})
}

type adBitLockerRevealReq struct {
	Reason string `json:"reason"`
}

// handleRevealADBitLockerKey dispatches a live fetch of the recovery password from AD DS.
// The secret lands in Valkey for a few minutes and is consumed once via the result endpoint.
func (s *Server) handleRevealADBitLockerKey(w http.ResponseWriter, r *http.Request) {
	var req adBitLockerRevealReq
	_ = decodeBody(r, &req)
	if len(strings.TrimSpace(req.Reason)) < 5 {
		writeErr(w, http.StatusBadRequest, "a justification (reason, min 5 chars) is required to reveal a recovery key")
		return
	}
	rec, err := s.store.GetADBitLockerEscrowByID(r.Context(), r.PathValue("id"))
	if err != nil || rec == nil {
		writeErr(w, http.StatusNotFound, "escrow record not found")
		return
	}
	if !reqCanAccessOrg(r, rec.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	cfg, connector, ok := s.adConnectorForOrg(w, r, rec.OrgID)
	if !ok {
		return
	}
	_ = cfg
	actor := s.actorFromReq(r)
	j, dispatched, err := s.hub.DispatchADBitLockerSecretFetch(r.Context(), connector, rec.OrgID, rec.ComputerDN, rec.ObjectGUID, rec.RecoveryKeyID, actor)
	if err != nil && j == nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), rec.OrgID, actor, "ad_mgmt.bitlocker_key_reveal_requested", "ad_computer", rec.ComputerName, map[string]any{
		"recovery_key_id": rec.RecoveryKeyID, "reason": req.Reason, "job_id": j.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": j.ID, "dispatched": dispatched,
		"poll":        "/api/v1/ad/bitlocker/reveal/" + j.ID,
		"ttl_seconds": int(hub.ADBitLockerVaultTTL.Seconds()),
	})
}

// handleADBitLockerRevealResult returns (and burns) the fetched recovery password.
func (s *Server) handleADBitLockerRevealResult(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("job_id")
	raw, err := s.vk.GetEphemeralSecret(r.Context(), hub.ADBitLockerVaultNS, jobID)
	if err != nil || raw == "" {
		job, jerr := s.store.GetJob(r.Context(), jobID)
		if jerr == nil && job != nil && (job.Status == "failed" || job.Status == "timed_out") {
			writeErr(w, http.StatusBadGateway, "AD fetch job "+job.Status)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "pending_or_expired"})
		return
	}
	_ = s.vk.BurnEphemeralSecret(r.Context(), hub.ADBitLockerVaultNS, jobID)
	var sec ad.ADBitLockerSecretOutput
	if json.Unmarshal([]byte(raw), &sec) != nil {
		writeErr(w, http.StatusInternalServerError, "corrupt vault entry")
		return
	}
	job, _ := s.store.GetJob(r.Context(), jobID)
	orgID := ""
	if job != nil {
		orgID = job.OrgID
	}
	s.store.WriteAudit(r.Context(), orgID, s.actorFromReq(r), "ad_mgmt.bitlocker_key_revealed", "ad_computer", sec.ComputerName, map[string]any{
		"recovery_key_id": sec.RecoveryKeyID, "job_id": jobID,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "ready",
		"computer_name":     sec.ComputerName,
		"recovery_key_id":   sec.RecoveryKeyID,
		"volume_guid":       sec.VolumeGUID,
		"recovery_password": sec.RecoveryPassword,
		"created_at_ad":     sec.CreatedAtAD,
	})
}
