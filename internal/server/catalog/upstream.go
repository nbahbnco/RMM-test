package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ivan/rmm/pkg/versionutil"
)

var (
	ghReleaseDownloadRe = regexp.MustCompile(`^https?://github\.com/([^/]+/[^/]+)/releases/download/([^/]+)/([^?#]+)$`)
	ghReleaseLatestRe   = regexp.MustCompile(`^https?://github\.com/([^/]+/[^/]+)/releases/latest/download/([^?#]+)$`)
	embeddedVersionRe   = regexp.MustCompile(`(?i)(?:^|[-_v/ ])(\d+\.\d+(?:\.\d+){0,2})(?:[-_.]|[a-z]{0,3}|$)`)
)

// UpstreamResolution represents the resolved version and installer URL for a template
// (either dynamically discovered upstream latest or resolved for a specific pinned version).
type UpstreamResolution struct {
	Slug         string    `json:"slug"`
	Provider     string    `json:"provider"`
	AutoInferred bool      `json:"auto_inferred,omitempty"`
	Mode         string    `json:"mode"` // "latest" | "pinned"
	RequestedPin string    `json:"requested_pin,omitempty"`
	Version      string    `json:"version"`
	Tag          string    `json:"tag,omitempty"`
	DownloadURL  string    `json:"download_url,omitempty"`
	Filename     string    `json:"filename,omitempty"`
	UsedFallback bool      `json:"used_fallback,omitempty"`
	Warning      string    `json:"warning,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`
}

type cacheEntry struct {
	res       UpstreamResolution
	expiresAt time.Time
}

