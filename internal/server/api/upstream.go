package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/catalog"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/versionutil"
)

var unsafePathCharsRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizePathSegment(s string) string {
	clean := unsafePathCharsRe.ReplaceAllString(strings.TrimSpace(s), "_")
	clean = strings.Trim(clean, "._-")
	if clean == "" {
		return "latest"
	}
	return clean
}

func (s *Server) templateForPackage(ctx context.Context, pkg *db.Package, custom []catalog.CustomSource) (*catalog.Template, bool) {
	if pkg == nil {
		return nil, false
	}
	if pkg.TemplateSlug != "" {
		if tmpl, ok := catalog.ResolveOne(pkg.TemplateSlug, custom); ok {
			return tmpl, true
		}
	}
	// Synthesize an ad-hoc template for manually created packages that have source_url or winget_id
	if pkg.SourceURL == "" && pkg.WingetID == "" {
		return nil, false
	}
	synth := &catalog.Template{
		Slug:          "pkg-" + pkg.ID,
		Kind:          catalog.KindPackage,
		Name:          pkg.Name,
		Version:       pkg.Version,
		InstallerType: pkg.InstallerType,
		DownloadURL:   pkg.SourceURL,
		Filename:      pkg.Filename,
		WingetID:      pkg.WingetID,
	}
	synth.Upstream = catalog.InferUpstream(synth)
	return synth, synth.Upstream != nil
}

