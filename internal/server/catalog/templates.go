package catalog

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ivan/rmm/pkg/protocol"
	"gopkg.in/yaml.v3"
)

//go:embed builtin/installers/*.yaml builtin/packages/*.yaml
var builtinFS embed.FS

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

const (
	KindInstaller = "installer"
	KindPackage   = "package"

	UpstreamGitHubRelease = "github_release"
	UpstreamWebRegex      = "web_regex"
	UpstreamJSONAPI       = "json_api"
	UpstreamWinget        = "winget"
	UpstreamAutoURL       = "auto_url"
)

// UpstreamConfig defines how the RMM server discovers the latest upstream version
// for a package template and resolves version-specific download URLs for upgrades and pinning.
type UpstreamConfig struct {
	Provider            string `yaml:"provider" json:"provider"`                                               // github_release | web_regex | json_api | winget | auto_url
	Repo                string `yaml:"repo,omitempty" json:"repo,omitempty"`                                   // owner/repo for github_release
	AssetPattern        string `yaml:"asset_pattern,omitempty" json:"asset_pattern,omitempty"`                 // case-insensitive glob e.g. "audacity-win-*-x86_64.msi"
	TagPrefix           string `yaml:"tag_prefix,omitempty" json:"tag_prefix,omitempty"`                       // optional tag prefix e.g. "v", "Audacity-"
	CheckURL            string `yaml:"check_url,omitempty" json:"check_url,omitempty"`                         // URL queried for web_regex, json_api, or auto_url
	VersionRegex        string `yaml:"version_regex,omitempty" json:"version_regex,omitempty"`                 // Go regexp with capture group 1 for version
	JSONPath            string `yaml:"json_path,omitempty" json:"json_path,omitempty"`                         // dot-separated path into JSON response (e.g. "releases.0.version")
	URLJSONPath         string `yaml:"url_json_path,omitempty" json:"url_json_path,omitempty"`                 // optional dot-separated path into JSON response for download URL
	LatestDownloadURL   string `yaml:"latest_download_url,omitempty" json:"latest_download_url,omitempty"`     // optional URL override when installing latest
	DownloadURLTemplate string `yaml:"download_url_template,omitempty" json:"download_url_template,omitempty"` // URL template supporting {{version}}, {{version_compact}}, {{version_major_minor}}, {{version_underscores}}
	FilenameTemplate    string `yaml:"filename_template,omitempty" json:"filename_template,omitempty"`         // Filename template supporting {{version}} macros
	AutoInferred        bool   `yaml:"-" json:"auto_inferred,omitempty"`                                       // true when inferred automatically for a template without explicit upstream:
}

// CustomSource represents a user-authored YAML template persisted in PostgreSQL.
type CustomSource struct {
	Slug      string
	YAML      string
	UpdatedAt time.Time
}

type rawYAMLSpec struct {
	Slug              string                  `yaml:"slug"`
	Kind              string                  `yaml:"kind"` // "installer" | "package" (default "package")
	Extends           string                  `yaml:"extends"`
	Name              string                  `yaml:"name"`
	Version           string                  `yaml:"version"`
	Category          string                  `yaml:"category"`
	Description       string                  `yaml:"description"`
	InstallerType     string                  `yaml:"installer_type"`
	DownloadURL       string                  `yaml:"download_url"`
	Filename          string                  `yaml:"filename"`
	WingetID          string                  `yaml:"winget_id"`
	Upstream          *UpstreamConfig         `yaml:"upstream"`
	SilentArgs        []string                `yaml:"silent_args"`
	ReplaceSilentArgs bool                    `yaml:"replace_silent_args"`
	SuccessExitCodes  []int                   `yaml:"success_exit_codes"`
	Parameters        []protocol.PackageParam `yaml:"parameters"`
	ExcludeParameters []string                `yaml:"exclude_parameters"`
	DetectionRule     *protocol.DetectionRule `yaml:"detection_rule"`
	TimeoutSeconds    int                     `yaml:"timeout_seconds"`
}

type parsedDoc struct {
	spec      rawYAMLSpec
	raw       string
	builtin   bool
	updatedAt *time.Time
}