// Resolver performs upstream version discovery and pinned version URL resolution.
type Resolver struct {
	HTTPClient       *http.Client
	GitHubAPIBaseURL string
	CacheTTL         time.Duration

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// NewResolver constructs an upstream version resolver with sensible timeouts and caching.
func NewResolver() *Resolver {
	return &Resolver{
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		GitHubAPIBaseURL: "https://api.github.com",
		CacheTTL:         5 * time.Minute,
		cache:            make(map[string]cacheEntry),
	}
}

// DefaultResolver is the shared package-level upstream version resolver.
var DefaultResolver = NewResolver()

// ResolveTemplateVersion resolves either the latest upstream version (pinnedVersion == "")
// or a specific pinned version (pinnedVersion != "") for tmpl using DefaultResolver.
func ResolveTemplateVersion(ctx context.Context, tmpl *Template, pinnedVersion string, forceRefresh bool) (*UpstreamResolution, error) {
	return DefaultResolver.Resolve(ctx, tmpl, pinnedVersion, forceRefresh)
}

// EffectiveUpstream returns tmpl's explicit upstream config, or an auto-inferred config if none was authored.
func EffectiveUpstream(tmpl *Template) *UpstreamConfig {
	if tmpl == nil || tmpl.Kind != KindPackage {
		return nil
	}
	if tmpl.Upstream != nil {
		return cloneUpstream(tmpl.Upstream)
	}
	return InferUpstream(tmpl)
}

// InferUpstream automatically derives upstream version discovery & pinning rules
// for templates added without an explicit `upstream:` YAML block.
func InferUpstream(t *Template) *UpstreamConfig {
	if t == nil || t.Kind != KindPackage {
		return nil
	}
	if t.Upstream != nil {
		return cloneUpstream(t.Upstream)
	}
	if t.InstallerType == "winget" && t.WingetID != "" {
		return &UpstreamConfig{
			Provider:     UpstreamWinget,
			AutoInferred: true,
		}
	}

	dl := strings.TrimSpace(t.DownloadURL)
	if dl == "" {
		return nil
	}

	if m := ghReleaseDownloadRe.FindStringSubmatch(dl); len(m) == 4 {
		repo, rawTag, rawAsset := m[1], m[2], m[3]
		asset, _ := url.PathUnescape(rawAsset)
		cleanVer := versionutil.Clean(rawTag)
		if cleanVer == "" && t.Version != "" && !strings.EqualFold(t.Version, "latest") {
			cleanVer = versionutil.Clean(t.Version)
		}
		tagPrefix := ""
		if cleanVer != "" {
			if idx := strings.Index(rawTag, cleanVer); idx > 0 {
				tagPrefix = rawTag[:idx]
			} else if strings.HasPrefix(strings.ToLower(rawTag), "v") {
				tagPrefix = rawTag[:1]
			}
		}

		assetPattern := asset
		fnTemplate := asset
		dlTemplate := dl
		if cleanVer != "" {
			assetPattern = wildcardVersionInAsset(asset, rawTag, cleanVer)
			fnTemplate = strings.ReplaceAll(asset, cleanVer, "{{version}}")
			dlTemplate = strings.ReplaceAll(dl, cleanVer, "{{version}}")
		}

		return &UpstreamConfig{
			Provider:            UpstreamGitHubRelease,
			Repo:                repo,
			AssetPattern:        assetPattern,
			TagPrefix:           tagPrefix,
			DownloadURLTemplate: dlTemplate,
			FilenameTemplate:    fnTemplate,
			AutoInferred:        true,
		}
	}

	if m := ghReleaseLatestRe.FindStringSubmatch(dl); len(m) == 3 {
		repo, rawAsset := m[1], m[2]
		asset, _ := url.PathUnescape(rawAsset)
		cleanVer := versionutil.Clean(t.Version)
		assetPattern := asset
		if cleanVer != "" && !strings.EqualFold(t.Version, "latest") {
			assetPattern = wildcardVersionInAsset(asset, cleanVer, cleanVer)
		}
		return &UpstreamConfig{
			Provider:          UpstreamGitHubRelease,
			Repo:              repo,
			AssetPattern:      assetPattern,
			LatestDownloadURL: dl,
			FilenameTemplate:  asset,
			AutoInferred:      true,
		}
	}

	// Non-GitHub custom template URL: infer version template & check URL
	var dlTemplate, fnTemplate string
	cleanVer := versionutil.Clean(t.Version)
	baseFn := t.Filename
	if baseFn == "" {
		baseFn = filenameFromURL(dl)
	}

	if strings.Contains(dl, "{{version") {
		dlTemplate = dl
		fnTemplate = baseFn
	} else if cleanVer != "" && !strings.EqualFold(t.Version, "latest") {
		compact := strings.ReplaceAll(cleanVer, ".", "")
		if strings.Contains(dl, cleanVer) {
			dlTemplate = strings.ReplaceAll(dl, cleanVer, "{{version}}")
			if strings.Contains(baseFn, cleanVer) {
				fnTemplate = strings.ReplaceAll(baseFn, cleanVer, "{{version}}")
			}
		} else if len(compact) >= 3 && strings.Contains(dl, compact) {
			dlTemplate = strings.ReplaceAll(dl, compact, "{{version_compact}}")
			if strings.Contains(baseFn, compact) {
				fnTemplate = strings.ReplaceAll(baseFn, compact, "{{version_compact}}")
			}
		}
	}

	checkURL := dl
	if strings.Contains(checkURL, "{{version") && cleanVer != "" {
		checkURL = expandVersionMacros(checkURL, cleanVer)
	}

	return &UpstreamConfig{
		Provider:            UpstreamAutoURL,
		CheckURL:            checkURL,
		DownloadURLTemplate: dlTemplate,
		FilenameTemplate:    fnTemplate,
		AutoInferred:        true,
	}
}

func wildcardVersionInAsset(asset, rawTag, cleanVer string) string {
	out := asset
	if rawTag != "" && strings.Contains(out, rawTag) {
		out = strings.ReplaceAll(out, rawTag, "*")
	}
	if cleanVer != "" && strings.Contains(out, cleanVer) {
		out = strings.ReplaceAll(out, cleanVer, "*")
	}
	for strings.Contains(out, "**") {
		out = strings.ReplaceAll(out, "**", "*")
	}
	return out
}

// Resolve resolves either the latest upstream release or a specific pinned version for tmpl.
func (r *Resolver) Resolve(ctx context.Context, tmpl *Template, pinnedVersion string, forceRefresh bool) (*UpstreamResolution, error) {
	if tmpl == nil {
		return nil, fmt.Errorf("template is nil")
	}
	if tmpl.Kind != KindPackage {
		return nil, fmt.Errorf("template %q is a base installer profile, not a deployable package", tmpl.Slug)
	}

	pinnedVersion = strings.TrimSpace(pinnedVersion)
	if strings.EqualFold(pinnedVersion, "latest") {
		pinnedVersion = ""
	}

	cfg := EffectiveUpstream(tmpl)
	cacheKey := fmt.Sprintf("%s|%s|%s", tmpl.Slug, pinnedVersion, tmpl.YAML)
	if !forceRefresh && r.CacheTTL > 0 {
		r.mu.Lock()
		if entry, ok := r.cache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			cp := entry.res
			r.mu.Unlock()
			return &cp, nil
		}
		r.mu.Unlock()
	}

	res, err := r.resolveUncached(ctx, tmpl, cfg, pinnedVersion)
	if err != nil {
		// Graceful fallback when discovering "latest" if upstream endpoint is temporarily unreachable or rate-limited
		if pinnedVersion == "" {
			if fb, ok := buildStaticFallback(tmpl, cfg, err); ok {
				return fb, nil
			}
		}
		return nil, err
	}

	if r.CacheTTL > 0 && !res.UsedFallback {
		r.mu.Lock()
		r.cache[cacheKey] = cacheEntry{
			res:       *res,
			expiresAt: time.Now().Add(r.CacheTTL),
		}
		r.mu.Unlock()
	}
	return res, nil
}