// GET /api/v1/templates/{slug}/upstream?version=<optional_pin>&refresh=true
func (s *Server) handleCheckTemplateUpstream(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpl, ok := catalog.ResolveOne(slug, custom)
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("template %q not found", slug))
		return
	}
	if tmpl.Kind != catalog.KindPackage {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("%q is a base installer profile, not a package template", tmpl.Slug))
		return
	}

	pinnedVer := strings.TrimSpace(r.URL.Query().Get("version"))
	refresh := r.URL.Query().Get("refresh") == "true" || r.URL.Query().Get("refresh") == "1"

	res, err := catalog.ResolveTemplateVersion(r.Context(), tmpl, pinnedVer, refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// POST /api/v1/templates/{slug}/instantiate
// Discovers and installs the live upstream version by default ("version_mode": "latest"),
// or resolves and pins an exact user-requested version ("version_mode": "pinned", "pinned_version": "X.Y.Z").
func (s *Server) handleInstantiateTemplate(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpl, ok := catalog.ResolveOne(slug, custom)
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("template %q not found", slug))
		return
	}
	if tmpl.Kind == catalog.KindInstaller {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("%q is a base installer profile; instantiate a package template that extends it", tmpl.Slug))
		return
	}

	pkg := db.Package{
		ID:               uuid.NewString(),
		OrgID:            s.defaultOrg,
		TemplateSlug:     tmpl.Slug,
		Name:             tmpl.Name,
		Version:          tmpl.Version,
		VersionMode:      "latest",
		InstallerType:    tmpl.InstallerType,
		Filename:         tmpl.Filename,
		WingetID:         tmpl.WingetID,
		SilentArgs:       tmpl.SilentArgs,
		SuccessExitCodes: tmpl.SuccessExitCodes,
		Parameters:       tmpl.Parameters,
		DetectionRule:    tmpl.DetectionRule,
		TimeoutSeconds:   tmpl.TimeoutSeconds,
	}

	var (
		versionMode       string
		pinnedVersion     string
		explicitVersion   string
		explicitSourceURL string
		defaults          map[string]string
		uploadedManually  bool
	)

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(256 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("parse multipart: %v", err))
			return
		}
		versionMode = strings.ToLower(strings.TrimSpace(r.FormValue("version_mode")))
		pinnedVersion = strings.TrimSpace(r.FormValue("pinned_version"))
		explicitVersion = strings.TrimSpace(r.FormValue("version"))
		explicitSourceURL = strings.TrimSpace(r.FormValue("source_url"))
		if rawDef := strings.TrimSpace(r.FormValue("defaults")); rawDef != "" {
			if err := json.Unmarshal([]byte(rawDef), &defaults); err != nil {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid defaults JSON: %v", err))
				return
			}
		}
		file, hdr, err := r.FormFile("file")
		if err == nil {
			defer func() { _ = file.Close() }()
			uploadedManually = true
			pkg.Filename = filepath.Base(hdr.Filename)
			verSeg := sanitizePathSegment(firstNonEmpty(pinnedVersion, explicitVersion, tmpl.Version, "manual"))
			s3Key := fmt.Sprintf("packages/%s/%s/%s", pkg.ID, verSeg, pkg.Filename)
			stats, upErr := s.s3.UploadArtifact(r.Context(), s3Key, hdr.Header.Get("Content-Type"), file)
			if upErr != nil {
				writeErr(w, http.StatusBadGateway, upErr.Error())
				return
			}
			pkg.S3Key = stats.S3Key
			pkg.SHA256 = stats.SHA256
			pkg.SizeBytes = stats.SizeBytes
		} else if !errors.Is(err, http.ErrMissingFile) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("read file field: %v", err))
			return
		}
	} else {
		var body struct {
			Defaults      map[string]string `json:"defaults"`
			SourceURL     string            `json:"source_url"`
			VersionMode   string            `json:"version_mode"`
			PinnedVersion string            `json:"pinned_version"`
			Version       string            `json:"version"`
		}
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
				return
			}
		}
		defaults = body.Defaults
		explicitSourceURL = strings.TrimSpace(body.SourceURL)
		versionMode = strings.ToLower(strings.TrimSpace(body.VersionMode))
		pinnedVersion = strings.TrimSpace(body.PinnedVersion)
		explicitVersion = strings.TrimSpace(body.Version)
	}

	// Normalize version_mode & pinned_version
	if pinnedVersion == "" && versionMode == "pinned" && explicitVersion != "" {
		pinnedVersion = explicitVersion
	}
	if versionMode == "" && pinnedVersion != "" && !strings.EqualFold(pinnedVersion, "latest") {
		versionMode = "pinned"
	}
	if versionMode == "" && !uploadedManually && explicitVersion != "" && !strings.EqualFold(explicitVersion, "latest") {
		versionMode = "pinned"
		pinnedVersion = explicitVersion
	}
	if versionMode != "pinned" {
		versionMode = "latest"
	}
	if versionMode == "pinned" && pinnedVersion == "" && explicitVersion == "" {
		writeErr(w, http.StatusBadRequest, "pinned_version is required when version_mode is 'pinned'")
		return
	}

	for i := range pkg.Parameters {
		if val, exists := defaults[pkg.Parameters[i].Key]; exists {
			pkg.Parameters[i].Default = val
		}
	}

	sourceURL := explicitSourceURL
	now := time.Now().UTC()

	if uploadedManually {
		pkg.VersionMode = versionMode
		if versionMode == "pinned" {
			cleanPin := versionutil.Clean(firstNonEmpty(pinnedVersion, explicitVersion))
			pkg.Version = cleanPin
			pkg.PinnedVersion = cleanPin
		} else if explicitVersion != "" {
			pkg.Version = versionutil.Clean(explicitVersion)
		}
		// Best-effort upstream latest check so update_available is populated even on manual uploads
		if latestRes, err := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", false); err == nil && !latestRes.UsedFallback && latestRes.Version != "" {
			pkg.UpstreamLatestVersion = latestRes.Version
			pkg.UpstreamCheckedAt = &latestRes.CheckedAt
			if pkg.Version == "" || strings.EqualFold(pkg.Version, "latest") {
				pkg.Version = latestRes.Version
			}
		}
	} else if versionMode == "pinned" {
		cleanPin := versionutil.Clean(pinnedVersion)
		if cleanPin == "" {
			cleanPin = pinnedVersion
		}
		pkg.VersionMode = "pinned"
		pkg.PinnedVersion = cleanPin
		pkg.Version = cleanPin

		if sourceURL == "" {
			pinRes, err := catalog.ResolveTemplateVersion(r.Context(), tmpl, cleanPin, false)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			sourceURL = pinRes.DownloadURL
			if pinRes.Filename != "" {
				pkg.Filename = pinRes.Filename
			}
			if pinRes.Version != "" {
				pkg.Version = pinRes.Version
				pkg.PinnedVersion = pinRes.Version
			}
		}
		// Also record current upstream latest version (non-fatal) so UI immediately knows if a newer upstream exists
		if latestRes, err := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", false); err == nil && !latestRes.UsedFallback && latestRes.Version != "" {
			pkg.UpstreamLatestVersion = latestRes.Version
			pkg.UpstreamCheckedAt = &latestRes.CheckedAt
		}
	} else {
		// Default mode: "latest" -> dynamically discover upstream version and URL!
		pkg.VersionMode = "latest"
		pkg.PinnedVersion = ""
		upRes, err := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", false)
		if err != nil {
			if sourceURL == "" {
				writeErr(w, http.StatusBadGateway, fmt.Sprintf("upstream discovery failed: %v", err))
				return
			}
		} else {
			if upRes.Version != "" {
				pkg.Version = upRes.Version
			}
			if !upRes.UsedFallback && upRes.Version != "" && !strings.EqualFold(upRes.Version, "latest") {
				pkg.UpstreamLatestVersion = upRes.Version
				pkg.UpstreamCheckedAt = &upRes.CheckedAt
			} else {
				pkg.UpstreamCheckedAt = &now
			}
			if sourceURL == "" {
				sourceURL = upRes.DownloadURL
			}
			if explicitSourceURL == "" && upRes.Filename != "" {
				pkg.Filename = upRes.Filename
			}
		}
	}

	if pkg.Version == "" {
		pkg.Version = "latest"
	}
	pkg.SourceURL = sourceURL

	if !uploadedManually && pkg.InstallerType != "winget" {
		if sourceURL == "" {
			writeErr(w, http.StatusBadRequest, "no upstream download URL resolved and no installer file uploaded")
			return
		}
		if pkg.Filename == "" || explicitSourceURL != "" {
			if u, err := url.Parse(sourceURL); err == nil && path.Base(u.Path) != "" && path.Base(u.Path) != "/" && strings.Contains(path.Base(u.Path), ".") {
				if unescaped, uErr := url.PathUnescape(path.Base(u.Path)); uErr == nil {
					pkg.Filename = filepath.Base(unescaped)
				} else {
					pkg.Filename = filepath.Base(path.Base(u.Path))
				}
			}
		}
		if pkg.Filename == "" {
			pkg.Filename = pkg.TemplateSlug + "." + pkg.InstallerType
		}
		s3Key := fmt.Sprintf("packages/%s/%s/%s", pkg.ID, sanitizePathSegment(pkg.Version), pkg.Filename)
		stats, err := s.fetchRemoteArtifactToS3(r.Context(), sourceURL, s3Key)
		if err != nil {
			writeErr(w, http.StatusBadGateway, fmt.Sprintf("auto-fetch vendor installer (%s): %v", sourceURL, err))
			return
		}
		pkg.S3Key = stats.S3Key
		pkg.SHA256 = stats.SHA256
		pkg.SizeBytes = stats.SizeBytes
	}

	if err := s.store.CreatePackage(r.Context(), &pkg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), pkg.OrgID, "admin", "template.instantiate", "package", pkg.ID, map[string]any{
		"template_slug":           pkg.TemplateSlug,
		"inheritance_chain":       tmpl.InheritanceChain,
		"name":                    pkg.Name,
		"version":                 pkg.Version,
		"version_mode":            pkg.VersionMode,
		"pinned_version":          pkg.PinnedVersion,
		"upstream_latest_version": pkg.UpstreamLatestVersion,
		"manual_override":         uploadedManually,
		"source_url":              sourceURL,
		"sha256":                  pkg.SHA256,
		"s3_key":                  pkg.S3Key,
	})
	s.logger.Info("instantiated YAML template package in SeaweedFS",
		"slug", pkg.TemplateSlug,
		"version", pkg.Version,
		"version_mode", pkg.VersionMode,
		"package_id", pkg.ID,
		"sha256", pkg.SHA256,
	)
	writeJSON(w, http.StatusCreated, pkg)
}

