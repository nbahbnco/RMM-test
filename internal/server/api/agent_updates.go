package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ivan/rmm/internal/server/agentbin"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/pki"
)

// BuiltinAgentReleaseView describes a server-bundled agent binary ready to deploy or download.
type BuiltinAgentReleaseView struct {
	ID          string `json:"id,omitempty"`
	Version     string `json:"version"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Filename    string `json:"filename"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	Source      string `json:"source"`
	Ready       bool   `json:"ready"`
	DownloadURL string `json:"download_url"`
}

// SyncBuiltinAgentReleases ensures every agent binary bundled into the server (or staged adjacent
// to it during development) is uploaded to artifact storage, signed with the control plane's
// Ed25519 key, and registered in agent_releases so operators can deploy the server's matching
// agent immediately without uploading arbitrary binaries.
func (s *Server) SyncBuiltinAgentReleases(ctx context.Context) error {
	bins := agentbin.List()
	if len(bins) == 0 {
		s.logger.Warn("no built-in agent binaries found; build with scripts/build-server.sh or Docker to bundle matching agents",
			"expected_version", agentbin.Version)
		return nil
	}

	var errs []error
	for _, bin := range bins {
		existing, err := s.store.GetAgentReleaseByTarget(ctx, bin.Version, bin.OS, bin.Arch)
		if err == nil && existing != nil && strings.EqualFold(existing.SHA256, bin.SHA256) {
			s.logger.Info("built-in agent binary already registered",
				"version", bin.Version, "os", bin.OS, "arch", bin.Arch, "source", bin.Source)
			continue
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			errs = append(errs, fmt.Errorf("lookup built-in release %s/%s: %w", bin.OS, bin.Arch, err))
			continue
		}

		s3Key := fmt.Sprintf("agent-releases/%s/%s/%s/%s", bin.OS, bin.Arch, bin.Version, bin.Filename)
		stats, err := s.s3.UploadArtifact(ctx, s3Key, "application/octet-stream", bytes.NewReader(bin.Data))
		if err != nil {
			errs = append(errs, fmt.Errorf("upload built-in release %s/%s: %w", bin.OS, bin.Arch, err))
			continue
		}

		sigHex := pki.SignAgentRelease(s.pki.ScriptPrivKey, bin.Version, bin.OS, bin.Arch, stats.SHA256)
		rel, err := s.store.UpsertAgentRelease(ctx, &db.AgentRelease{
			Version:      bin.Version,
			OS:           bin.OS,
			Arch:         bin.Arch,
			Filename:     bin.Filename,
			S3Key:        stats.S3Key,
			SHA256:       stats.SHA256,
			SizeBytes:    stats.SizeBytes,
			SignatureHex: sigHex,
			ReleaseNotes: fmt.Sprintf("Bundled server agent (v%s)", bin.Version),
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("register built-in release %s/%s: %w", bin.OS, bin.Arch, err))
			continue
		}

		s.logger.Info("registered built-in server agent binary",
			"id", rel.ID, "version", rel.Version, "os", rel.OS, "arch", rel.Arch,
			"size_bytes", rel.SizeBytes, "source", bin.Source)
	}
	return errors.Join(errs...)
}

func (s *Server) enrollBaseURL() string {
	u := strings.TrimSpace(s.agentWSURL)
	if u == "" {
		return ""
	}
	u = strings.TrimSuffix(u, "/agent/ws")
	if strings.HasPrefix(u, "wss://") {
		return "https://" + strings.TrimPrefix(u, "wss://")
	}
	if strings.HasPrefix(u, "ws://") {
		return "http://" + strings.TrimPrefix(u, "ws://")
	}
	return strings.TrimRight(u, "/")
}

func (s *Server) handleGetBuiltinAgentReleases(w http.ResponseWriter, r *http.Request) {
	bins := agentbin.List()
	releases := make([]BuiltinAgentReleaseView, 0, len(bins))
	for _, bin := range bins {
		view := BuiltinAgentReleaseView{
			Version:     bin.Version,
			OS:          bin.OS,
			Arch:        bin.Arch,
			Filename:    bin.Filename,
			SHA256:      bin.SHA256,
			SizeBytes:   bin.SizeBytes,
			Source:      bin.Source,
			DownloadURL: agentbin.DownloadPath(bin.OS, bin.Arch),
		}
		if existing, err := s.store.GetAgentReleaseByTarget(r.Context(), bin.Version, bin.OS, bin.Arch); err == nil && existing != nil {
			view.ID = existing.ID
			view.Ready = true
		}
		releases = append(releases, view)
	}

	resp := map[string]any{
		"server_version": agentbin.Version,
		"enroll_url":     s.enrollBaseURL(),
		"available":      len(releases) > 0,
		"releases":       releases,
	}
	if msi, ok := agentbin.GetAgentMSI(); ok {
		resp["msi"] = BuiltinAgentReleaseView{
			Version:     msi.Version,
			OS:          msi.OS,
			Arch:        msi.Arch,
			Filename:    msi.Filename,
			SHA256:      msi.SHA256,
			SizeBytes:   msi.SizeBytes,
			Source:      msi.Source,
			DownloadURL: agentbin.AgentMSIDownloadPath(),
			Ready:       true,
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDownloadAgentMSI(w http.ResponseWriter, r *http.Request) {
	msi, ok := agentbin.GetAgentMSI()
	if !ok {
		writeErr(w, http.StatusNotFound, "WiX Windows agent MSI is not staged in this server build (run scripts/build-msi.sh)")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", msi.Filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", msi.SizeBytes))
	w.Header().Set("X-RMM-Agent-Version", msi.Version)
	w.Header().Set("X-RMM-Agent-SHA256", msi.SHA256)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(msi.Data)
}

func (s *Server) handleDownloadBuiltinAgentBinary(w http.ResponseWriter, r *http.Request) {
	osName := strings.ToLower(strings.TrimSpace(r.PathValue("os")))
	arch := strings.ToLower(strings.TrimSpace(r.PathValue("arch")))
	bin, ok := agentbin.Get(osName, arch)
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("no built-in agent binary available for %s/%s", osName, arch))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", bin.Filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", bin.SizeBytes))
	w.Header().Set("X-RMM-Agent-Version", bin.Version)
	w.Header().Set("X-RMM-Agent-SHA256", bin.SHA256)
	_, _ = w.Write(bin.Data)
}