func buildStaticFallback(tmpl *Template, cfg *UpstreamConfig, cause error) (*UpstreamResolution, bool) {
	ver := strings.TrimSpace(tmpl.Version)
	if ver == "" {
		ver = "latest"
	}
	provider := "static"
	autoInf := false
	if cfg != nil {
		provider = cfg.Provider
		autoInf = cfg.AutoInferred
	}
	if tmpl.InstallerType == "winget" && tmpl.WingetID != "" {
		return &UpstreamResolution{
			Slug:         tmpl.Slug,
			Provider:     provider,
			AutoInferred: autoInf,
			Mode:         "latest",
			Version:      ver,
			UsedFallback: true,
			Warning:      fmt.Sprintf("upstream lookup failed (%v); falling back to winget latest", cause),
			CheckedAt:    time.Now().UTC(),
		}, true
	}
	dl := strings.TrimSpace(tmpl.DownloadURL)
	if dl == "" {
		return nil, false
	}
	if strings.Contains(dl, "{{version") && ver != "" && !strings.EqualFold(ver, "latest") {
		dl = expandVersionMacros(dl, versionutil.Clean(ver))
	}
	fn := tmpl.Filename
	if fn == "" {
		fn = filenameFromURL(dl)
	}
	return &UpstreamResolution{
		Slug:         tmpl.Slug,
		Provider:     provider,
		AutoInferred: autoInf,
		Mode:         "latest",
		Version:      versionutil.Clean(ver),
		DownloadURL:  dl,
		Filename:     fn,
		UsedFallback: true,
		Warning:      fmt.Sprintf("upstream lookup failed (%v); using template fallback version %s", cause, ver),
		CheckedAt:    time.Now().UTC(),
	}, true
}