// Template represents a fully resolved YAML deployment or base-installer template
// after applying `extends` inheritance.
type Template struct {
	Slug             string                  `json:"slug"`
	Kind             string                  `json:"kind"` // "installer" | "package"
	Extends          string                  `json:"extends,omitempty"`
	InheritanceChain []string                `json:"inheritance_chain"`
	Builtin          bool                    `json:"builtin"`
	ReadOnly         bool                    `json:"read_only"`
	Name             string                  `json:"name"`
	Version          string                  `json:"version,omitempty"`
	Category         string                  `json:"category,omitempty"`
	Description      string                  `json:"description,omitempty"`
	InstallerType    string                  `json:"installer_type"`
	DownloadURL      string                  `json:"download_url,omitempty"`
	Filename         string                  `json:"filename,omitempty"`
	WingetID         string                  `json:"winget_id,omitempty"`
	Upstream         *UpstreamConfig         `json:"upstream,omitempty"`
	SilentArgs       []string                `json:"silent_args"`
	SuccessExitCodes []int                   `json:"success_exit_codes"`
	Parameters       []protocol.PackageParam `json:"parameters"`
	DetectionRule    *protocol.DetectionRule `json:"detection_rule,omitempty"`
	TimeoutSeconds   int                     `json:"timeout_seconds"`
	YAML             string                  `json:"yaml"`
	UpdatedAt        *time.Time              `json:"updated_at,omitempty"`
}

// DeviceContext holds built-in endpoint metadata available as {{device.*}} and {{org.*}} macros.
type DeviceContext struct {
	ID        string
	OrgID     string
	OrgName   string
	Hostname  string
	OS        string
	Arch      string
	Groups    string
	OrgGroups string
}

var (
	builtinOnce sync.Once
	builtinDocs map[string]*parsedDoc
	builtinErr  error
)

func ensureBuiltins() (map[string]*parsedDoc, error) {
	builtinOnce.Do(func() {
		builtinDocs = make(map[string]*parsedDoc)
		err := fs.WalkDir(builtinFS, "builtin", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".yaml") {
				return nil
			}
			data, err := builtinFS.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read %s: %w", path, err)
			}
			doc, err := parseYAMLDoc(string(data), true, nil)
			if err != nil {
				return fmt.Errorf("parse built-in %s: %w", path, err)
			}
			if _, dup := builtinDocs[doc.spec.Slug]; dup {
				return fmt.Errorf("duplicate built-in template slug %q", doc.spec.Slug)
			}
			builtinDocs[doc.spec.Slug] = doc
			return nil
		})
		if err != nil {
			builtinErr = err
		}
	})
	return builtinDocs, builtinErr
}

// IsBuiltinSlug reports whether slug belongs to a read-only built-in YAML template.
func IsBuiltinSlug(slug string) bool {
	docs, err := ensureBuiltins()
	if err != nil {
		return false
	}
	_, ok := docs[strings.ToLower(strings.TrimSpace(slug))]
	return ok
}

// List returns all built-in templates resolved with inheritance.
func List() []Template {
	all, _ := ResolveAll(nil)
	return all
}

// Get looks up a built-in template by slug.
func Get(slug string) (*Template, bool) {
	return ResolveOne(slug, nil)
}

// ResolveAll combines embedded read-only built-in YAML templates with custom PostgreSQL YAML templates
// and resolves all `extends` inheritance chains.
func ResolveAll(custom []CustomSource) ([]Template, error) {
	pool, err := buildDocPool(custom)
	if err != nil {
		return nil, err
	}
	out := make([]Template, 0, len(pool))
	for slug := range pool {
		resolved, err := resolveSlug(slug, pool, nil)
		if err != nil {
			if pool[slug].builtin {
				return nil, err
			}
			continue
		}
		out = append(out, *resolved)
	}
	sortTemplates(out)
	return out, nil
}

// ResolveOne resolves a single template by slug against built-in + custom YAML templates.
func ResolveOne(slug string, custom []CustomSource) (*Template, bool) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	pool, err := buildDocPool(custom)
	if err != nil {
		return nil, false
	}
	if _, exists := pool[slug]; !exists {
		return nil, false
	}
	t, err := resolveSlug(slug, pool, nil)
	if err != nil {
		return nil, false
	}
	return t, true
}

