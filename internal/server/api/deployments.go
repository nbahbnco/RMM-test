package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/ivan/rmm/internal/server/catalog"
	"github.com/ivan/rmm/internal/server/db"
)

type assignDeploymentReq struct {
	AgentIDs     []string          `json:"agent_ids"`
	OrgIDs       []string          `json:"org_ids,omitempty"`
	GroupIDs     []string          `json:"group_ids,omitempty"`
	OrgGroupIDs  []string          `json:"org_group_ids,omitempty"`
	PackageID    string            `json:"package_id"`
	Params       map[string]string `json:"params,omitempty"`
	ForceInstall bool              `json:"force_install"`
	MaxAttempts  int               `json:"max_attempts,omitempty"`
}

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	deps, err := s.store.ListAgentDeployments(
		r.Context(),
		r.URL.Query().Get("agent_id"),
		r.URL.Query().Get("status"),
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if deps == nil {
		deps = []db.AgentDeployment{}
	}
	for i := range deps {
		deps[i].AgentOnline = s.hub.IsConnected(deps[i].AgentID)
	}
	writeJSON(w, http.StatusOK, deps)
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	dep, err := s.store.GetAgentDeployment(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	dep.AgentOnline = s.hub.IsConnected(dep.AgentID)
	writeJSON(w, http.StatusOK, dep)
}

// handleAssignDeployment marks one or more computers (directly or via organizations/groups/org-groups)
// to have an application deployed statefully. Online hosts reconcile immediately; offline hosts stay 'pending'
// and attempt installation upon connection, marking the deployment 'failed' after max_attempts (default 3) failed attempts.
func (s *Server) handleAssignDeployment(w http.ResponseWriter, r *http.Request) {
	var req assignDeploymentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.PackageID == "" {
		writeErr(w, http.StatusBadRequest, "package_id is required")
		return
	}
	if req.MaxAttempts <= 0 {
		req.MaxAttempts = db.DefaultMaxDeploymentAttempts
	}

	pkg, err := s.store.GetPackage(r.Context(), req.PackageID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "package not found")
		return
	}

	agents, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
		AgentIDs:    req.AgentIDs,
		OrgIDs:      req.OrgIDs,
		GroupIDs:    req.GroupIDs,
		OrgGroupIDs: req.OrgGroupIDs,
	}, false)
	if err != nil {
		writeErr(w, statusCode, err.Error())
		return
	}

	resolvedSnapshots := make([]map[string]string, 0, len(agents))
	for i := range agents {
		ag := &agents[i]
		_, resolvedMap, err := catalog.ResolveArgs(pkg.SilentArgs, pkg.Parameters, req.Params, catalog.DeviceContext{
			ID:        ag.ID,
			OrgID:     ag.OrgID,
			OrgName:   ag.OrgName,
			Hostname:  ag.Hostname,
			OS:        ag.OS,
			Arch:      ag.Arch,
			Groups:    ag.GroupSlugsCSV(),
			OrgGroups: ag.OrgGroupSlugsCSV(),
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		resolvedSnapshots = append(resolvedSnapshots, resolvedMap)
	}

	createdDeps := make([]db.AgentDeployment, 0, len(agents))
	createdJobs := make([]db.Job, 0, len(agents))

	for idx := range agents {
		ag := &agents[idx]
		dep, err := s.store.UpsertAgentDeployment(
			r.Context(),
			ag.OrgID,
			ag.ID,
			pkg.ID,
			req.Params,
			req.ForceInstall,
			req.MaxAttempts,
		)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}

		s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "deployment.assign", "deployment", dep.ID, map[string]any{
			"agent_id":     ag.ID,
			"package_id":   pkg.ID,
			"name":         pkg.Name,
			"max_attempts": dep.MaxAttempts,
			"force":        req.ForceInstall,
			"params":       redactSensitiveParams(resolvedSnapshots[idx]),
		})

		job, _ := s.hub.ReconcileAgentDeployments(r.Context(), ag.ID)
		if job != nil {
			createdJobs = append(createdJobs, *job)
		}
		if refreshed, err := s.store.GetAgentDeployment(r.Context(), dep.ID); err == nil {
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

func (s *Server) handleRetryDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		ForceInstall bool `json:"force_install"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	dep, err := s.store.ResetAgentDeploymentForRetry(r.Context(), id, body.ForceInstall)
	if err != nil {
		writeErr(w, http.StatusConflict, "deployment not found or already in_progress")
		return
	}

	s.store.WriteAudit(r.Context(), dep.OrgID, "admin", "deployment.retry", "deployment", dep.ID, map[string]any{
		"agent_id":   dep.AgentID,
		"package_id": dep.PackageID,
	})

	job, _ := s.hub.ReconcileAgentDeployments(r.Context(), dep.AgentID)
	if refreshed, err := s.store.GetAgentDeployment(r.Context(), dep.ID); err == nil {
		dep = refreshed
	}
	dep.AgentOnline = s.hub.IsConnected(dep.AgentID)

	writeJSON(w, http.StatusOK, map[string]any{
		"deployment": dep,
		"job":        job,
	})
}

func (s *Server) handleDeleteDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteAgentDeployment(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	if deleted.ActiveJobID != "" {
		_ = s.hub.CancelJob(r.Context(), deleted.AgentID, deleted.ActiveJobID)
	}
	s.store.WriteAudit(r.Context(), deleted.OrgID, "admin", "deployment.delete", "deployment", deleted.ID, map[string]any{
		"agent_id":   deleted.AgentID,
		"package_id": deleted.PackageID,
	})
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}