func (r *Resolver) resolveUncached(ctx context.Context, tmpl *Template, cfg *UpstreamConfig, pinnedVersion string) (*UpstreamResolution, error) {
	if cfg == nil {
		return nil, fmt.Errorf("no upstream source or download_url configured on template %q", tmpl.Slug)
	}

	mode := "latest"
	if pinnedVersion != "" {
		mode = "pinned"
	}

	switch cfg.Provider {
	case UpstreamGitHubRelease:
		return r.resolveGitHubRelease(ctx, tmpl, cfg, mode, pinnedVersion)
	case UpstreamWebRegex:
		return r.resolveWebRegex(ctx, tmpl, cfg, mode, pinnedVersion)
	case UpstreamJSONAPI:
		return r.resolveJSONAPI(ctx, tmpl, cfg, mode, pinnedVersion)
	case UpstreamWinget:
		return r.resolveWinget(ctx, tmpl, cfg, mode, pinnedVersion)
	case UpstreamAutoURL:
		return r.resolveAutoURL(ctx, tmpl, cfg, mode, pinnedVersion)
	default:
		return nil, fmt.Errorf("unsupported upstream provider %q", cfg.Provider)
	}
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ghRelease struct {
	TagName    string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Assets     []ghAsset `json:"assets"`
}

func (r *Resolver) resolveGitHubRelease(ctx context.Context, tmpl *Template, cfg *UpstreamConfig, mode, pinnedVersion string) (*UpstreamResolution, error) {
	base := strings.TrimRight(r.GitHubAPIBaseURL, "/")
	if base == "" {
		base = "https://api.github.com"
	}

	pickAssetFromRelease := func(rel ghRelease) (*UpstreamResolution, bool) {
		cleanVer := versionutil.Clean(rel.TagName)
		if cleanVer == "" {
			cleanVer = rel.TagName
		}
		if cfg.AssetPattern != "" {
			for _, a := range rel.Assets {
				if matchWildcardFold(cfg.AssetPattern, a.Name) && a.BrowserDownloadURL != "" {
					return &UpstreamResolution{
						Slug:         tmpl.Slug,
						Provider:     cfg.Provider,
						AutoInferred: cfg.AutoInferred,
						Mode:         mode,
						RequestedPin: pinnedVersion,
						Version:      cleanVer,
						Tag:          rel.TagName,
						DownloadURL:  a.BrowserDownloadURL,
						Filename:     a.Name,
						CheckedAt:    time.Now().UTC(),
					}, true
				}
			}
			return nil, false
		}
		// No asset_pattern specified: fall back to DownloadURLTemplate if available
		if cfg.DownloadURLTemplate != "" {
			dl := expandVersionMacros(cfg.DownloadURLTemplate, cleanVer)
			fn := resolveFilename(cfg, tmpl, cleanVer, dl)
			return &UpstreamResolution{
				Slug:         tmpl.Slug,
				Provider:     cfg.Provider,
				AutoInferred: cfg.AutoInferred,
				Mode:         mode,
				RequestedPin: pinnedVersion,
				Version:      cleanVer,
				Tag:          rel.TagName,
				DownloadURL:  dl,
				Filename:     fn,
				CheckedAt:    time.Now().UTC(),
			}, true
		}
		return nil, false
	}

	if mode == "latest" {
		// 1. Try /releases/latest first
		var latestRel ghRelease
		latestURL := fmt.Sprintf("%s/repos/%s/releases/latest", base, cfg.Repo)
		errLatest := r.getJSON(ctx, latestURL, true, &latestRel)
		if errLatest == nil && !latestRel.Draft && !latestRel.Prerelease {
			if res, ok := pickAssetFromRelease(latestRel); ok {
				return res, nil
			}
		}

		// 2. Fallback to /releases?per_page=15 (handles e.g. PowerShell/PowerShell where newest release has empty assets while uploading)
		var releases []ghRelease
		listURL := fmt.Sprintf("%s/repos/%s/releases?per_page=15", base, cfg.Repo)
		if err := r.getJSON(ctx, listURL, true, &releases); err != nil {
			if errLatest != nil {
				return nil, fmt.Errorf("github releases lookup for %s failed: %w", cfg.Repo, errLatest)
			}
			return nil, fmt.Errorf("github releases list for %s failed: %w", cfg.Repo, err)
		}

		var best *UpstreamResolution
		for _, rel := range releases {
			if rel.Draft || rel.Prerelease || versionutil.IsPreRelease(rel.TagName) {
				continue
			}
			res, ok := pickAssetFromRelease(rel)
			if !ok {
				continue
			}
			if best == nil || versionutil.Compare(res.Version, best.Version) > 0 {
				best = res
			}
		}
		if best != nil {
			return best, nil
		}
		return nil, fmt.Errorf("no stable GitHub release in %s contained an asset matching %q", cfg.Repo, cfg.AssetPattern)
	}

	// Pinned version lookup
	cleanPin := versionutil.Clean(pinnedVersion)
	if cleanPin == "" {
		cleanPin = pinnedVersion
	}

	candidates := uniqueNonEmpty([]string{
		pinnedVersion,
		cfg.TagPrefix + cleanPin,
		"v" + cleanPin,
		cleanPin,
		"v" + cleanPin + ".windows.1",
		"v" + cleanPin + ".windows.2",
		"Greenshot-RELEASE-" + cleanPin,
	})

	var lastAPIErr error
	for _, tag := range candidates {
		var rel ghRelease
		tagURL := fmt.Sprintf("%s/repos/%s/releases/tags/%s", base, cfg.Repo, url.PathEscape(tag))
		if err := r.getJSON(ctx, tagURL, true, &rel); err != nil {
			lastAPIErr = err
			continue
		}
		if res, ok := pickAssetFromRelease(rel); ok {
			res.Version = cleanPin
			return res, nil
		}
	}

	// Search recent releases page in case tag uses an unusual suffix (e.g. v2.55.0.windows.2)
	var releases []ghRelease
	listURL := fmt.Sprintf("%s/repos/%s/releases?per_page=50", base, cfg.Repo)
	if err := r.getJSON(ctx, listURL, true, &releases); err == nil {
		for _, rel := range releases {
			if rel.Draft {
				continue
			}
			relClean := versionutil.Clean(rel.TagName)
			if strings.EqualFold(relClean, cleanPin) || versionutil.Compare(relClean, cleanPin) == 0 {
				if res, ok := pickAssetFromRelease(rel); ok {
					res.Version = cleanPin
					return res, nil
				}
			}
		}
	}

	// Fall back to DownloadURLTemplate if configured (allows pinning older versions even if beyond page 1 or rate-limited)
	if cfg.DownloadURLTemplate != "" {
		dl := expandVersionMacros(cfg.DownloadURLTemplate, cleanPin)
		fn := resolveFilename(cfg, tmpl, cleanPin, dl)
		return &UpstreamResolution{
			Slug:         tmpl.Slug,
			Provider:     cfg.Provider,
			AutoInferred: cfg.AutoInferred,
			Mode:         mode,
			RequestedPin: pinnedVersion,
			Version:      cleanPin,
			DownloadURL:  dl,
			Filename:     fn,
			CheckedAt:    time.Now().UTC(),
		}, nil
	}

	if lastAPIErr != nil {
		return nil, fmt.Errorf("pinned version %q not found in GitHub repo %s (%v)", pinnedVersion, cfg.Repo, lastAPIErr)
	}
	return nil, fmt.Errorf("pinned version %q not found in GitHub repo %s matching asset %q", pinnedVersion, cfg.Repo, cfg.AssetPattern)
}

func (r *Resolver) resolveWebRegex(ctx context.Context, tmpl *Template, cfg *UpstreamConfig, mode, pinnedVersion string) (*UpstreamResolution, error) {
	if mode == "pinned" {
		cleanPin := versionutil.Clean(pinnedVersion)
		if cleanPin == "" {
			return nil, fmt.Errorf("invalid pinned version %q", pinnedVersion)
		}
		if cfg.DownloadURLTemplate == "" {
			return nil, fmt.Errorf("template %q does not define download_url_template for pinned versions; supply source_url or upload the installer file", tmpl.Slug)
		}
		dl := expandVersionMacros(cfg.DownloadURLTemplate, cleanPin)
		fn := resolveFilename(cfg, tmpl, cleanPin, dl)
		return &UpstreamResolution{
			Slug:         tmpl.Slug,
			Provider:     cfg.Provider,
			AutoInferred: cfg.AutoInferred,
			Mode:         mode,
			RequestedPin: pinnedVersion,
			Version:      cleanPin,
			DownloadURL:  dl,
			Filename:     fn,
			CheckedAt:    time.Now().UTC(),
		}, nil
	}

	re, err := regexp.Compile(cfg.VersionRegex)
	if err != nil {
		return nil, fmt.Errorf("invalid version_regex %q: %w", cfg.VersionRegex, err)
	}

	body, err := r.getText(ctx, cfg.CheckURL, 2*1024*1024)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", cfg.CheckURL, err)
	}

	matches := re.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("no version matched regex %q on %s", cfg.VersionRegex, cfg.CheckURL)
	}

	var bestStable, bestAny string
	for _, m := range matches {
		raw := m[0]
		if len(m) > 1 && m[1] != "" {
			raw = m[1]
		}
		cleaned := versionutil.Clean(raw)
		if cleaned == "" {
			continue
		}
		if bestAny == "" || versionutil.Compare(cleaned, bestAny) > 0 {
			bestAny = cleaned
		}
		if !versionutil.IsPreRelease(raw) {
			if bestStable == "" || versionutil.Compare(cleaned, bestStable) > 0 {
				bestStable = cleaned
			}
		}
	}

	bestVer := bestStable
	if bestVer == "" {
		bestVer = bestAny
	}
	if bestVer == "" {
		return nil, fmt.Errorf("no valid version extracted from %s", cfg.CheckURL)
	}

	dl := ""
	switch {
	case cfg.LatestDownloadURL != "":
		dl = expandVersionMacros(cfg.LatestDownloadURL, bestVer)
	case cfg.DownloadURLTemplate != "":
		dl = expandVersionMacros(cfg.DownloadURLTemplate, bestVer)
	default:
		dl = expandVersionMacros(tmpl.DownloadURL, bestVer)
	}
	if dl == "" {
		return nil, fmt.Errorf("no download URL resolved for %s version %s", tmpl.Slug, bestVer)
	}
	fn := resolveFilename(cfg, tmpl, bestVer, dl)

	return &UpstreamResolution{
		Slug:         tmpl.Slug,
		Provider:     cfg.Provider,
		AutoInferred: cfg.AutoInferred,
		Mode:         mode,
		Version:      bestVer,
		DownloadURL:  dl,
		Filename:     fn,
		CheckedAt:    time.Now().UTC(),
	}, nil
}

