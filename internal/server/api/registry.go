package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ivan/rmm/internal/server/admx"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/protocol"
)

var slugSanitizer = regexp.MustCompile(`[^a-z0-9-]+`)

func normalizeADMXSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ".admx")
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	s = slugSanitizer.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func (s *Server) loadCustomADMXSources(ctx context.Context) ([]admx.CustomTemplateSource, error) {
	rows, err := s.store.ListCustomADMXTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]admx.CustomTemplateSource, 0, len(rows))
	for _, r := range rows {
		out = append(out, admx.CustomTemplateSource{
			Slug:      r.Slug,
			Name:      r.Name,
			Vendor:    r.Vendor,
			ADMXXML:   r.ADMXXML,
			ADMLXML:   r.ADMLXML,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

// handleListADMXPresets returns curated Microsoft Security Compliance Toolkit & hardening ADMX presets.
func (s *Server) handleListADMXPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, admx.BuiltinPresets())
}

// handleGetBaselineCatalog returns the guided Security Baselines role templates, protection pillars, and compatibility exceptions.
func (s *Server) handleGetBaselineCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, admx.GetBaselineCatalog())
}

// handleCompileBaseline compiles a guided BaselineConfig into ADMX selections, Win32 operations, and a .reg preview.
func (s *Server) handleCompileBaseline(w http.ResponseWriter, r *http.Request) {
	var cfg admx.BaselineConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}
	custom, err := s.loadCustomADMXSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := admx.CompileBaseline(cfg, custom)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleImportRegFile parses an uploaded or pasted Windows .reg file into validated RegistryOperations.
func (s *Server) handleImportRegFile(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("parse multipart form: %v", err))
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "file field is required")
			return
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, 2<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		raw = b
	} else {
		var body struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
			return
		}
		raw = []byte(body.Content)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		writeErr(w, http.StatusBadRequest, ".reg content is empty")
		return
	}
	ops, err := admx.ParseRegFile(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count":      len(ops),
		"operations": ops,
		"reg_file":   admx.RenderRegFile(ops),
	})
}

// handleListADMXTemplates returns all built-in OS/browser ADMX bundles plus custom uploaded ADMX templates.
func (s *Server) handleListADMXTemplates(w http.ResponseWriter, r *http.Request) {
	custom, err := s.loadCustomADMXSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	all, err := admx.LoadAll(custom)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	summaries := make([]admx.TemplateSummary, 0, len(all))
	for _, td := range all {
		summaries = append(summaries, td.TemplateSummary)
	}
	writeJSON(w, http.StatusOK, summaries)
}

// handleGetADMXTemplate returns the full parsed categories, policies, and input schemas for a single ADMX template.
func (s *Server) handleGetADMXTemplate(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	custom, err := s.loadCustomADMXSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	td, found, err := admx.ResolveOne(slug, custom)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("ADMX template %q not found", slug))
		return
	}
	writeJSON(w, http.StatusOK, td)
}