// PreviewAndValidate parses candidate YAML and resolves its `extends` chain against built-in + custom templates.
func PreviewAndValidate(rawYAML string, custom []CustomSource, requireWritable bool) (*Template, error) {
	now := time.Now().UTC()
	doc, err := parseYAMLDoc(rawYAML, false, &now)
	if err != nil {
		return nil, err
	}
	if requireWritable && IsBuiltinSlug(doc.spec.Slug) {
		return nil, fmt.Errorf("slug %q is reserved by a read-only built-in template; choose a different slug", doc.spec.Slug)
	}
	pool, err := buildDocPool(custom)
	if err != nil {
		return nil, err
	}
	if existing, ok := pool[doc.spec.Slug]; ok && existing.builtin && !requireWritable {
		doc.builtin = true
	}
	pool[doc.spec.Slug] = doc
	resolved, err := resolveSlug(doc.spec.Slug, pool, nil)
	if err != nil {
		return nil, err
	}
	if err := validateResolvedTemplate(resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

func buildDocPool(custom []CustomSource) (map[string]*parsedDoc, error) {
	builtins, err := ensureBuiltins()
	if err != nil {
		return nil, err
	}
	pool := make(map[string]*parsedDoc, len(builtins)+len(custom))
	for k, v := range builtins {
		pool[k] = v
	}
	for _, cs := range custom {
		ts := cs.UpdatedAt
		doc, err := parseYAMLDoc(cs.YAML, false, &ts)
		if err != nil {
			continue
		}
		if _, isBuiltin := builtins[doc.spec.Slug]; isBuiltin {
			continue
		}
		pool[doc.spec.Slug] = doc
	}
	return pool, nil
}

func parseYAMLDoc(raw string, builtin bool, updatedAt *time.Time) (*parsedDoc, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.TrimSpace(normalized) == "" {
		return nil, fmt.Errorf("YAML template definition is empty")
	}

	var spec rawYAMLSpec
	dec := yaml.NewDecoder(strings.NewReader(normalized))
	dec.KnownFields(true)
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("YAML syntax error: %w", err)
	}

	spec.Slug = strings.ToLower(strings.TrimSpace(spec.Slug))
	spec.Extends = strings.ToLower(strings.TrimSpace(spec.Extends))
	spec.Kind = strings.ToLower(strings.TrimSpace(spec.Kind))
	if spec.Kind == "" {
		spec.Kind = KindPackage
	}
	if spec.Kind != KindInstaller && spec.Kind != KindPackage {
		return nil, fmt.Errorf("invalid kind %q (must be %q or %q)", spec.Kind, KindPackage, KindInstaller)
	}
	if !slugPattern.MatchString(spec.Slug) {
		return nil, fmt.Errorf("invalid or missing slug %q (use lowercase letters, numbers, '-' or '_')", spec.Slug)
	}
	if strings.TrimSpace(spec.Name) == "" {
		return nil, fmt.Errorf("field 'name' is required")
	}
	if spec.Upstream != nil {
		spec.Upstream = normalizeUpstreamConfig(spec.Upstream)
	}
	for i := range spec.Parameters {
		spec.Parameters[i].Key = strings.TrimSpace(spec.Parameters[i].Key)
		if spec.Parameters[i].Key == "" {
			return nil, fmt.Errorf("parameter #%d is missing 'key'", i+1)
		}
	}

	return &parsedDoc{
		spec:      spec,
		raw:       normalized,
		builtin:   builtin,
		updatedAt: updatedAt,
	}, nil
}

func resolveSlug(slug string, pool map[string]*parsedDoc, stack []string) (*Template, error) {
	for _, s := range stack {
		if s == slug {
			return nil, fmt.Errorf("inheritance cycle detected: %s -> %s", strings.Join(stack, " -> "), slug)
		}
	}
	doc, ok := pool[slug]
	if !ok {
		return nil, fmt.Errorf("parent template %q not found", slug)
	}

	cur := &Template{
		Slug:             doc.spec.Slug,
		Kind:             doc.spec.Kind,
		Extends:          doc.spec.Extends,
		InheritanceChain: []string{doc.spec.Slug},
		Builtin:          doc.builtin,
		ReadOnly:         doc.builtin,
		Name:             strings.TrimSpace(doc.spec.Name),
		Version:          strings.TrimSpace(doc.spec.Version),
		Category:         strings.TrimSpace(doc.spec.Category),
		Description:      strings.TrimSpace(doc.spec.Description),
		InstallerType:    strings.ToLower(strings.TrimSpace(doc.spec.InstallerType)),
		DownloadURL:      strings.TrimSpace(doc.spec.DownloadURL),
		Filename:         strings.TrimSpace(doc.spec.Filename),
		WingetID:         strings.TrimSpace(doc.spec.WingetID),
		Upstream:         cloneUpstream(doc.spec.Upstream),
		SilentArgs:       append([]string{}, doc.spec.SilentArgs...),
		SuccessExitCodes: append([]int{}, doc.spec.SuccessExitCodes...),
		Parameters:       cloneParams(doc.spec.Parameters),
		DetectionRule:    cloneDetection(doc.spec.DetectionRule),
		TimeoutSeconds:   doc.spec.TimeoutSeconds,
		YAML:             doc.raw,
		UpdatedAt:        doc.updatedAt,
	}

	if doc.spec.Extends == "" {
		if cur.TimeoutSeconds <= 0 {
			cur.TimeoutSeconds = 600
		}
		normalizeParamLabels(cur.Parameters)
		if cur.Kind == KindPackage && cur.Upstream == nil {
			cur.Upstream = InferUpstream(cur)
		}
		return cur, nil
	}

	parent, err := resolveSlug(doc.spec.Extends, pool, append(stack, slug))
	if err != nil {
		return nil, fmt.Errorf("template %q: %w", slug, err)
	}

	childChangedSource := (cur.DownloadURL != "" && cur.DownloadURL != parent.DownloadURL) ||
		(cur.WingetID != "" && cur.WingetID != parent.WingetID)

	cur.InheritanceChain = append([]string{cur.Slug}, parent.InheritanceChain...)
	if cur.InstallerType == "" {
		cur.InstallerType = parent.InstallerType
	}
	if cur.Version == "" {
		cur.Version = parent.Version
	}
	if cur.Category == "" && parent.Kind != KindInstaller {
		cur.Category = parent.Category
	}
	if cur.Description == "" && parent.Kind != KindInstaller {
		cur.Description = parent.Description
	}
	if cur.DownloadURL == "" {
		cur.DownloadURL = parent.DownloadURL
	}
	if cur.Filename == "" {
		cur.Filename = parent.Filename
	}
	if cur.WingetID == "" {
		cur.WingetID = parent.WingetID
	}
	if cur.Upstream == nil && !childChangedSource && parent.Upstream != nil && !parent.Upstream.AutoInferred {
		cur.Upstream = cloneUpstream(parent.Upstream)
	}
	if cur.DetectionRule == nil {
		cur.DetectionRule = cloneDetection(parent.DetectionRule)
	}
	if len(cur.SuccessExitCodes) == 0 {
		cur.SuccessExitCodes = append([]int{}, parent.SuccessExitCodes...)
	}
	if cur.TimeoutSeconds <= 0 {
		cur.TimeoutSeconds = parent.TimeoutSeconds
	}
	if cur.TimeoutSeconds <= 0 {
		cur.TimeoutSeconds = 600
	}

	if !doc.spec.ReplaceSilentArgs {
		cur.SilentArgs = mergeUniqueStrings(parent.SilentArgs, doc.spec.SilentArgs)
	}

	cur.Parameters = mergeParameters(doc.spec.Parameters, parent.Parameters, parent.Slug, doc.spec.ExcludeParameters)
	normalizeParamLabels(cur.Parameters)
	if cur.Kind == KindPackage && cur.Upstream == nil {
		cur.Upstream = InferUpstream(cur)
	}
	return cur, nil
}

func mergeParameters(childParams, parentParams []protocol.PackageParam, parentSlug string, excluded []string) []protocol.PackageParam {
	exclSet := make(map[string]bool, len(excluded))
	for _, k := range excluded {
		exclSet[strings.TrimSpace(k)] = true
	}

	parentByKey := make(map[string]protocol.PackageParam, len(parentParams))
	for _, pp := range parentParams {
		parentByKey[pp.Key] = pp
	}

	seen := make(map[string]bool, len(childParams)+len(parentParams))
	out := make([]protocol.PackageParam, 0, len(childParams)+len(parentParams))

	for _, cp := range childParams {
		if exclSet[cp.Key] {
			continue
		}
		cpCopy := cloneParam(cp)
		if pp, exists := parentByKey[cp.Key]; exists {
			if cpCopy.Label == "" {
				cpCopy.Label = pp.Label
			}
			if cpCopy.Description == "" {
				cpCopy.Description = pp.Description
			}
			if cpCopy.ArgFormat == "" {
				cpCopy.ArgFormat = pp.ArgFormat
			}
			if len(cpCopy.Options) == 0 && len(pp.Options) > 0 {
				cpCopy.Options = append([]string{}, pp.Options...)
			}
			if !cpCopy.OmitIfEmpty && pp.OmitIfEmpty && !cpCopy.Required {
				cpCopy.OmitIfEmpty = pp.OmitIfEmpty
			}
			origin := pp.InheritedFrom
			if origin == "" {
				origin = parentSlug
			}
			cpCopy.InheritedFrom = origin
		}
		seen[cpCopy.Key] = true
		out = append(out, cpCopy)
	}

	for _, pp := range parentParams {
		if seen[pp.Key] || exclSet[pp.Key] {
			continue
		}
		ppCopy := cloneParam(pp)
		if ppCopy.InheritedFrom == "" {
			ppCopy.InheritedFrom = parentSlug
		}
		out = append(out, ppCopy)
	}

	return out
}

func normalizeParamLabels(params []protocol.PackageParam) {
	for i := range params {
		if params[i].Label == "" {
			params[i].Label = params[i].Key
		}
	}
}

func validateResolvedTemplate(t *Template) error {
	switch t.InstallerType {
	case "msi", "exe", "zip", "winget", "msix", "jar", "clickonce":
	default:
		return fmt.Errorf("effective installer_type %q is invalid or missing (set installer_type or extends a base profile such as msi, innosetup, nsis, wix, installshield, msix, clickonce, izpack, winget, zip)", t.InstallerType)
	}
	if t.Kind == KindPackage && t.InstallerType == "winget" && t.WingetID == "" {
		return fmt.Errorf("winget package template requires 'winget_id'")
	}
	if t.Upstream != nil && !t.Upstream.AutoInferred {
		if err := validateUpstreamConfig(t.Upstream); err != nil {
			return fmt.Errorf("invalid upstream config: %w", err)
		}
	}
	return nil
}

func normalizeUpstreamConfig(u *UpstreamConfig) *UpstreamConfig {
	if u == nil {
		return nil
	}
	cp := *u
	cp.Provider = strings.ToLower(strings.TrimSpace(cp.Provider))
	cp.Repo = strings.TrimSpace(cp.Repo)
	cp.AssetPattern = strings.TrimSpace(cp.AssetPattern)
	cp.TagPrefix = strings.TrimSpace(cp.TagPrefix)
	cp.CheckURL = strings.TrimSpace(cp.CheckURL)
	cp.VersionRegex = strings.TrimSpace(cp.VersionRegex)
	cp.JSONPath = strings.TrimSpace(cp.JSONPath)
	cp.URLJSONPath = strings.TrimSpace(cp.URLJSONPath)
	cp.LatestDownloadURL = strings.TrimSpace(cp.LatestDownloadURL)
	cp.DownloadURLTemplate = strings.TrimSpace(cp.DownloadURLTemplate)
	cp.FilenameTemplate = strings.TrimSpace(cp.FilenameTemplate)
	return &cp
}

func validateUpstreamConfig(u *UpstreamConfig) error {
	switch u.Provider {
	case UpstreamGitHubRelease:
		if u.Repo == "" || !strings.Contains(u.Repo, "/") {
			return fmt.Errorf("github_release provider requires 'repo' in owner/repo format")
		}
	case UpstreamWebRegex:
		if u.CheckURL == "" || u.VersionRegex == "" {
			return fmt.Errorf("web_regex provider requires 'check_url' and 'version_regex'")
		}
		if _, err := regexp.Compile(u.VersionRegex); err != nil {
			return fmt.Errorf("invalid version_regex %q: %w", u.VersionRegex, err)
		}
	case UpstreamJSONAPI:
		if u.CheckURL == "" || u.JSONPath == "" {
			return fmt.Errorf("json_api provider requires 'check_url' and 'json_path'")
		}
	case UpstreamWinget, UpstreamAutoURL:
	default:
		return fmt.Errorf("unsupported upstream provider %q (must be github_release, web_regex, json_api, winget, or auto_url)", u.Provider)
	}
	return nil
}

func cloneUpstream(u *UpstreamConfig) *UpstreamConfig {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

func sortTemplates(list []Template) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].Kind != list[j].Kind {
			return list[i].Kind == KindPackage
		}
		if list[i].Builtin != list[j].Builtin {
			return list[i].Builtin
		}
		return list[i].Name < list[j].Name
	})
}

