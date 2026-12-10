package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/protocol"
)

type scanWinUpdatesReq struct {
	AgentIDs        []string `json:"agent_ids"`
	OrgIDs          []string `json:"org_ids,omitempty"`
	GroupIDs        []string `json:"group_ids,omitempty"`
	OrgGroupIDs     []string `json:"org_group_ids,omitempty"`
	IncludeOptional bool     `json:"include_optional,omitempty"`
	IncludeDrivers  bool     `json:"include_drivers,omitempty"`
}

type deployWinUpdatesReq struct {
	AgentIDs           []string `json:"agent_ids"`
	OrgIDs             []string `json:"org_ids,omitempty"`
	GroupIDs           []string `json:"group_ids,omitempty"`
	OrgGroupIDs        []string `json:"org_group_ids,omitempty"`
	Label              string   `json:"label,omitempty"`
	Categories         []string `json:"categories,omitempty"`
	Severities         []string `json:"severities,omitempty"`
	UpdateIDs          []string `json:"update_ids,omitempty"`
	KBIDs              []string `json:"kb_ids,omitempty"`
	ExcludeKBIDs       []string `json:"exclude_kb_ids,omitempty"`
	IncludeOptional    bool     `json:"include_optional,omitempty"`
	IncludeDrivers     bool     `json:"include_drivers,omitempty"`
	AutoReboot         bool     `json:"auto_reboot,omitempty"`
	RebootDelaySeconds int      `json:"reboot_delay_seconds,omitempty"`
	TimeoutSeconds     int      `json:"timeout_seconds,omitempty"`
	MaxAttempts        int      `json:"max_attempts,omitempty"`
}

// handleWindowsUpdatesOverview returns fleet-wide Windows Update compliance counts and per-endpoint summaries.
func (s *Server) handleWindowsUpdatesOverview(w http.ResponseWriter, r *http.Request) {
	endpoints, err := s.store.ListWindowsUpdateFleetSummary(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if endpoints == nil {
		endpoints = []db.AgentUpdateState{}
	}

	var (
		onlineHosts          int
		scannedHosts         int
		compliantHosts       int
		securityPendingHosts int
		updatesAvailHosts    int
		rebootPendingHosts   int
		totalPendingUpdates  int
		totalSecurityUpdates int
	)

	for i := range endpoints {
		online := s.hub.IsConnected(endpoints[i].AgentID)
		endpoints[i].AgentOnline = online
		if online {
			onlineHosts++
		}
		if endpoints[i].HasScanned {
			scannedHosts++
		}
		switch endpoints[i].ComplianceStatus {
		case "compliant":
			compliantHosts++
		case "security_pending":
			securityPendingHosts++
		case "updates_available":
			updatesAvailHosts++
		}
		if endpoints[i].RebootPending {
			rebootPendingHosts++
		}
		totalPendingUpdates += endpoints[i].PendingCount
		totalSecurityUpdates += endpoints[i].SecurityCount
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_windows_hosts":     len(endpoints),
		"online_hosts":            onlineHosts,
		"scanned_hosts":           scannedHosts,
		"compliant_hosts":         compliantHosts,
		"security_pending_hosts":  securityPendingHosts,
		"updates_available_hosts": updatesAvailHosts,
		"reboot_pending_hosts":    rebootPendingHosts,
		"total_pending_updates":   totalPendingUpdates,
		"total_security_updates":  totalSecurityUpdates,
		"endpoints":               endpoints,
	})
}

// handleAgentWindowsUpdates returns detailed pending updates, WUA history, and update deployments for a single endpoint.
func (s *Server) handleAgentWindowsUpdates(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	st, err := s.store.GetAgentUpdateState(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	st.AgentOnline = s.hub.IsConnected(agentID)

	deps, err := s.store.ListWinUpdateDeployments(r.Context(), agentID, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if deps == nil {
		deps = []db.WinUpdateDeployment{}
	}
	for i := range deps {
		deps[i].AgentOnline = st.AgentOnline
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"state":       st,
		"deployments": deps,
	})
}

// handleScanWindowsUpdates dispatches on-demand WUA catalog scan jobs to one or more Windows endpoints.
func (s *Server) handleScanWindowsUpdates(w http.ResponseWriter, r *http.Request) {
	var req scanWinUpdatesReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	agents, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
		AgentIDs:    req.AgentIDs,
		OrgIDs:      req.OrgIDs,
		GroupIDs:    req.GroupIDs,
		OrgGroupIDs: req.OrgGroupIDs,
	}, true)
	if err != nil {
		writeErr(w, statusCode, err.Error())
		return
	}

	createdJobs := make([]db.Job, 0, len(agents))
	for _, ag := range agents {
		jobID := uuid.NewString()
		wu := protocol.WinUpdateJobPayload{
			Action:          "scan",
			IncludeOptional: req.IncludeOptional,
			IncludeDrivers:  req.IncludeDrivers,
			TimeoutSeconds:  300,
		}
		disp := protocol.JobDispatch{
			JobID:     jobID,
			Kind:      protocol.JobKindWinUpdate,
			IssuedAt:  time.Now().UTC(),
			WinUpdate: &wu,
		}
		raw, _ := json.Marshal(disp)
		summary := "Windows Update: Scan Pending Catalog"
		if req.IncludeDrivers || req.IncludeOptional {
			summary = "Windows Update: Full Catalog Scan (Software + Drivers)"
		}

		j := db.Job{
			ID:      jobID,
			OrgID:   ag.OrgID,
			AgentID: ag.ID,
			Kind:    string(protocol.JobKindWinUpdate),
			Summary: summary,
			Payload: raw,
		}
		if err := s.store.CreateJob(r.Context(), &j); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = s.hub.DispatchJob(r.Context(), &j)
		s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "winupdate.scan", "agent", ag.ID, map[string]any{
			"job_id":          j.ID,
			"include_drivers": req.IncludeDrivers,
		})
		createdJobs = append(createdJobs, j)
	}

	writeJSON(w, http.StatusCreated, map[string]any{"jobs": createdJobs})
}