func (r *Resolver) resolveJSONAPI(ctx context.Context, tmpl *Template, cfg *UpstreamConfig, mode, pinnedVersion string) (*UpstreamResolution, error) {
	if mode == "pinned" {
		cleanPin := versionutil.Clean(pinnedVersion)
		if cleanPin == "" {
			return nil, fmt.Errorf("invalid pinned version %q", pinnedVersion)
		}
		if cfg.DownloadURLTemplate != "" {
			dl := expandVersionMacros(cfg.DownloadURLTemplate, cleanPin)
			fn := resolveFilename(cfg, tmpl, cleanPin, dl)
			return &UpstreamResolution{
				Slug:         tmpl.Slug,
				Provider:     cfg.Provider,
				AutoInferred: cfg.AutoInferred,
				Mode:         mode,
				RequestedPin: pinnedVersion,
				Version:      cleanPin,
				DownloadURL:  dl,
				Filename:     fn,
				CheckedAt:    time.Now().UTC(),
			}, nil
		}

		// Evergreen-only vendor endpoint (e.g. Google Chrome Enterprise MSI):
		// if the requested pin equals the current live upstream release, fetch and freeze it in SeaweedFS S3!
		latestRes, err := r.resolveJSONAPI(ctx, tmpl, cfg, "latest", "")
		if err == nil && versionutil.Compare(cleanPin, latestRes.Version) == 0 {
			latestRes.Mode = "pinned"
			latestRes.RequestedPin = pinnedVersion
			latestRes.Version = cleanPin
			return latestRes, nil
		}
		latestHint := ""
		if latestRes != nil && latestRes.Version != "" {
			latestHint = fmt.Sprintf(" (current upstream release is %s)", latestRes.Version)
		}
		return nil, fmt.Errorf("vendor %q only publishes the current evergreen installer%s; to pin older version %q, upload the MSI/EXE binary or supply source_url", tmpl.Name, latestHint, cleanPin)
	}

	var payload any
	if err := r.getJSON(ctx, cfg.CheckURL, false, &payload); err != nil {
		return nil, fmt.Errorf("fetch json_api %s: %w", cfg.CheckURL, err)
	}

	rawVer, ok := extractJSONPath(payload, cfg.JSONPath)
	if !ok || strings.TrimSpace(rawVer) == "" {
		return nil, fmt.Errorf("json_path %q not found in response from %s", cfg.JSONPath, cfg.CheckURL)
	}
	cleanVer := versionutil.Clean(rawVer)
	if cleanVer == "" {
		cleanVer = strings.TrimSpace(rawVer)
	}

	var dl string
	if cfg.URLJSONPath != "" {
		if u, ok := extractJSONPath(payload, cfg.URLJSONPath); ok && strings.TrimSpace(u) != "" {
			dl = strings.TrimSpace(u)
		}
	}
	if dl == "" {
		switch {
		case cfg.LatestDownloadURL != "":
			dl = expandVersionMacros(cfg.LatestDownloadURL, cleanVer)
		case cfg.DownloadURLTemplate != "":
			dl = expandVersionMacros(cfg.DownloadURLTemplate, cleanVer)
		default:
			dl = expandVersionMacros(tmpl.DownloadURL, cleanVer)
		}
	}
	if dl == "" {
		return nil, fmt.Errorf("no download URL resolved for %s version %s", tmpl.Slug, cleanVer)
	}
	fn := resolveFilename(cfg, tmpl, cleanVer, dl)

	return &UpstreamResolution{
		Slug:         tmpl.Slug,
		Provider:     cfg.Provider,
		AutoInferred: cfg.AutoInferred,
		Mode:         mode,
		Version:      cleanVer,
		Tag:          rawVer,
		DownloadURL:  dl,
		Filename:     fn,
		CheckedAt:    time.Now().UTC(),
	}, nil
}