// GET /api/v1/packages/{id}/upstream?refresh=true
func (s *Server) handleCheckPackageUpstream(w http.ResponseWriter, r *http.Request) {
	pkg, err := s.store.GetPackage(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "package not found")
		return
	}
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpl, ok := s.templateForPackage(r.Context(), pkg, custom)
	if !ok {
		writeErr(w, http.StatusBadRequest, "package is not linked to a template or upstream source_url")
		return
	}

	refresh := r.URL.Query().Get("refresh") == "true" || r.URL.Query().Get("refresh") == "1"
	res, err := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if !res.UsedFallback && res.Version != "" && !strings.EqualFold(res.Version, "latest") {
		if updated, uErr := s.store.UpdatePackageUpstreamStatus(r.Context(), pkg.ID, res.Version); uErr == nil {
			pkg = updated
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"package":  pkg,
		"upstream": res,
	})
}

// POST /api/v1/packages/check-updates
func (s *Server) handleCheckAllPackageUpdates(w http.ResponseWriter, r *http.Request) {
	pkgs, err := s.store.ListPackages(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	type checkItem struct {
		PackageID       string                      `json:"package_id"`
		Name            string                      `json:"name"`
		CurrentVersion  string                      `json:"current_version"`
		VersionMode     string                      `json:"version_mode"`
		UpstreamVersion string                      `json:"upstream_version,omitempty"`
		UpdateAvailable bool                        `json:"update_available"`
		Warning         string                      `json:"warning,omitempty"`
		Error           string                      `json:"error,omitempty"`
		Upstream        *catalog.UpstreamResolution `json:"upstream,omitempty"`
	}

	results := make([]checkItem, len(pkgs))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup

	for idx := range pkgs {
		p := pkgs[idx]
		tmpl, ok := s.templateForPackage(r.Context(), &p, custom)
		if !ok {
			results[idx] = checkItem{
				PackageID:       p.ID,
				Name:            p.Name,
				CurrentVersion:  p.Version,
				VersionMode:     p.VersionMode,
				UpstreamVersion: p.UpstreamLatestVersion,
				UpdateAvailable: p.UpdateAvailable,
				Warning:         "manual package without template or source_url",
			}
			continue
		}

		wg.Add(1)
		go func(i int, pkgCopy db.Package, t *catalog.Template) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, rErr := catalog.ResolveTemplateVersion(r.Context(), t, "", true)
			if rErr != nil {
				results[i] = checkItem{
					PackageID:       pkgCopy.ID,
					Name:            pkgCopy.Name,
					CurrentVersion:  pkgCopy.Version,
					VersionMode:     pkgCopy.VersionMode,
					UpstreamVersion: pkgCopy.UpstreamLatestVersion,
					UpdateAvailable: pkgCopy.UpdateAvailable,
					Error:           rErr.Error(),
				}
				return
			}

			updated := &pkgCopy
			if !res.UsedFallback && res.Version != "" && !strings.EqualFold(res.Version, "latest") {
				if u, uErr := s.store.UpdatePackageUpstreamStatus(r.Context(), pkgCopy.ID, res.Version); uErr == nil {
					updated = u
				}
			}
			results[i] = checkItem{
				PackageID:       updated.ID,
				Name:            updated.Name,
				CurrentVersion:  updated.Version,
				VersionMode:     updated.VersionMode,
				UpstreamVersion: updated.UpstreamLatestVersion,
				UpdateAvailable: updated.UpdateAvailable,
				Warning:         res.Warning,
				Upstream:        res,
			}
		}(idx, p, tmpl)
	}
	wg.Wait()

	checkedCount := 0
	updatesCount := 0
	for _, it := range results {
		if it.Upstream != nil && it.Error == "" {
			checkedCount++
		}
		if it.UpdateAvailable {
			updatesCount++
		}
	}

	refreshedPkgs, _ := s.store.ListPackages(r.Context())
	if refreshedPkgs == nil {
		refreshedPkgs = []db.Package{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"checked_count":           checkedCount,
		"updates_available_count": updatesCount,
		"results":                 results,
		"packages":                refreshedPkgs,
	})
}