func (s *Server) handleListWinUpdateDeployments(w http.ResponseWriter, r *http.Request) {
	deps, err := s.store.ListWinUpdateDeployments(
		r.Context(),
		r.URL.Query().Get("agent_id"),
		r.URL.Query().Get("status"),
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if deps == nil {
		deps = []db.WinUpdateDeployment{}
	}
	for i := range deps {
		deps[i].AgentOnline = s.hub.IsConnected(deps[i].AgentID)
	}
	writeJSON(w, http.StatusOK, deps)
}

// handleDeployWindowsUpdates creates stateful Windows Update deployment assignments (max 3 attempts, offline-queued).
func (s *Server) handleDeployWindowsUpdates(w http.ResponseWriter, r *http.Request) {
	var req deployWinUpdatesReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.MaxAttempts <= 0 {
		req.MaxAttempts = db.DefaultMaxWUAttempts
	}
	if req.TimeoutSeconds <= 0 {
		req.TimeoutSeconds = 2700
	}

	agents, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
		AgentIDs:    req.AgentIDs,
		OrgIDs:      req.OrgIDs,
		GroupIDs:    req.GroupIDs,
		OrgGroupIDs: req.OrgGroupIDs,
	}, true)
	if err != nil {
		writeErr(w, statusCode, err.Error())
		return
	}

	spec := protocol.WinUpdateJobPayload{
		Action:             "install",
		IncludeOptional:    req.IncludeOptional,
		IncludeDrivers:     req.IncludeDrivers,
		Categories:         req.Categories,
		Severities:         req.Severities,
		UpdateIDs:          req.UpdateIDs,
		KBIDs:              req.KBIDs,
		ExcludeKBIDs:       req.ExcludeKBIDs,
		AutoReboot:         req.AutoReboot,
		RebootDelaySeconds: req.RebootDelaySeconds,
		TimeoutSeconds:     req.TimeoutSeconds,
	}

	label := strings.TrimSpace(req.Label)
	if label == "" {
		switch {
		case len(req.KBIDs) > 0:
			label = fmt.Sprintf("Selected KBs (%s)", strings.Join(req.KBIDs, ", "))
		case len(req.UpdateIDs) > 0:
			label = fmt.Sprintf("Selected Updates (%d)", len(req.UpdateIDs))
		case len(req.Categories) > 0:
			label = fmt.Sprintf("Categories: %s", strings.Join(req.Categories, ", "))
		default:
			label = "All Pending Software Updates"
		}
	}

	createdDeps := make([]db.WinUpdateDeployment, 0, len(agents))
	createdJobs := make([]db.Job, 0, len(agents))

	for _, ag := range agents {
		dep, err := s.store.CreateWinUpdateDeployment(r.Context(), ag.OrgID, ag.ID, label, spec, req.MaxAttempts)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "winupdate.deploy_assign", "winupdate_deployment", dep.ID, map[string]any{
			"agent_id":     ag.ID,
			"label":        label,
			"categories":   req.Categories,
			"kb_ids":       req.KBIDs,
			"update_ids":   len(req.UpdateIDs),
			"auto_reboot":  req.AutoReboot,
			"max_attempts": dep.MaxAttempts,
		})

		job, _ := s.hub.ReconcileAgentWinUpdates(r.Context(), ag.ID)
		if job != nil {
			createdJobs = append(createdJobs, *job)
		}
		if refreshed, err := s.store.GetWinUpdateDeployment(r.Context(), dep.ID); err == nil {
			dep = refreshed
		}
		dep.AgentOnline = s.hub.IsConnected(ag.ID)
		createdDeps = append(createdDeps, *dep)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"deployments": createdDeps,
		"jobs":        createdJobs,
	})
}

func (s *Server) handleRetryWinUpdateDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dep, err := s.store.ResetWinUpdateDeploymentForRetry(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusConflict, "windows update deployment not found or already in_progress")
		return
	}
	s.store.WriteAudit(r.Context(), dep.OrgID, "admin", "winupdate.retry", "winupdate_deployment", dep.ID, map[string]any{
		"agent_id": dep.AgentID,
		"label":    dep.Label,
	})
	job, _ := s.hub.ReconcileAgentWinUpdates(r.Context(), dep.AgentID)
	if refreshed, err := s.store.GetWinUpdateDeployment(r.Context(), dep.ID); err == nil {
		dep = refreshed
	}
	dep.AgentOnline = s.hub.IsConnected(dep.AgentID)

	writeJSON(w, http.StatusOK, map[string]any{
		"deployment": dep,
		"job":        job,
	})
}

func (s *Server) handleDeleteWinUpdateDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteWinUpdateDeployment(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "windows update deployment not found")
		return
	}
	if deleted.ActiveJobID != "" {
		_ = s.hub.CancelJob(r.Context(), deleted.AgentID, deleted.ActiveJobID)
	}
	s.store.WriteAudit(r.Context(), deleted.OrgID, "admin", "winupdate.delete", "winupdate_deployment", deleted.ID, map[string]any{
		"agent_id": deleted.AgentID,
		"label":    deleted.Label,
	})
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}