func (r *Resolver) resolveWinget(ctx context.Context, tmpl *Template, cfg *UpstreamConfig, mode, pinnedVersion string) (*UpstreamResolution, error) {
	if mode == "pinned" {
		cleanPin := versionutil.Clean(pinnedVersion)
		if cleanPin == "" {
			cleanPin = pinnedVersion
		}
		return &UpstreamResolution{
			Slug:         tmpl.Slug,
			Provider:     cfg.Provider,
			AutoInferred: cfg.AutoInferred,
			Mode:         mode,
			RequestedPin: pinnedVersion,
			Version:      cleanPin,
			CheckedAt:    time.Now().UTC(),
		}, nil
	}

	id := strings.TrimSpace(tmpl.WingetID)
	if id == "" || !strings.Contains(id, ".") {
		return &UpstreamResolution{
			Slug:         tmpl.Slug,
			Provider:     cfg.Provider,
			AutoInferred: cfg.AutoInferred,
			Mode:         mode,
			Version:      "latest",
			CheckedAt:    time.Now().UTC(),
		}, nil
	}

	base := strings.TrimRight(r.GitHubAPIBaseURL, "/")
	if base == "" {
		base = "https://api.github.com"
	}
	firstChar := strings.ToLower(string(id[0]))
	manifestPath := firstChar + "/" + strings.ReplaceAll(id, ".", "/")
	apiURL := fmt.Sprintf("%s/repos/microsoft/winget-pkgs/contents/manifests/%s", base, manifestPath)

	var entries []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := r.getJSON(ctx, apiURL, true, &entries); err != nil {
		return nil, fmt.Errorf("winget manifest lookup for %s: %w", id, err)
	}

	var best string
	for _, e := range entries {
		if e.Type != "dir" {
			continue
		}
		if len(versionutil.Segments(e.Name)) == 0 || versionutil.IsPreRelease(e.Name) {
			continue
		}
		cleaned := versionutil.Clean(e.Name)
		if best == "" || versionutil.Compare(cleaned, best) > 0 {
			best = cleaned
		}
	}
	if best == "" {
		best = "latest"
	}

	return &UpstreamResolution{
		Slug:         tmpl.Slug,
		Provider:     cfg.Provider,
		AutoInferred: cfg.AutoInferred,
		Mode:         mode,
		Version:      best,
		CheckedAt:    time.Now().UTC(),
	}, nil
}