// POST /api/v1/packages/{id}/upgrade
// Upgrades or re-pins an existing catalog package (discovering upstream latest OR pinning a specific version,
// downloading the new artifact into SeaweedFS S3) and rolls out the upgrade statefully across existing
// deployed endpoints and/or newly selected endpoints, groups, organizations, or org-groups.
func (s *Server) handleUpgradePackage(w http.ResponseWriter, r *http.Request) {
	pkg, err := s.store.GetPackage(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "package not found")
		return
	}
	previousVersion := pkg.Version
	previousMode := pkg.VersionMode

	var (
		versionMode       string
		pinnedVersion     string
		explicitVersion   string
		explicitSourceURL string
		deployToExisting  = true
		forceInstall      bool
		maxAttempts       = db.DefaultMaxDeploymentAttempts
		agentIDs          []string
		orgIDs            []string
		groupIDs          []string
		orgGroupIDs       []string
		uploadedManually  bool
	)

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(256 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("parse multipart: %v", err))
			return
		}
		versionMode = strings.ToLower(strings.TrimSpace(r.FormValue("version_mode")))
		pinnedVersion = strings.TrimSpace(r.FormValue("pinned_version"))
		explicitVersion = strings.TrimSpace(r.FormValue("version"))
		explicitSourceURL = strings.TrimSpace(r.FormValue("source_url"))
		if v := strings.TrimSpace(r.FormValue("deploy_to_existing")); v != "" {
			deployToExisting = v != "false" && v != "0"
		}
		if v := strings.TrimSpace(r.FormValue("force_install")); v == "true" || v == "1" {
			forceInstall = true
		}
		if raw := strings.TrimSpace(r.FormValue("agent_ids")); raw != "" {
			_ = json.Unmarshal([]byte(raw), &agentIDs)
		}
		if raw := strings.TrimSpace(r.FormValue("org_ids")); raw != "" {
			_ = json.Unmarshal([]byte(raw), &orgIDs)
		}
		if raw := strings.TrimSpace(r.FormValue("group_ids")); raw != "" {
			_ = json.Unmarshal([]byte(raw), &groupIDs)
		}
		if raw := strings.TrimSpace(r.FormValue("org_group_ids")); raw != "" {
			_ = json.Unmarshal([]byte(raw), &orgGroupIDs)
		}

		file, hdr, fErr := r.FormFile("file")
		if fErr == nil {
			defer func() { _ = file.Close() }()
			uploadedManually = true
			pkg.Filename = filepath.Base(hdr.Filename)
			verSeg := sanitizePathSegment(firstNonEmpty(pinnedVersion, explicitVersion, "manual"))
			s3Key := fmt.Sprintf("packages/%s/%s/%s", pkg.ID, verSeg, pkg.Filename)
			stats, upErr := s.s3.UploadArtifact(r.Context(), s3Key, hdr.Header.Get("Content-Type"), file)
			if upErr != nil {
				writeErr(w, http.StatusBadGateway, upErr.Error())
				return
			}
			pkg.S3Key = stats.S3Key
			pkg.SHA256 = stats.SHA256
			pkg.SizeBytes = stats.SizeBytes
		} else if !errors.Is(fErr, http.ErrMissingFile) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("read file field: %v", fErr))
			return
		}
	} else {
		var body struct {
			VersionMode      string   `json:"version_mode"`
			PinnedVersion    string   `json:"pinned_version"`
			Version          string   `json:"version"`
			SourceURL        string   `json:"source_url"`
			DeployToExisting *bool    `json:"deploy_to_existing"`
			ForceInstall     bool     `json:"force_install"`
			MaxAttempts      int      `json:"max_attempts"`
			AgentIDs         []string `json:"agent_ids"`
			OrgIDs           []string `json:"org_ids"`
			GroupIDs         []string `json:"group_ids"`
			OrgGroupIDs      []string `json:"org_group_ids"`
		}
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
				return
			}
		}
		versionMode = strings.ToLower(strings.TrimSpace(body.VersionMode))
		pinnedVersion = strings.TrimSpace(body.PinnedVersion)
		explicitVersion = strings.TrimSpace(body.Version)
		explicitSourceURL = strings.TrimSpace(body.SourceURL)
		if body.DeployToExisting != nil {
			deployToExisting = *body.DeployToExisting
		}
		forceInstall = body.ForceInstall
		if body.MaxAttempts > 0 {
			maxAttempts = body.MaxAttempts
		}
		agentIDs = body.AgentIDs
		orgIDs = body.OrgIDs
		groupIDs = body.GroupIDs
		orgGroupIDs = body.OrgGroupIDs
	}

	if pinnedVersion == "" && versionMode == "pinned" && explicitVersion != "" {
		pinnedVersion = explicitVersion
	}
	if versionMode == "" && pinnedVersion != "" && !strings.EqualFold(pinnedVersion, "latest") {
		versionMode = "pinned"
	}
	if versionMode == "" && !uploadedManually && explicitVersion != "" && !strings.EqualFold(explicitVersion, "latest") {
		versionMode = "pinned"
		pinnedVersion = explicitVersion
	}
	if versionMode != "pinned" {
		versionMode = "latest"
	}
	if versionMode == "pinned" && pinnedVersion == "" && explicitVersion == "" {
		writeErr(w, http.StatusBadRequest, "pinned_version is required when version_mode is 'pinned'")
		return
	}

	// Resolve optional extra targets before mutating the package
	var extraAgents []db.Agent
	if len(agentIDs)+len(orgIDs)+len(groupIDs)+len(orgGroupIDs) > 0 {
		resolvedAgents, statusCode, tErr := s.resolveTargetAgents(r.Context(), db.TargetSelector{
			AgentIDs:    agentIDs,
			OrgIDs:      orgIDs,
			GroupIDs:    groupIDs,
			OrgGroupIDs: orgGroupIDs,
		}, false)
		if tErr != nil {
			writeErr(w, statusCode, tErr.Error())
			return
		}
		extraAgents = resolvedAgents
	}

	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpl, hasTemplate := s.templateForPackage(r.Context(), pkg, custom)

	newVersion := pkg.Version
	newSourceURL := explicitSourceURL

	if uploadedManually {
		targetVer := versionutil.Clean(firstNonEmpty(pinnedVersion, explicitVersion))
		if targetVer == "" {
			writeErr(w, http.StatusBadRequest, "version (or pinned_version) is required when uploading a manual upgrade installer")
			return
		}
		newVersion = targetVer
		pkg.VersionMode = versionMode
		if versionMode == "pinned" {
			pkg.PinnedVersion = targetVer
		} else {
			pkg.PinnedVersion = ""
		}
		if hasTemplate {
			if latestRes, lErr := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", false); lErr == nil && !latestRes.UsedFallback && latestRes.Version != "" {
				pkg.UpstreamLatestVersion = latestRes.Version
				pkg.UpstreamCheckedAt = &latestRes.CheckedAt
			}
		}
	} else if versionMode == "pinned" {
		cleanPin := versionutil.Clean(pinnedVersion)
		if cleanPin == "" {
			cleanPin = pinnedVersion
		}
		newVersion = cleanPin
		pkg.VersionMode = "pinned"
		pkg.PinnedVersion = cleanPin

		if newSourceURL == "" && pkg.InstallerType != "winget" {
			if !hasTemplate {
				if pkg.S3Key != "" && versionutil.Compare(cleanPin, previousVersion) == 0 {
					newSourceURL = pkg.SourceURL
				} else {
					writeErr(w, http.StatusBadRequest, "package has no linked template; supply source_url or upload an installer file to pin a different version")
					return
				}
			} else {
				pinRes, rErr := catalog.ResolveTemplateVersion(r.Context(), tmpl, cleanPin, true)
				if rErr != nil {
					writeErr(w, http.StatusBadRequest, rErr.Error())
					return
				}
				newSourceURL = pinRes.DownloadURL
				if pinRes.Filename != "" {
					pkg.Filename = pinRes.Filename
				}
				if pinRes.Version != "" {
					newVersion = pinRes.Version
					pkg.PinnedVersion = pinRes.Version
				}
			}
		}
		if hasTemplate {
			if latestRes, lErr := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", false); lErr == nil && !latestRes.UsedFallback && latestRes.Version != "" {
				pkg.UpstreamLatestVersion = latestRes.Version
				pkg.UpstreamCheckedAt = &latestRes.CheckedAt
			}
		}
	} else {
		// version_mode == "latest": discover live upstream version & download URL!
		pkg.VersionMode = "latest"
		pkg.PinnedVersion = ""
		if newSourceURL != "" {
			if explicitVersion != "" {
				newVersion = versionutil.Clean(explicitVersion)
			}
		} else {
			if !hasTemplate {
				writeErr(w, http.StatusBadRequest, "package is not linked to an upstream template; upload an installer file or supply source_url + version")
				return
			}
			upRes, rErr := catalog.ResolveTemplateVersion(r.Context(), tmpl, "", true)
			if rErr != nil {
				writeErr(w, http.StatusBadGateway, fmt.Sprintf("upstream check failed: %v", rErr))
				return
			}
			if upRes.UsedFallback {
				writeErr(w, http.StatusBadGateway, fmt.Sprintf("upstream endpoint unreachable: %s", upRes.Warning))
				return
			}
			newVersion = upRes.Version
			newSourceURL = upRes.DownloadURL
			if upRes.Filename != "" {
				pkg.Filename = upRes.Filename
			}
			pkg.UpstreamLatestVersion = upRes.Version
			pkg.UpstreamCheckedAt = &upRes.CheckedAt
		}
	}

	needS3Fetch := !uploadedManually && pkg.InstallerType != "winget" &&
		(pkg.S3Key == "" || newVersion != previousVersion || (newSourceURL != "" && newSourceURL != pkg.SourceURL))

	if needS3Fetch {
		if newSourceURL == "" {
			writeErr(w, http.StatusBadRequest, "no download URL resolved for target version")
			return
		}
		if explicitSourceURL != "" || pkg.Filename == "" {
			if u, uErr := url.Parse(newSourceURL); uErr == nil && path.Base(u.Path) != "" && path.Base(u.Path) != "/" && strings.Contains(path.Base(u.Path), ".") {
				if unescaped, eErr := url.PathUnescape(path.Base(u.Path)); eErr == nil {
					pkg.Filename = filepath.Base(unescaped)
				} else {
					pkg.Filename = filepath.Base(path.Base(u.Path))
				}
			}
		}
		if pkg.Filename == "" {
			pkg.Filename = sanitizePathSegment(pkg.Name) + "." + pkg.InstallerType
		}
		s3Key := fmt.Sprintf("packages/%s/%s/%s", pkg.ID, sanitizePathSegment(newVersion), pkg.Filename)
		stats, fErr := s.fetchRemoteArtifactToS3(r.Context(), newSourceURL, s3Key)
		if fErr != nil {
			writeErr(w, http.StatusBadGateway, fmt.Sprintf("fetch installer (%s): %v", newSourceURL, fErr))
			return
		}
		pkg.S3Key = stats.S3Key
		pkg.SHA256 = stats.SHA256
		pkg.SizeBytes = stats.SizeBytes
	}

	pkg.Version = newVersion
	if newSourceURL != "" {
		pkg.SourceURL = newSourceURL
	}

	updatedPkg, err := s.store.UpdatePackageRelease(r.Context(), pkg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	queuedDeps, err := s.store.QueuePackageUpgradeDeployments(
		r.Context(),
		updatedPkg,
		deployToExisting,
		extraAgents,
		forceInstall,
		maxAttempts,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	dispatchedJobs := make([]db.Job, 0, len(queuedDeps))
	refreshedDeps := make([]db.AgentDeployment, 0, len(queuedDeps))
	for i := range queuedDeps {
		aid := queuedDeps[i].AgentID
		if job, _ := s.hub.ReconcileAgentDeployments(r.Context(), aid); job != nil {
			dispatchedJobs = append(dispatchedJobs, *job)
		}
		dep := &queuedDeps[i]
		if ref, rErr := s.store.GetAgentDeployment(r.Context(), dep.ID); rErr == nil {
			dep = ref
		}
		dep.AgentOnline = s.hub.IsConnected(aid)
		refreshedDeps = append(refreshedDeps, *dep)
	}

	s.store.WriteAudit(r.Context(), updatedPkg.OrgID, "admin", "package.upgrade", "package", updatedPkg.ID, map[string]any{
		"name":                updatedPkg.Name,
		"previous_version":    previousVersion,
		"previous_mode":       previousMode,
		"new_version":         updatedPkg.Version,
		"version_mode":        updatedPkg.VersionMode,
		"pinned_version":      updatedPkg.PinnedVersion,
		"source_url":          updatedPkg.SourceURL,
		"sha256":              updatedPkg.SHA256,
		"deploy_to_existing":  deployToExisting,
		"queued_deployments":  len(refreshedDeps),
		"dispatched_jobs_now": len(dispatchedJobs),
	})
	s.logger.Info("upgraded/pinned package and queued stateful rollout",
		"package_id", updatedPkg.ID,
		"name", updatedPkg.Name,
		"from_version", previousVersion,
		"to_version", updatedPkg.Version,
		"mode", updatedPkg.VersionMode,
		"deployments", len(refreshedDeps),
	)

	writeJSON(w, http.StatusOK, map[string]any{
		"package":          updatedPkg,
		"previous_version": previousVersion,
		"deployments":      refreshedDeps,
		"jobs":             dispatchedJobs,
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