// handleSaveADMXTemplate imports or updates a custom vendor .admx + .adml XML template bundle.
func (s *Server) handleSaveADMXTemplate(w http.ResponseWriter, r *http.Request) {
	var (
		slug    string
		name    string
		vendor  string
		admxXML string
		admlXML string
	)

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("parse multipart form: %v", err))
			return
		}
		slug = r.FormValue("slug")
		name = strings.TrimSpace(r.FormValue("name"))
		vendor = strings.TrimSpace(r.FormValue("vendor"))
		admxXML = r.FormValue("admx_xml")
		admlXML = r.FormValue("adml_xml")

		if f, hdr, err := r.FormFile("admx_file"); err == nil {
			defer func() { _ = f.Close() }()
			b, rerr := io.ReadAll(io.LimitReader(f, 8<<20))
			if rerr != nil {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("read admx_file: %v", rerr))
				return
			}
			admxXML = string(b)
			if slug == "" && hdr != nil {
				slug = strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename))
			}
		}
		if f, _, err := r.FormFile("adml_file"); err == nil {
			defer func() { _ = f.Close() }()
			b, rerr := io.ReadAll(io.LimitReader(f, 8<<20))
			if rerr != nil {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("read adml_file: %v", rerr))
				return
			}
			admlXML = string(b)
		}
	} else {
		var body struct {
			Slug    string `json:"slug"`
			Name    string `json:"name"`
			Vendor  string `json:"vendor"`
			ADMXXML string `json:"admx_xml"`
			ADMLXML string `json:"adml_xml"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
			return
		}
		slug = body.Slug
		name = strings.TrimSpace(body.Name)
		vendor = strings.TrimSpace(body.Vendor)
		admxXML = body.ADMXXML
		admlXML = body.ADMLXML
	}

	slug = normalizeADMXSlug(slug)
	if slug == "" && name != "" {
		slug = normalizeADMXSlug(name)
	}
	if slug == "" {
		writeErr(w, http.StatusBadRequest, "slug or name is required")
		return
	}
	if admx.IsBuiltinSlug(slug) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("built-in ADMX template %q is read-only", slug))
		return
	}
	if strings.TrimSpace(admxXML) == "" {
		writeErr(w, http.StatusBadRequest, "admx_xml (.admx content) is required")
		return
	}

	parsed, err := admx.ParseBundle(slug, name, vendor, admxXML, admlXML, false, nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if name == "" {
		name = parsed.Name
	}

	saved, err := s.store.UpsertCustomADMXTemplate(r.Context(), s.defaultOrg, slug, name, vendor, admxXML, admlXML)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	t := saved.UpdatedAt
	parsed.UpdatedAt = &t

	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "admx.import", "admx_template", slug, map[string]any{
		"name":         parsed.Name,
		"vendor":       parsed.Vendor,
		"policy_count": parsed.PolicyCount,
	})

	writeJSON(w, http.StatusCreated, parsed)
}

func (s *Server) handleDeleteADMXTemplate(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	if admx.IsBuiltinSlug(slug) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("built-in ADMX template %q is read-only and cannot be deleted", slug))
		return
	}
	deleted, err := s.store.DeleteCustomADMXTemplate(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("custom ADMX template %q not found", slug))
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "admx.delete", "admx_template", slug, nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": slug})
}

type registryBundleReq struct {
	ID             string                       `json:"id,omitempty"`
	Module         string                       `json:"module,omitempty"` // baseline | admx | registry
	Name           string                       `json:"name,omitempty"`
	Description    string                       `json:"description,omitempty"`
	ConfigJSON     json.RawMessage              `json:"config_json,omitempty"`
	ADMXSelections []admx.PolicySelection       `json:"admx_selections"`
	CustomOps      []protocol.RegistryOperation `json:"custom_ops"`
}

// handlePreviewRegistry compiles ADMX policy selections + arbitrary registry keys into Win32 operations and a .reg export.
func (s *Server) handlePreviewRegistry(w http.ResponseWriter, r *http.Request) {
	var req registryBundleReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}
	custom, err := s.loadCustomADMXSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ops, err := admx.CompileBundle(req.ADMXSelections, req.CustomOps, custom)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if ops == nil {
		ops = []protocol.RegistryOperation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count":      len(ops),
		"operations": ops,
		"reg_file":   admx.RenderRegFile(ops),
	})
}

func (s *Server) handleListRegistryPolicies(w http.ResponseWriter, r *http.Request) {
	pols, err := s.store.ListRegistryPoliciesFiltered(r.Context(), r.URL.Query().Get("module"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pols == nil {
		pols = []db.RegistryPolicy{}
	}
	writeJSON(w, http.StatusOK, pols)
}

func (s *Server) handleGetRegistryPolicy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pol, err := s.store.GetRegistryPolicy(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "registry policy not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":   pol,
		"reg_file": admx.RenderRegFile(pol.CompiledOps),
	})
}

func (s *Server) handleSaveRegistryPolicy(w http.ResponseWriter, r *http.Request) {
	var req registryBundleReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "policy name is required")
		return
	}

	custom, err := s.loadCustomADMXSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	compiled, err := admx.CompileBundle(req.ADMXSelections, req.CustomOps, custom)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(compiled) == 0 {
		writeErr(w, http.StatusBadRequest, "configure at least one ADMX policy or custom registry operation before saving")
		return
	}

	mod := strings.TrimSpace(req.Module)
	if mod == "" {
		if len(req.ADMXSelections) == 0 && len(req.CustomOps) > 0 {
			mod = db.RegModuleRegistry
		} else {
			mod = db.RegModuleADMX
		}
	} else {
		mod = db.NormalizeRegistryModule(mod)
	}
	pol := &db.RegistryPolicy{
		ID:             strings.TrimSpace(req.ID),
		OrgID:          s.defaultOrg,
		Module:         mod,
		Name:           req.Name,
		Description:    strings.TrimSpace(req.Description),
		ConfigJSON:     req.ConfigJSON,
		ADMXSelections: req.ADMXSelections,
		CustomOps:      req.CustomOps,
		CompiledOps:    compiled,
	}
	if err := s.store.SaveRegistryPolicy(r.Context(), pol); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "registry.policy_save", "registry_policy", pol.ID, map[string]any{
		"name":             pol.Name,
		"admx_selections":  len(pol.ADMXSelections),
		"custom_ops":       len(pol.CustomOps),
		"compiled_ops_cnt": len(pol.CompiledOps),
	})

	writeJSON(w, http.StatusCreated, map[string]any{
		"policy":   pol,
		"reg_file": admx.RenderRegFile(pol.CompiledOps),
	})
}

func (s *Server) handleDeleteRegistryPolicy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteRegistryPolicy(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeErr(w, http.StatusNotFound, "registry policy not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "registry.policy_delete", "registry_policy", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleListRegistryDeployments(w http.ResponseWriter, r *http.Request) {
	deps, err := s.store.ListRegistryDeploymentsFiltered(
		r.Context(),
		r.URL.Query().Get("agent_id"),
		r.URL.Query().Get("status"),
		r.URL.Query().Get("module"),
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if deps == nil {
		deps = []db.RegistryDeployment{}
	}
	for i := range deps {
		deps[i].AgentOnline = s.hub.IsConnected(deps[i].AgentID)
	}
	writeJSON(w, http.StatusOK, deps)
}

type deployRegistryReq struct {
	AgentIDs       []string                     `json:"agent_ids"`
	OrgIDs         []string                     `json:"org_ids,omitempty"`
	GroupIDs       []string                     `json:"group_ids,omitempty"`
	OrgGroupIDs    []string                     `json:"org_group_ids,omitempty"`
	PolicyID       string                       `json:"policy_id,omitempty"`
	Module         string                       `json:"module,omitempty"` // baseline | admx | registry
	Label          string                       `json:"label,omitempty"`
	ADMXSelections []admx.PolicySelection       `json:"admx_selections,omitempty"`
	CustomOps      []protocol.RegistryOperation `json:"custom_ops,omitempty"`
	MaxAttempts    int                          `json:"max_attempts,omitempty"`
}

// handleDeployRegistry creates stateful ADMX / Registry deployments (3 attempts max, offline-queued) across Windows hosts.
func (s *Server) handleDeployRegistry(w http.ResponseWriter, r *http.Request) {
	var req deployRegistryReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}
	if req.MaxAttempts <= 0 {
		req.MaxAttempts = db.DefaultMaxRegAttempts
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

	var (
		compiledOps []protocol.RegistryOperation
		policyID    = strings.TrimSpace(req.PolicyID)
		label       = strings.TrimSpace(req.Label)
	)

	if policyID != "" && len(req.ADMXSelections) == 0 && len(req.CustomOps) == 0 {
		pol, err := s.store.GetRegistryPolicy(r.Context(), policyID)
		if err != nil {
			writeErr(w, http.StatusNotFound, fmt.Sprintf("saved registry policy %s not found", policyID))
			return
		}
		compiledOps = pol.CompiledOps
		if label == "" {
			label = pol.Name
		}
	} else {
		custom, err := s.loadCustomADMXSources(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		ops, err := admx.CompileBundle(req.ADMXSelections, req.CustomOps, custom)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		compiledOps = ops
	}

	if len(compiledOps) == 0 {
		writeErr(w, http.StatusBadRequest, "no compiled registry operations to publish (configure at least one ADMX policy or custom registry key)")
		return
	}

	if label == "" {
		hasWinBaseline := false
		for _, sel := range req.ADMXSelections {
			if sel.TemplateSlug == "windows-security-baseline" {
				hasWinBaseline = true
				break
			}
		}
		switch {
		case len(req.ADMXSelections) > 0 && len(req.CustomOps) > 0:
			label = fmt.Sprintf("ADMX (%d) + Custom Registry (%d)", len(req.ADMXSelections), len(req.CustomOps))
		case hasWinBaseline:
			label = fmt.Sprintf("Windows Security Baseline (%d policies)", len(req.ADMXSelections))
		case len(req.ADMXSelections) > 0:
			label = fmt.Sprintf("ADMX Policy Bundle (%d policies)", len(req.ADMXSelections))
		default:
			label = fmt.Sprintf("Custom Registry Publish (%d ops)", len(compiledOps))
		}
	}

	createdDeps := make([]db.RegistryDeployment, 0, len(agents))
	createdJobs := make([]db.Job, 0, len(agents))

	deployMod := strings.TrimSpace(req.Module)
	if deployMod == "" {
		switch {
		case len(req.ADMXSelections) == 0 && len(req.CustomOps) > 0:
			deployMod = db.RegModuleRegistry
		case strings.Contains(strings.ToLower(label), "baseline"):
			deployMod = db.RegModuleBaseline
		default:
			deployMod = db.RegModuleADMX
		}
	} else {
		deployMod = db.NormalizeRegistryModule(deployMod)
	}

	for _, ag := range agents {
		dep, err := s.store.CreateRegistryDeploymentWithModule(r.Context(), ag.OrgID, ag.ID, policyID, deployMod, label, compiledOps, req.MaxAttempts)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "registry.deploy_assign", "registry_deployment", dep.ID, map[string]any{
			"agent_id":     ag.ID,
			"policy_id":    policyID,
			"label":        label,
			"op_count":     len(compiledOps),
			"max_attempts": dep.MaxAttempts,
		})

		job, _ := s.hub.ReconcileAgentRegistryDeployments(r.Context(), ag.ID)
		if job != nil {
			createdJobs = append(createdJobs, *job)
		}
		if refreshed, err := s.store.GetRegistryDeployment(r.Context(), dep.ID); err == nil {
			dep = refreshed
		}
		dep.AgentOnline = s.hub.IsConnected(ag.ID)
		createdDeps = append(createdDeps, *dep)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"deployments": createdDeps,
		"jobs":        createdJobs,
		"operations":  compiledOps,
	})
}

func (s *Server) handleRetryRegistryDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dep, err := s.store.ResetRegistryDeploymentForRetry(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusConflict, "registry deployment not found or currently in_progress")
		return
	}
	s.store.WriteAudit(r.Context(), dep.OrgID, "admin", "registry.retry", "registry_deployment", dep.ID, map[string]any{
		"agent_id": dep.AgentID,
		"label":    dep.Label,
	})
	job, _ := s.hub.ReconcileAgentRegistryDeployments(r.Context(), dep.AgentID)
	if refreshed, err := s.store.GetRegistryDeployment(r.Context(), dep.ID); err == nil {
		dep = refreshed
	}
	dep.AgentOnline = s.hub.IsConnected(dep.AgentID)

	writeJSON(w, http.StatusOK, map[string]any{
		"deployment": dep,
		"job":        job,
	})
}

func (s *Server) handleDeleteRegistryDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteRegistryDeployment(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "registry deployment not found")
		return
	}
	if deleted.ActiveJobID != "" {
		_ = s.hub.CancelJob(r.Context(), deleted.AgentID, deleted.ActiveJobID)
	}
	s.store.WriteAudit(r.Context(), deleted.OrgID, "admin", "registry.delete", "registry_deployment", deleted.ID, map[string]any{
		"agent_id": deleted.AgentID,
		"label":    deleted.Label,
	})
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}