func mergeUniqueStrings(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	seen := make(map[string]bool, len(a)+len(b))
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func cloneParam(p protocol.PackageParam) protocol.PackageParam {
	p.Options = append([]string{}, p.Options...)
	return p
}

func cloneParams(in []protocol.PackageParam) []protocol.PackageParam {
	out := make([]protocol.PackageParam, len(in))
	for i := range in {
		out[i] = cloneParam(in[i])
	}
	return out
}

func cloneDetection(d *protocol.DetectionRule) *protocol.DetectionRule {
	if d == nil {
		return nil
	}
	cp := *d
	return &cp
}

// ResolveArgs combines static SilentArgs (including inherited flags like /VERYSILENT), PackageParam defaults,\n// per-deployment overrides, and per-endpoint macros ({{device.hostname}}, {{device.id}}, {{device.groups}},
// {{device.org_groups}}, {{org.id}}, {{org.name}}).
func ResolveArgs(
	staticArgs []string,
	schema []protocol.PackageParam,
	overrides map[string]string,
	dev DeviceContext,
) ([]string, map[string]string, error) {
	resolvedMap := make(map[string]string, len(schema)+len(overrides))
	for k, v := range overrides {
		resolvedMap[k] = interpolateMacros(v, dev, nil)
	}

	out := make([]string, 0, len(staticArgs)+len(schema))
	for _, sa := range staticArgs {
		out = append(out, interpolateMacros(sa, dev, resolvedMap))
	}

	for _, p := range schema {
		rawVal := p.Default
		if overrides != nil {
			if ov, exists := overrides[p.Key]; exists {
				rawVal = ov
			}
		}
		val := strings.TrimSpace(interpolateMacros(rawVal, dev, nil))
		resolvedMap[p.Key] = val

		if p.Required && val == "" {
			return nil, nil, fmt.Errorf("missing required deployment parameter %q (%s)", p.Key, p.Label)
		}
		if val == "" && (p.OmitIfEmpty || !p.Required) {
			continue
		}

		format := p.ArgFormat
		if format == "" {
			format = p.Key + "={{value}}"
		}
		if flagPart, ok := splitFlagValueFormat(format); ok {
			out = append(out, flagPart, val)
		} else {
			arg := strings.ReplaceAll(format, "{{value}}", val)
			out = append(out, arg)
		}
	}

	return out, resolvedMap, nil
}

// splitFlagValueFormat splits two-token CLI arg_format templates such as
// "-dir {{value}}", "/log {{value}}", or "--installTo {{value}}" into a
// separate flag token and value token so paths containing spaces stay intact.
func splitFlagValueFormat(format string) (string, bool) {
	if !strings.HasSuffix(format, " {{value}}") {
		return "", false
	}
	prefix := strings.TrimSpace(strings.TrimSuffix(format, " {{value}}"))
	if prefix == "" || strings.ContainsAny(prefix, " \t\"'") {
		return "", false
	}
	return prefix, true
}

func interpolateMacros(input string, dev DeviceContext, params map[string]string) string {
	r := strings.NewReplacer(
		"{{device.hostname}}", dev.Hostname,
		"{{device.id}}", dev.ID,
		"{{device.os}}", dev.OS,
		"{{device.arch}}", dev.Arch,
		"{{device.groups}}", dev.Groups,
		"{{device.org_groups}}", dev.OrgGroups,
		"{{org.id}}", dev.OrgID,
		"{{org.name}}", dev.OrgName,
	)
	out := r.Replace(input)
	for k, v := range params {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}