func (r *Resolver) resolveAutoURL(ctx context.Context, tmpl *Template, cfg *UpstreamConfig, mode, pinnedVersion string) (*UpstreamResolution, error) {
	if mode == "pinned" {
		cleanPin := versionutil.Clean(pinnedVersion)
		if cleanPin == "" {
			return nil, fmt.Errorf("invalid pinned version %q", pinnedVersion)
		}
		if cfg.DownloadURLTemplate != "" {
			dl := expandVersionMacros(cfg.DownloadURLTemplate, cleanPin)
			fn := resolveFilename(cfg, tmpl, cleanPin, dl)
			return &UpstreamResolution{
				Slug:         tmpl.Slug,
				Provider:     cfg.Provider,
				AutoInferred: cfg.AutoInferred,
				Mode:         mode,
				RequestedPin: pinnedVersion,
				Version:      cleanPin,
				DownloadURL:  dl,
				Filename:     fn,
				CheckedAt:    time.Now().UTC(),
			}, nil
		}
		if tmpl.Version != "" && !strings.EqualFold(tmpl.Version, "latest") && versionutil.Compare(cleanPin, tmpl.Version) == 0 && tmpl.DownloadURL != "" {
			fn := resolveFilename(cfg, tmpl, cleanPin, tmpl.DownloadURL)
			return &UpstreamResolution{
				Slug:         tmpl.Slug,
				Provider:     cfg.Provider,
				AutoInferred: cfg.AutoInferred,
				Mode:         mode,
				RequestedPin: pinnedVersion,
				Version:      cleanPin,
				DownloadURL:  tmpl.DownloadURL,
				Filename:     fn,
				CheckedAt:    time.Now().UTC(),
			}, nil
		}
		return nil, fmt.Errorf("template %q has a static non-versioned URL; supply source_url, upload the installer binary, or add download_url_template to pin %q", tmpl.Slug, pinnedVersion)
	}

	// 1. If DownloadURLTemplate + FilenameTemplate exist, probe parent directory listing for newer versions
	if cfg.DownloadURLTemplate != "" && cfg.FilenameTemplate != "" && strings.Contains(cfg.FilenameTemplate, "{{version}}") {
		if dirVer, dirDL, ok := r.probeDirectoryListing(ctx, cfg); ok {
			fn := resolveFilename(cfg, tmpl, dirVer, dirDL)
			return &UpstreamResolution{
				Slug:         tmpl.Slug,
				Provider:     cfg.Provider,
				AutoInferred: cfg.AutoInferred,
				Mode:         mode,
				Version:      dirVer,
				DownloadURL:  dirDL,
				Filename:     fn,
				CheckedAt:    time.Now().UTC(),
			}, nil
		}
	}

	// 2. Inspect HTTP redirects / Content-Disposition headers on CheckURL (e.g. evergreen "/latest" redirect URLs)
	checkTarget := cfg.CheckURL
	if checkTarget == "" {
		checkTarget = tmpl.DownloadURL
	}
	finalURL, cdFilename, probeErr := r.probeURLHeaders(ctx, checkTarget)
	if probeErr == nil {
		detectedVer := ""
		if cdFilename != "" {
			detectedVer = extractEmbeddedVersion(cdFilename)
		}
		if detectedVer == "" && finalURL != "" {
			detectedVer = extractEmbeddedVersion(finalURL)
		}
		if detectedVer == "" && tmpl.Version != "" && !strings.EqualFold(tmpl.Version, "latest") {
			detectedVer = versionutil.Clean(tmpl.Version)
		}
		if detectedVer == "" {
			detectedVer = "latest"
		}
		dl := checkTarget
		if finalURL != "" && checkTarget == "" {
			dl = finalURL
		}
		fn := cdFilename
		if fn == "" {
			fn = resolveFilename(cfg, tmpl, detectedVer, finalURL)
		}
		return &UpstreamResolution{
			Slug:         tmpl.Slug,
			Provider:     cfg.Provider,
			AutoInferred: cfg.AutoInferred,
			Mode:         mode,
			Version:      detectedVer,
			DownloadURL:  dl,
			Filename:     fn,
			CheckedAt:    time.Now().UTC(),
		}, nil
	}

	return nil, probeErr
}

func (r *Resolver) probeDirectoryListing(ctx context.Context, cfg *UpstreamConfig) (string, string, bool) {
	u, err := url.Parse(cfg.CheckURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", "", false
	}
	// Avoid probing if the directory path itself varies by version
	tmplU, err := url.Parse(strings.ReplaceAll(cfg.DownloadURLTemplate, "{{version}}", "0.0.0"))
	if err != nil {
		return "", "", false
	}
	if strings.Contains(path.Dir(cfg.DownloadURLTemplate), "{{version") {
		return "", "", false
	}
	u.Path = path.Dir(tmplU.Path) + "/"
	u.RawQuery = ""

	// Build regex matching FilenameTemplate with {{version}} -> (\d+\.\d+(?:\.\d+){0,2})
	parts := strings.Split(cfg.FilenameTemplate, "{{version}}")
	if len(parts) < 2 {
		return "", "", false
	}
	quoted := make([]string, len(parts))
	for i, p := range parts {
		quoted[i] = regexp.QuoteMeta(p)
	}
	reStr := strings.Join(quoted, `(\d+\.\d+(?:\.\d+){0,2})`)
	re, err := regexp.Compile(reStr)
	if err != nil {
		return "", "", false
	}

	body, err := r.getText(ctx, u.String(), 512*1024)
	if err != nil {
		return "", "", false
	}
	matches := re.FindAllStringSubmatch(body, -1)
	var best string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		v := versionutil.Clean(m[1])
		if v != "" && !versionutil.IsPreRelease(v) && (best == "" || versionutil.Compare(v, best) > 0) {
			best = v
		}
	}
	if best == "" {
		return "", "", false
	}
	return best, expandVersionMacros(cfg.DownloadURLTemplate, best), true
}

