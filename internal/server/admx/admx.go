package admx

import (
	"bytes"
	"embed"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed builtin/*.admx builtin/*.adml
var builtinFS embed.FS

// CustomTemplateSource represents an admin-uploaded ADMX/ADML XML bundle stored in PostgreSQL.
type CustomTemplateSource struct {
	Slug      string
	Name      string
	Vendor    string
	ADMXXML   string
	ADMLXML   string
	UpdatedAt time.Time
}

// TemplateSummary describes an ADMX template in list responses.
type TemplateSummary struct {
	Slug        string     `json:"slug"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Vendor      string     `json:"vendor,omitempty"`
	Group       string     `json:"group,omitempty"` // windows | browser | custom
	Namespace   string     `json:"namespace,omitempty"`
	ReadOnly    bool       `json:"read_only"`
	PolicyCount int        `json:"policy_count"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// TemplateDetail contains the full parsed ADMX categories and policy schemas ready for GUI rendering and compilation.
type TemplateDetail struct {
	TemplateSummary
	Categories []Category `json:"categories"`
	Policies   []Policy   `json:"policies"`
}

// Category represents an ADMX <category> node with resolved breadcrumb path.
type Category struct {
	ID          string `json:"id"`
	ParentID    string `json:"parent_id,omitempty"`
	DisplayName string `json:"display_name"`
	Path        string `json:"path"`
}

// ValueSpec represents a typed ADMX <value>, <enabledValue>, <disabledValue>, <trueValue>, or <falseValue>.
type ValueSpec struct {
	Kind        string `json:"kind"` // decimal | qword | string | delete
	StringValue string `json:"string_value,omitempty"`
	IntValue    uint64 `json:"int_value,omitempty"`
}

// ValueActionItem represents an item in <enabledList> or <disabledList>.
type ValueActionItem struct {
	Key       string    `json:"key,omitempty"`
	ValueName string    `json:"value_name"`
	Value     ValueSpec `json:"value"`
}

// EnumOption represents a selectable <item> in an ADMX <enum> element.
type EnumOption struct {
	Index int       `json:"index"`
	Label string    `json:"label"`
	Value ValueSpec `json:"value"`
}

// Element represents a configurable child input inside an ADMX <policy><elements> block.
type Element struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // text | decimal | qword | boolean | enum | list | multiText
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	// FanoutKeys duplicates a list element's numbered values into additional
	// registry subkeys (the common-browser-baseline universal policies use this
	// to apply one URL block/allow list to several browsers at once).
	FanoutKeys    []string     `json:"fanout_keys,omitempty"`
	ValueName     string       `json:"value_name,omitempty"`
	ValuePrefix   string       `json:"value_prefix,omitempty"`
	Required      bool         `json:"required,omitempty"`
	Expandable    bool         `json:"expandable,omitempty"`
	Additive      bool         `json:"additive,omitempty"`
	ExplicitValue bool         `json:"explicit_value,omitempty"`
	MaxLength     int          `json:"max_length,omitempty"`
	MinValue      *int64       `json:"min_value,omitempty"`
	MaxValue      *int64       `json:"max_value,omitempty"`
	DefaultValue  string       `json:"default_value,omitempty"`
	Options       []EnumOption `json:"options,omitempty"`
	TrueValue     *ValueSpec   `json:"true_value,omitempty"`
	FalseValue    *ValueSpec   `json:"false_value,omitempty"`
}

// Policy represents a single parsed ADMX <policy> definition.
type Policy struct {
	Name             string            `json:"name"`
	Class            string            `json:"class"` // Machine | User | Both
	DisplayName      string            `json:"display_name"`
	ExplainText      string            `json:"explain_text,omitempty"`
	RecommendedState string            `json:"recommended_state,omitempty"` // enabled | disabled
	CategoryID       string            `json:"category_id,omitempty"`
	CategoryPath     string            `json:"category_path,omitempty"`
	Key              string            `json:"key"`
	ValueName        string            `json:"value_name,omitempty"`
	EnabledValue     *ValueSpec        `json:"enabled_value,omitempty"`
	DisabledVal      *ValueSpec        `json:"disabled_value,omitempty"`
	EnabledList      []ValueActionItem `json:"enabled_list,omitempty"`
	DisabledList     []ValueActionItem `json:"disabled_list,omitempty"`
	Elements         []Element         `json:"elements,omitempty"`
}

var builtinVendors = map[string]string{
	"windows-security-baseline": "Microsoft",
	"common-browser-baseline":   "RMM",
	"google-chrome":             "Google",
	"microsoft-edge":            "Microsoft",
	"mozilla-firefox":           "Mozilla",
	"brave-browser":             "Brave Software",
}

var builtinGroups = map[string]string{
	"windows-security-baseline": "windows",
	"common-browser-baseline":   "browser",
	"google-chrome":             "browser",
	"microsoft-edge":            "browser",
	"mozilla-firefox":           "browser",
	"brave-browser":             "browser",
}

var builtinOrder = map[string]int{
	"windows-security-baseline": 0,
	"common-browser-baseline":   1,
	"google-chrome":             2,
	"microsoft-edge":            3,
	"mozilla-firefox":           4,
	"brave-browser":             5,
}

func resolveTemplateGroup(slug string, readOnly bool) string {
	if g, ok := builtinGroups[slug]; ok {
		return g
	}
	if readOnly && strings.HasPrefix(slug, "windows") {
		return "windows"
	}
	if readOnly {
		return "browser"
	}
	return "custom"
}

func inferRecommendedState(explain string) string {
	lower := strings.ToLower(explain)
	switch {
	case strings.Contains(lower, "recommended: enabled"):
		return "enabled"
	case strings.Contains(lower, "recommended: disabled"):
		return "disabled"
	default:
		return ""
	}
}

// IsBuiltinSlug returns true if slug belongs to an embedded read-only ADMX bundle.
func IsBuiltinSlug(slug string) bool {
	slug = strings.ToLower(strings.TrimSpace(slug))
	_, err := builtinFS.ReadFile("builtin/" + slug + ".admx")
	return err == nil
}

// LoadAll parses all built-in ADMX bundles plus any custom PostgreSQL ADMX templates.
func LoadAll(custom []CustomTemplateSource) ([]TemplateDetail, error) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, err
	}

	var out []TemplateDetail
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".admx") {
			continue
		}
		slug := strings.TrimSuffix(path.Base(e.Name()), ".admx")
		admxBytes, err := builtinFS.ReadFile("builtin/" + slug + ".admx")
		if err != nil {
			return nil, err
		}
		admlBytes, _ := builtinFS.ReadFile("builtin/" + slug + ".adml")
		td, err := ParseBundle(slug, "", builtinVendors[slug], string(admxBytes), string(admlBytes), true, nil)
		if err != nil {
			return nil, fmt.Errorf("parse built-in ADMX %s: %w", slug, err)
		}
		out = append(out, *td)
	}

	for _, c := range custom {
		slug := strings.ToLower(strings.TrimSpace(c.Slug))
		if slug == "" || IsBuiltinSlug(slug) {
			continue
		}
		t := c.UpdatedAt
		td, err := ParseBundle(slug, c.Name, c.Vendor, c.ADMXXML, c.ADMLXML, false, &t)
		if err != nil {
			return nil, fmt.Errorf("parse custom ADMX %s: %w", slug, err)
		}
		out = append(out, *td)
	}

	sort.Slice(out, func(i, j int) bool {
		oi, okI := builtinOrder[out[i].Slug]
		oj, okJ := builtinOrder[out[j].Slug]
		if okI && okJ {
			return oi < oj
		}
		if okI != okJ {
			return okI
		}
		return out[i].Name < out[j].Name
	})

	return out, nil
}

// ResolveOne finds and parses a single built-in or custom ADMX template by slug.
func ResolveOne(slug string, custom []CustomTemplateSource) (*TemplateDetail, bool, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if IsBuiltinSlug(slug) {
		admxBytes, err := builtinFS.ReadFile("builtin/" + slug + ".admx")
		if err != nil {
			return nil, false, err
		}
		admlBytes, _ := builtinFS.ReadFile("builtin/" + slug + ".adml")
		td, err := ParseBundle(slug, "", builtinVendors[slug], string(admxBytes), string(admlBytes), true, nil)
		return td, err == nil, err
	}
	for _, c := range custom {
		if strings.EqualFold(strings.TrimSpace(c.Slug), slug) {
			t := c.UpdatedAt
			td, err := ParseBundle(slug, c.Name, c.Vendor, c.ADMXXML, c.ADMLXML, false, &t)
			return td, err == nil, err
		}
	}
	return nil, false, nil
}

// Raw XML structures for .admx and .adml

type xmlPolicyDefinitions struct {
	XMLName    xml.Name `xml:"policyDefinitions"`
	Namespaces struct {
		Target struct {
			Prefix    string `xml:"prefix,attr"`
			Namespace string `xml:"namespace,attr"`
		} `xml:"target"`
	} `xml:"policyNamespaces"`
	Categories struct {
		Items []xmlCategory `xml:"category"`
	} `xml:"categories"`
	Policies struct {
		Items []xmlPolicy `xml:"policy"`
	} `xml:"policies"`
}

type xmlCategory struct {
	Name        string `xml:"name,attr"`
	DisplayName string `xml:"displayName,attr"`
	Parent      struct {
		Ref string `xml:"ref,attr"`
	} `xml:"parentCategory"`
}

type xmlValueContainer struct {
	Decimal *struct {
		Value uint64 `xml:"value,attr"`
	} `xml:"decimal"`
	LongDecimal *struct {
		Value uint64 `xml:"value,attr"`
	} `xml:"longDecimal"`
	String *string   `xml:"string"`
	Delete *struct{} `xml:"delete"`
}

func (vc *xmlValueContainer) toSpec() *ValueSpec {
	if vc == nil {
		return nil
	}
	if vc.Delete != nil {
		return &ValueSpec{Kind: "delete"}
	}
	if vc.Decimal != nil {
		return &ValueSpec{Kind: "decimal", IntValue: vc.Decimal.Value}
	}
	if vc.LongDecimal != nil {
		return &ValueSpec{Kind: "qword", IntValue: vc.LongDecimal.Value}
	}
	if vc.String != nil {
		return &ValueSpec{Kind: "string", StringValue: *vc.String}
	}
	return nil
}

type xmlActionList struct {
	Items []struct {
		Key       string            `xml:"key,attr"`
		ValueName string            `xml:"valueName,attr"`
		Value     xmlValueContainer `xml:"value"`
	} `xml:"item"`
}

type xmlPolicy struct {
	Name         string `xml:"name,attr"`
	Class        string `xml:"class,attr"`
	DisplayName  string `xml:"displayName,attr"`
	ExplainText  string `xml:"explainText,attr"`
	Presentation string `xml:"presentation,attr"`
	Key          string `xml:"key,attr"`
	ValueName    string `xml:"valueName,attr"`
	Parent       struct {
		Ref string `xml:"ref,attr"`
	} `xml:"parentCategory"`
	EnabledValue *xmlValueContainer `xml:"enabledValue"`
	DisabledVal  *xmlValueContainer `xml:"disabledValue"`
	EnabledList  *xmlActionList     `xml:"enabledList"`
	DisabledList *xmlActionList     `xml:"disabledList"`
	ElementsRaw  struct {
		Inner []byte `xml:",innerxml"`
	} `xml:"elements"`
}

type xmlADML struct {
	XMLName     xml.Name `xml:"policyDefinitionResources"`
	DisplayName string   `xml:"displayName"`
	Description string   `xml:"description"`
	Resources   struct {
		StringTable struct {
			Strings []struct {
				ID    string `xml:"id,attr"`
				Value string `xml:",chardata"`
			} `xml:"string"`
		} `xml:"stringTable"`
		PresentationTable struct {
			Presentations []struct {
				ID    string `xml:"id,attr"`
				Inner []byte `xml:",innerxml"`
			} `xml:"presentation"`
		} `xml:"presentationTable"`
	} `xml:"resources"`
}

type presWidget struct {
	Label        string
	DefaultValue string
}

// ParseBundle parses an ADMX XML + optional ADML XML resource bundle into a normalized TemplateDetail.
func ParseBundle(
	slug, overrideName, vendor, admxXML, admlXML string,
	readOnly bool,
	updatedAt *time.Time,
) (*TemplateDetail, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return nil, fmt.Errorf("ADMX template slug is required")
	}
	admxClean := stripUTF8BOM(admxXML)
	if strings.TrimSpace(admxClean) == "" {
		return nil, fmt.Errorf("ADMX XML content is empty")
	}

	var defs xmlPolicyDefinitions
	if err := xml.Unmarshal([]byte(admxClean), &defs); err != nil {
		return nil, fmt.Errorf("invalid ADMX XML: %w", err)
	}
	if len(defs.Policies.Items) == 0 {
		return nil, fmt.Errorf("ADMX XML contains zero <policy> definitions")
	}

	stringsMap := map[string]string{}
	presMap := map[string]map[string]presWidget{}
	var admlTitle, admlDesc string

	if admlClean := strings.TrimSpace(stripUTF8BOM(admlXML)); admlClean != "" {
		var res xmlADML
		if err := xml.Unmarshal([]byte(admlClean), &res); err != nil {
			return nil, fmt.Errorf("invalid ADML XML: %w", err)
		}
		admlTitle = strings.TrimSpace(res.DisplayName)
		admlDesc = strings.TrimSpace(res.Description)
		for _, s := range res.Resources.StringTable.Strings {
			stringsMap[s.ID] = strings.TrimSpace(s.Value)
		}
		for _, p := range res.Resources.PresentationTable.Presentations {
			presMap[p.ID] = parsePresentationWidgets(p.Inner, stringsMap)
		}
	}

	resolveStr := func(raw string) string {
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, "$(string.") && strings.HasSuffix(raw, ")") {
			key := raw[len("$(string.") : len(raw)-1]
			if val, ok := stringsMap[key]; ok && val != "" {
				return val
			}
			return key
		}
		return raw
	}

	stripNS := func(ref string) string {
		ref = strings.TrimSpace(ref)
		if idx := strings.IndexByte(ref, ':'); idx >= 0 {
			return ref[idx+1:]
		}
		return ref
	}

	catByID := map[string]Category{}
	catOrder := make([]string, 0, len(defs.Categories.Items))
	for _, c := range defs.Categories.Items {
		id := stripNS(c.Name)
		if id == "" {
			continue
		}
		disp := resolveStr(c.DisplayName)
		if disp == "" {
			disp = id
		}
		catByID[id] = Category{
			ID:          id,
			ParentID:    stripNS(c.Parent.Ref),
			DisplayName: disp,
		}
		catOrder = append(catOrder, id)
	}

	var buildCatPath func(id string, depth int) string
	buildCatPath = func(id string, depth int) string {
		c, ok := catByID[id]
		if !ok || depth > 12 {
			return id
		}
		if c.ParentID == "" {
			return c.DisplayName
		}
		parentPath := buildCatPath(c.ParentID, depth+1)
		if parentPath == "" || parentPath == c.ParentID {
			return c.DisplayName
		}
		return parentPath + " / " + c.DisplayName
	}

	categories := make([]Category, 0, len(catOrder))
	for _, id := range catOrder {
		c := catByID[id]
		c.Path = buildCatPath(id, 0)
		catByID[id] = c
		categories = append(categories, c)
	}

	policies := make([]Policy, 0, len(defs.Policies.Items))
	seenPolicy := map[string]bool{}
	for _, xp := range defs.Policies.Items {
		name := strings.TrimSpace(xp.Name)
		if name == "" || seenPolicy[name] {
			continue
		}
		seenPolicy[name] = true

		pClass := strings.TrimSpace(xp.Class)
		switch strings.ToLower(pClass) {
		case "machine":
			pClass = "Machine"
		case "user":
			pClass = "User"
		default:
			pClass = "Both"
		}

		disp := resolveStr(xp.DisplayName)
		if disp == "" {
			disp = name
		}
		catID := stripNS(xp.Parent.Ref)
		catPath := "Uncategorized"
		if c, ok := catByID[catID]; ok && c.Path != "" {
			catPath = c.Path
		} else if catID != "" {
			catPath = catID
		}

		presID := strings.TrimSpace(xp.Presentation)
		if strings.HasPrefix(presID, "$(presentation.") && strings.HasSuffix(presID, ")") {
			presID = presID[len("$(presentation.") : len(presID)-1]
		}
		widgets := presMap[presID]

		elems := parsePolicyElements(xp.ElementsRaw.Inner, xp.Key, resolveStr, widgets)
		explain := resolveStr(xp.ExplainText)

		pol := Policy{
			Name:             name,
			Class:            pClass,
			DisplayName:      disp,
			ExplainText:      explain,
			RecommendedState: inferRecommendedState(explain),
			CategoryID:       catID,
			CategoryPath:     catPath,
			Key:              normalizeRegKeyPath(xp.Key),
			ValueName:        strings.TrimSpace(xp.ValueName),
			EnabledValue:     xp.EnabledValue.toSpec(),
			DisabledVal:      xp.DisabledVal.toSpec(),
			EnabledList:      convertActionList(xp.EnabledList, xp.Key),
			DisabledList:     convertActionList(xp.DisabledList, xp.Key),
			Elements:         elems,
		}
		policies = append(policies, pol)
	}

	finalName := strings.TrimSpace(overrideName)
	if finalName == "" {
		if admlTitle != "" && !strings.EqualFold(admlTitle, "enter display name here") {
			finalName = admlTitle
		} else if len(categories) > 0 {
			finalName = categories[0].DisplayName
		} else {
			finalName = slug
		}
	}

	return &TemplateDetail{
		TemplateSummary: TemplateSummary{
			Slug:        slug,
			Name:        finalName,
			Description: admlDesc,
			Vendor:      strings.TrimSpace(vendor),
			Group:       resolveTemplateGroup(slug, readOnly),
			Namespace:   strings.TrimSpace(defs.Namespaces.Target.Namespace),
			ReadOnly:    readOnly,
			PolicyCount: len(policies),
			UpdatedAt:   updatedAt,
		},
		Categories: categories,
		Policies:   policies,
	}, nil
}

func convertActionList(al *xmlActionList, defaultKey string) []ValueActionItem {
	if al == nil || len(al.Items) == 0 {
		return nil
	}
	out := make([]ValueActionItem, 0, len(al.Items))
	for _, it := range al.Items {
		sp := it.Value.toSpec()
		if sp == nil {
			continue
		}
		k := normalizeRegKeyPath(it.Key)
		if k == "" {
			k = normalizeRegKeyPath(defaultKey)
		}
		out = append(out, ValueActionItem{
			Key:       k,
			ValueName: strings.TrimSpace(it.ValueName),
			Value:     *sp,
		})
	}
	return out
}

func parsePresentationWidgets(inner []byte, stringsMap map[string]string) map[string]presWidget {
	out := map[string]presWidget{}
	if len(bytes.TrimSpace(inner)) == 0 {
		return out
	}
	dec := xml.NewDecoder(bytes.NewReader(inner))
	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		var refID, defItem, defChecked, defValAttr string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "refId":
				refID = strings.TrimSpace(a.Value)
			case "defaultItem":
				defItem = strings.TrimSpace(a.Value)
			case "defaultChecked":
				defChecked = strings.TrimSpace(a.Value)
			case "defaultValue":
				defValAttr = strings.TrimSpace(a.Value)
			}
		}
		if refID == "" {
			continue
		}

		switch se.Name.Local {
		case "textBox":
			var tb struct {
				Label        string `xml:"label"`
				DefaultValue string `xml:"defaultValue"`
			}
			_ = dec.DecodeElement(&tb, &se)
			out[refID] = presWidget{
				Label:        resolveInlineString(tb.Label, stringsMap),
				DefaultValue: tb.DefaultValue,
			}
		case "dropdownList":
			var txt string
			_ = dec.DecodeElement(&txt, &se)
			out[refID] = presWidget{
				Label:        resolveInlineString(txt, stringsMap),
				DefaultValue: defItem,
			}
		case "checkBox":
			var txt string
			_ = dec.DecodeElement(&txt, &se)
			def := "false"
			if strings.EqualFold(defChecked, "true") || defChecked == "1" {
				def = "true"
			}
			out[refID] = presWidget{
				Label:        resolveInlineString(txt, stringsMap),
				DefaultValue: def,
			}
		case "decimalTextBox", "longDecimalTextBox":
			var txt string
			_ = dec.DecodeElement(&txt, &se)
			out[refID] = presWidget{
				Label:        resolveInlineString(txt, stringsMap),
				DefaultValue: defValAttr,
			}
		case "listBox", "multiTextBox":
			var txt string
			_ = dec.DecodeElement(&txt, &se)
			out[refID] = presWidget{
				Label: resolveInlineString(txt, stringsMap),
			}
		}
	}
	return out
}

func resolveInlineString(s string, stringsMap map[string]string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "$(string.") && strings.HasSuffix(s, ")") {
		k := s[len("$(string.") : len(s)-1]
		if v, ok := stringsMap[k]; ok {
			return v
		}
		return k
	}
	return s
}

func parsePolicyElements(
	inner []byte,
	policyKey string,
	resolveStr func(string) string,
	widgets map[string]presWidget,
) []Element {
	if len(bytes.TrimSpace(inner)) == 0 {
		return nil
	}
	var out []Element
	dec := xml.NewDecoder(bytes.NewReader(inner))
	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}

		attr := map[string]string{}
		for _, a := range se.Attr {
			attr[a.Name.Local] = strings.TrimSpace(a.Value)
		}
		id := attr["id"]
		if id == "" {
			continue
		}
		w := widgets[id]
		lbl := w.Label
		if lbl == "" {
			lbl = id
		}
		elemKey := normalizeRegKeyPath(attr["key"])
		if elemKey == "" {
			elemKey = normalizeRegKeyPath(policyKey)
		}
		req := strings.EqualFold(attr["required"], "true")

		switch se.Name.Local {
		case "text":
			_ = dec.Skip()
			maxLen, _ := strconv.Atoi(attr["maxLength"])
			out = append(out, Element{
				ID:           id,
				Type:         "text",
				Label:        lbl,
				Key:          elemKey,
				ValueName:    attr["valueName"],
				Required:     req,
				Expandable:   strings.EqualFold(attr["expandable"], "true"),
				MaxLength:    maxLen,
				DefaultValue: w.DefaultValue,
			})

		case "multiText":
			_ = dec.Skip()
			out = append(out, Element{
				ID:        id,
				Type:      "multiText",
				Label:     lbl,
				Key:       elemKey,
				ValueName: attr["valueName"],
				Required:  req,
			})

		case "decimal", "longDecimal":
			_ = dec.Skip()
			elType := "decimal"
			if se.Name.Local == "longDecimal" {
				elType = "qword"
			}
			var minPtr, maxPtr *int64
			if v, err := strconv.ParseInt(attr["minValue"], 10, 64); err == nil && attr["minValue"] != "" {
				minPtr = &v
			}
			if v, err := strconv.ParseInt(attr["maxValue"], 10, 64); err == nil && attr["maxValue"] != "" {
				maxPtr = &v
			}
			defVal := w.DefaultValue
			if defVal == "" && minPtr != nil && *minPtr > 0 {
				defVal = strconv.FormatInt(*minPtr, 10)
			} else if defVal == "" {
				defVal = "0"
			}
			out = append(out, Element{
				ID:           id,
				Type:         elType,
				Label:        lbl,
				Key:          elemKey,
				ValueName:    attr["valueName"],
				Required:     req,
				MinValue:     minPtr,
				MaxValue:     maxPtr,
				DefaultValue: defVal,
			})

		case "boolean":
			var b struct {
				TrueValue  *xmlValueContainer `xml:"trueValue"`
				FalseValue *xmlValueContainer `xml:"falseValue"`
			}
			_ = dec.DecodeElement(&b, &se)
			out = append(out, Element{
				ID:           id,
				Type:         "boolean",
				Label:        lbl,
				Key:          elemKey,
				ValueName:    attr["valueName"],
				DefaultValue: w.DefaultValue,
				TrueValue:    b.TrueValue.toSpec(),
				FalseValue:   b.FalseValue.toSpec(),
			})

		case "enum":
			var en struct {
				Items []struct {
					DisplayName string            `xml:"displayName,attr"`
					Value       xmlValueContainer `xml:"value"`
				} `xml:"item"`
			}
			_ = dec.DecodeElement(&en, &se)
			opts := make([]EnumOption, 0, len(en.Items))
			for idx, it := range en.Items {
				sp := it.Value.toSpec()
				if sp == nil {
					continue
				}
				optLbl := resolveStr(it.DisplayName)
				if optLbl == "" {
					optLbl = fmt.Sprintf("Option %d", idx)
				}
				opts = append(opts, EnumOption{
					Index: len(opts),
					Label: optLbl,
					Value: *sp,
				})
			}
			defIdx := w.DefaultValue
			if defIdx == "" && len(opts) > 0 {
				defIdx = "0"
			}
			out = append(out, Element{
				ID:           id,
				Type:         "enum",
				Label:        lbl,
				Key:          elemKey,
				ValueName:    attr["valueName"],
				Required:     req,
				DefaultValue: defIdx,
				Options:      opts,
			})

		case "list":
			_ = dec.Skip()
			var fanout []string
			for _, k := range strings.Split(attr["fanout"], ";") {
				if nk := normalizeRegKeyPath(k); nk != "" {
					fanout = append(fanout, nk)
				}
			}
			out = append(out, Element{
				ID:            id,
				Type:          "list",
				Label:         lbl,
				Key:           elemKey,
				FanoutKeys:    fanout,
				ValuePrefix:   attr["valuePrefix"],
				Additive:      strings.EqualFold(attr["additive"], "true"),
				ExplicitValue: strings.EqualFold(attr["explicitValue"], "true"),
			})

		default:
			_ = dec.Skip()
		}
	}
	return out
}

func stripUTF8BOM(s string) string {
	return strings.TrimPrefix(s, "\uFEFF")
}

func normalizeRegKeyPath(k string) string {
	k = strings.TrimSpace(strings.ReplaceAll(k, "/", `\`))
	k = strings.Trim(k, `\`)
	return k
}