func (s *Server) handleListAgentUpdateDeployments(w http.ResponseWriter, r *http.Request) {
	agentID := strings.TrimSpace(r.URL.Query().Get("agent_id"))
	list, err := s.store.ListAgentUpdateDeployments(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range list {
		list[i].AgentOnline = s.hub.IsConnected(list[i].AgentID)
	}
	writeJSON(w, http.StatusOK, list)
}

// handleDeployAgentUpdate rolls out the server's bundled matching agent to targeted
// endpoints (or all outdated endpoints when only_outdated is set with no explicit targets).
func (s *Server) handleDeployAgentUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OnlyOutdated bool     `json:"only_outdated"`
		AgentIDs     []string `json:"agent_ids"`
		OrgIDs       []string `json:"org_ids"`
		GroupIDs     []string `json:"group_ids"`
		OrgGroupIDs  []string `json:"org_group_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	_ = s.SyncBuiltinAgentReleases(r.Context())
	builtinByTarget := make(map[string]*db.AgentRelease)
	for _, bin := range agentbin.List() {
		if rel, err := s.store.GetAgentReleaseByTarget(r.Context(), bin.Version, bin.OS, bin.Arch); err == nil && rel != nil {
			builtinByTarget[strings.ToLower(bin.OS)+"/"+strings.ToLower(bin.Arch)] = rel
		}
	}
	if len(builtinByTarget) == 0 {
		writeErr(w, http.StatusServiceUnavailable, "no built-in agent binary is bundled with this server build")
		return
	}

	hasExplicitTargets := len(req.AgentIDs) > 0 || len(req.OrgIDs) > 0 || len(req.GroupIDs) > 0 || len(req.OrgGroupIDs) > 0
	var agents []db.Agent
	if !hasExplicitTargets && req.OnlyOutdated {
		list, err := s.store.ListAgents(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		agents = list
	} else {
		resolved, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
			AgentIDs:    req.AgentIDs,
			OrgIDs:      req.OrgIDs,
			GroupIDs:    req.GroupIDs,
			OrgGroupIDs: req.OrgGroupIDs,
		}, false)
		if err != nil {
			writeErr(w, statusCode, err.Error())
			return
		}
		agents = resolved
	}

	deps := make([]*db.AgentUpdateDeployment, 0, len(agents))
	var skipped []string
	var lastRel *db.AgentRelease
	for _, ag := range agents {
		rel := builtinByTarget[strings.ToLower(ag.OS)+"/"+strings.ToLower(ag.Arch)]
		if rel == nil {
			skipped = append(skipped, fmt.Sprintf("%s (no built-in %s/%s binary)", ag.Hostname, ag.OS, ag.Arch))
			continue
		}
		compat := agentbin.CheckCompatibility(ag.AgentVersion)
		if req.OnlyOutdated && compat == agentbin.CompatMatch {
			skipped = append(skipped, fmt.Sprintf("%s (already up to date)", ag.Hostname))
			continue
		}

		lastRel = rel
		dep, err := s.store.UpsertAgentUpdateDeployment(r.Context(), ag.OrgID, ag.ID, rel.ID, rel.Version, ag.AgentVersion)
		if err != nil {
			continue
		}
		dep.AgentOnline = s.hub.IsConnected(ag.ID)
		if dep.AgentOnline {
			if j, err := s.hub.ReconcileAgentUpdates(r.Context(), ag.ID); err == nil && j != nil {
				if refreshed, err := s.store.GetAgentUpdateDeployment(r.Context(), dep.ID); err == nil {
					refreshed.AgentOnline = true
					dep = refreshed
				}
			}
		}
		deps = append(deps, dep)
	}

	auditTargetID := "builtin-" + agentbin.Version
	if lastRel != nil {
		auditTargetID = lastRel.ID
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "agent_update.deploy", "agent_release", auditTargetID, map[string]any{
		"target_version": agentbin.Version,
		"targeted_count": len(deps),
		"only_outdated":  req.OnlyOutdated,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"release":     lastRel,
		"version":     agentbin.Version,
		"deployments": deps,
		"skipped":     skipped,
	})
}

func (s *Server) handleRetryAgentUpdateDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dep, err := s.store.RetryAgentUpdateDeployment(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent update deployment not found")
		return
	}
	if s.hub.IsConnected(dep.AgentID) {
		_, _ = s.hub.ReconcileAgentUpdates(r.Context(), dep.AgentID)
		if refreshed, err := s.store.GetAgentUpdateDeployment(r.Context(), dep.ID); err == nil {
			dep = refreshed
		}
	}
	dep.AgentOnline = s.hub.IsConnected(dep.AgentID)
	writeJSON(w, http.StatusOK, dep)
}

func (s *Server) handleDeleteAgentUpdateDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteAgentUpdateDeployment(r.Context(), id); err != nil {
		writeErr(w, http.StatusNotFound, "agent update deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}