func (r *Resolver) probeURLHeaders(ctx context.Context, targetURL string) (finalURL string, cdFilename string, err error) {
	baseClient := r.client()
	visited := []string{targetURL}
	probeClient := &http.Client{
		Timeout:   baseClient.Timeout,
		Transport: baseClient.Transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return fmt.Errorf("too many redirects")
			}
			visited = append(visited, req.URL.String())
			return nil
		},
	}

	doReq := func(method string, withRange bool) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "RMM-Server/1.0")
		if withRange {
			req.Header.Set("Range", "bytes=0-0")
		}
		return probeClient.Do(req)
	}

	resp, err := doReq(http.MethodHead, false)
	if err == nil && (resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusBadRequest) {
		_ = resp.Body.Close()
		visited = []string{targetURL}
		resp, err = doReq(http.MethodGet, true)
	}
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", "", fmt.Errorf("HTTP %d probing %s", resp.StatusCode, targetURL)
	}

	finalURL = resp.Request.URL.String()
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, pErr := mime.ParseMediaType(cd); pErr == nil {
			if fn := strings.TrimSpace(params["filename"]); fn != "" {
				cdFilename = path.Base(strings.ReplaceAll(fn, "\\", "/"))
			}
		}
	}
	return finalURL, cdFilename, nil
}

func extractEmbeddedVersion(s string) string {
	u, err := url.PathUnescape(s)
	if err == nil {
		s = u
	}
	base := path.Base(strings.Split(s, "?")[0])
	matches := embeddedVersionRe.FindAllStringSubmatch(base, -1)
	var best string
	for _, m := range matches {
		if len(m) > 1 {
			v := versionutil.Clean(m[1])
			if v != "" && (best == "" || versionutil.Compare(v, best) > 0) {
				best = v
			}
		}
	}
	return best
}

func (r *Resolver) client() *http.Client {
	if r != nil && r.HTTPClient != nil {
		return r.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (r *Resolver) getJSON(ctx context.Context, targetURL string, isGitHub bool, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "RMM-Server/1.0")
	req.Header.Set("Accept", "application/json")
	if isGitHub {
		req.Header.Set("Accept", "application/vnd.github+json")
		if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}

	resp, err := r.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, targetURL, strings.TrimSpace(string(snippet)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(out)
}

func (r *Resolver) getText(ctx context.Context, targetURL string, maxBytes int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "RMM-Server/1.0")

	resp, err := r.client().Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func expandVersionMacros(tmplStr, ver string) string {
	if tmplStr == "" || ver == "" {
		return tmplStr
	}
	compact := strings.ReplaceAll(ver, ".", "")
	underscores := strings.ReplaceAll(ver, ".", "_")
	parts := strings.Split(ver, ".")
	major := parts[0]
	majorMinor := ver
	if len(parts) >= 2 {
		majorMinor = parts[0] + "." + parts[1]
	}
	return strings.NewReplacer(
		"{{version}}", ver,
		"{{version_compact}}", compact,
		"{{version_underscores}}", underscores,
		"{{version_major_minor}}", majorMinor,
		"{{version_major}}", major,
	).Replace(tmplStr)
}

func resolveFilename(cfg *UpstreamConfig, tmpl *Template, ver, dlURL string) string {
	if cfg != nil && cfg.FilenameTemplate != "" {
		return expandVersionMacros(cfg.FilenameTemplate, ver)
	}
	if fn := filenameFromURL(dlURL); fn != "" && strings.Contains(fn, ".") {
		return fn
	}
	if tmpl != nil && tmpl.Filename != "" {
		return expandVersionMacros(tmpl.Filename, ver)
	}
	return "installer.bin"
}

func filenameFromURL(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	base := path.Base(u.Path)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	if unescaped, err := url.PathUnescape(base); err == nil {
		base = unescaped
	}
	return base
}

func matchWildcardFold(pattern, candidate string) bool {
	if pattern == "" {
		return true
	}
	var sb strings.Builder
	sb.WriteString("(?i)^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			sb.WriteString(".*")
		case '?':
			sb.WriteString(".")
		default:
			sb.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	sb.WriteString("$")
	re, err := regexp.Compile(sb.String())
	if err != nil {
		return strings.EqualFold(pattern, candidate)
	}
	return re.MatchString(candidate)
}

func extractJSONPath(data any, dotPath string) (string, bool) {
	cur := data
	for _, seg := range strings.Split(dotPath, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		switch typed := cur.(type) {
		case map[string]any:
			next, ok := typed[seg]
			if !ok {
				return "", false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(typed) {
				return "", false
			}
			cur = typed[idx]
		default:
			return "", false
		}
	}
	switch v := cur.(type) {
	case string:
		return v, true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(v), true
	default:
		return "", false
	}
}

func uniqueNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
