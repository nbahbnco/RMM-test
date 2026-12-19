package admx

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ivan/rmm/pkg/protocol"
)

// PolicySelection describes an admin's configured choice for a single ADMX policy.
type PolicySelection struct {
	TemplateSlug string         `json:"template_slug"`
	PolicyName   string         `json:"policy_name"`
	Scope        string         `json:"scope,omitempty"`    // Machine (default -> HKLM) | User (-> HKCU)
	State        string         `json:"state"`              // enabled | disabled | not_configured
	Elements     map[string]any `json:"elements,omitempty"` // element_id -> value (string, bool, number, []string, or map[string]string)
}

// CompileBundle compiles a list of ADMX PolicySelections and arbitrary RegistryOperations into validated, deterministic Windows Registry operations.
func CompileBundle(
	selections []PolicySelection,
	customOps []protocol.RegistryOperation,
	customTemplates []CustomTemplateSource,
) ([]protocol.RegistryOperation, error) {
	var out []protocol.RegistryOperation

	templateCache := map[string]*TemplateDetail{}
	getTemplate := func(slug string) (*TemplateDetail, error) {
		slug = strings.ToLower(strings.TrimSpace(slug))
		if td, ok := templateCache[slug]; ok {
			return td, nil
		}
		td, found, err := ResolveOne(slug, customTemplates)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("ADMX template %q not found", slug)
		}
		templateCache[slug] = td
		return td, nil
	}

	for _, sel := range orderedSelections(selections) {
		state := strings.ToLower(strings.TrimSpace(sel.State))
		if state == "" {
			continue
		}
		td, err := getTemplate(sel.TemplateSlug)
		if err != nil {
			return nil, err
		}
		var pol *Policy
		for i := range td.Policies {
			if strings.EqualFold(td.Policies[i].Name, strings.TrimSpace(sel.PolicyName)) {
				pol = &td.Policies[i]
				break
			}
		}
		if pol == nil {
			return nil, fmt.Errorf("policy %q not found in ADMX template %q", sel.PolicyName, sel.TemplateSlug)
		}

		ops, err := compileSinglePolicy(td.Slug, pol, sel)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", td.Slug, pol.Name, err)
		}
		out = append(out, ops...)
	}

	for idx, rawOp := range customOps {
		normOp, err := NormalizeAndValidateOperation(rawOp)
		if err != nil {
			return nil, fmt.Errorf("custom registry entry #%d: %w", idx+1, err)
		}
		if normOp.SourceLabel == "" {
			normOp.SourceLabel = "custom"
		}
		out = append(out, normOp)
	}

	return out, nil
}

func compileSinglePolicy(slug string, pol *Policy, sel PolicySelection) ([]protocol.RegistryOperation, error) {
	hive, err := resolveScopeHive(pol.Class, sel.Scope)
	if err != nil {
		return nil, err
	}
	src := fmt.Sprintf("admx:%s/%s", slug, pol.Name)
	state := strings.ToLower(strings.TrimSpace(sel.State))

	switch state {
	case "enabled":
		var ops []protocol.RegistryOperation
		if pol.ValueName != "" {
			sp := ValueSpec{Kind: "decimal", IntValue: 1}
			if pol.EnabledValue != nil {
				sp = *pol.EnabledValue
			}
			ops = append(ops, specToOp(hive, pol.Key, pol.ValueName, sp, src))
		}
		for _, item := range pol.EnabledList {
			if sp := resolveItemValue(item, sel); sp != nil {
				ops = append(ops, specToOp(hive, item.Key, item.ValueName, *sp, src))
			}
		}
		for _, el := range pol.Elements {
			rawVal, hasVal := sel.Elements[el.ID]
			elOps, err := compileElement(hive, el, rawVal, hasVal, src)
			if err != nil {
				return nil, err
			}
			ops = append(ops, elOps...)
		}
		return ops, nil

	case "disabled":
		var ops []protocol.RegistryOperation
		if pol.ValueName != "" {
			sp := ValueSpec{Kind: "decimal", IntValue: 0}
			if pol.DisabledVal != nil {
				sp = *pol.DisabledVal
			}
			ops = append(ops, specToOp(hive, pol.Key, pol.ValueName, sp, src))
		}
		for _, item := range pol.DisabledList {
			if sp := resolveItemValue(item, sel); sp != nil {
				ops = append(ops, specToOp(hive, item.Key, item.ValueName, *sp, src))
			}
		}
		// Clean up child element values/list subkeys when a policy without a root toggle valueName is explicitly Disabled.
		if pol.ValueName == "" && len(pol.DisabledList) == 0 {
			ops = append(ops, cleanupElementsOps(hive, pol, src)...)
		}
		return ops, nil

	case "not_configured":
		// Explicitly setting a managed policy to Not Configured removes previously published policy values cleanly.
		var ops []protocol.RegistryOperation
		if pol.ValueName != "" {
			ops = append(ops, protocol.RegistryOperation{
				Action:      "delete_value",
				Hive:        hive,
				KeyPath:     pol.Key,
				ValueName:   pol.ValueName,
				SourceLabel: src,
			})
		}
		for _, item := range pol.EnabledList {
			ops = append(ops, protocol.RegistryOperation{
				Action:      "delete_value",
				Hive:        hive,
				KeyPath:     item.Key,
				ValueName:   item.ValueName,
				SourceLabel: src,
			})
		}
		ops = append(ops, cleanupElementsOps(hive, pol, src)...)
		return ops, nil

	default:
		return nil, fmt.Errorf("unsupported policy state %q (expected enabled, disabled, or not_configured)", sel.State)
	}
}

// commonBaselineSlug is the global cross-browser template. Its selections are
// compiled first so vendor-specific browser template selections (applied later)
// override the same registry targets — the global template is the fallback.
const commonBaselineSlug = "common-browser-baseline"

var elementPlaceholder = regexp.MustCompile(`\{element:([A-Za-z0-9_.-]+)\}`)

// orderedSelections returns the selections with the common browser baseline
// moved to the front (stable), establishing the vendor-overrides-global
// precedence when the agent applies the operations sequentially.
func orderedSelections(selections []PolicySelection) []PolicySelection {
	out := make([]PolicySelection, len(selections))
	copy(out, selections)
	rank := func(s PolicySelection) int {
		if strings.EqualFold(strings.TrimSpace(s.TemplateSlug), commonBaselineSlug) {
			return 0
		}
		return 1
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

// resolveItemValue interpolates {element:<id>} placeholders in a list item's
// string value from the selection's element values. Returns nil when the
// interpolated result is empty, so the item is skipped (e.g. an optional DoH
// provider URL the technician left blank).
func resolveItemValue(item ValueActionItem, sel PolicySelection) *ValueSpec {
	if item.Value.Kind != "string" {
		sp := item.Value
		return &sp
	}
	v := elementPlaceholder.ReplaceAllStringFunc(item.Value.StringValue, func(m string) string {
		id := strings.TrimSuffix(strings.TrimPrefix(m, "{element:"), "}")
		if raw, ok := sel.Elements[id]; ok && raw != nil {
			return fmt.Sprint(raw)
		}
		return ""
	})
	if strings.TrimSpace(v) == "" {
		return nil
	}
	sp := item.Value
	sp.StringValue = v
	return &sp
}

func cleanupElementsOps(hive string, pol *Policy, src string) []protocol.RegistryOperation {
	var ops []protocol.RegistryOperation
	for _, el := range pol.Elements {
		if el.Type == "list" {
			for _, keyPath := range append([]string{el.Key}, el.FanoutKeys...) {
				if keyPath != "" && !strings.EqualFold(keyPath, pol.Key) {
					ops = append(ops, protocol.RegistryOperation{
						Action:      "delete_key",
						Hive:        hive,
						KeyPath:     keyPath,
						SourceLabel: src,
					})
				}
			}
			continue
		}
		if el.ValueName != "" {
			ops = append(ops, protocol.RegistryOperation{
				Action:      "delete_value",
				Hive:        hive,
				KeyPath:     el.Key,
				ValueName:   el.ValueName,
				SourceLabel: src,
			})
		}
	}
	return ops
}

func resolveScopeHive(polClass, requestedScope string) (string, error) {
	req := strings.ToLower(strings.TrimSpace(requestedScope))
	switch polClass {
	case "Machine":
		if req == "user" || req == "hkcu" {
			return "", fmt.Errorf("policy only supports Machine (HKLM) scope")
		}
		return "HKLM", nil
	case "User":
		if req == "machine" || req == "hklm" {
			return "", fmt.Errorf("policy only supports User (HKCU) scope")
		}
		return "HKCU", nil
	default:
		if req == "user" || req == "hkcu" {
			return "HKCU", nil
		}
		return "HKLM", nil
	}
}

func specToOp(hive, keyPath, valueName string, sp ValueSpec, src string) protocol.RegistryOperation {
	switch sp.Kind {
	case "delete":
		return protocol.RegistryOperation{
			Action:      "delete_value",
			Hive:        hive,
			KeyPath:     keyPath,
			ValueName:   valueName,
			SourceLabel: src,
		}
	case "qword":
		return protocol.RegistryOperation{
			Action:      "set_value",
			Hive:        hive,
			KeyPath:     keyPath,
			ValueName:   valueName,
			ValueType:   "REG_QWORD",
			Value:       strconv.FormatUint(sp.IntValue, 10),
			SourceLabel: src,
		}
	case "string":
		return protocol.RegistryOperation{
			Action:      "set_value",
			Hive:        hive,
			KeyPath:     keyPath,
			ValueName:   valueName,
			ValueType:   "REG_SZ",
			Value:       sp.StringValue,
			SourceLabel: src,
		}
	default:
		return protocol.RegistryOperation{
			Action:      "set_value",
			Hive:        hive,
			KeyPath:     keyPath,
			ValueName:   valueName,
			ValueType:   "REG_DWORD",
			Value:       strconv.FormatUint(sp.IntValue, 10),
			SourceLabel: src,
		}
	}
}

func compileElement(hive string, el Element, rawVal any, hasVal bool, src string) ([]protocol.RegistryOperation, error) {
	switch el.Type {
	case "text":
		val := ""
		if hasVal && rawVal != nil {
			val = fmt.Sprint(rawVal)
		} else {
			val = el.DefaultValue
		}
		if strings.TrimSpace(val) == "" {
			if el.Required {
				return nil, fmt.Errorf("element %q (%s) requires a value", el.Label, el.ID)
			}
			return nil, nil
		}
		if el.MaxLength > 0 && len(val) > el.MaxLength {
			return nil, fmt.Errorf("element %q exceeds max length %d", el.ID, el.MaxLength)
		}
		vt := "REG_SZ"
		if el.Expandable {
			vt = "REG_EXPAND_SZ"
		}
		return []protocol.RegistryOperation{{
			Action:      "set_value",
			Hive:        hive,
			KeyPath:     el.Key,
			ValueName:   el.ValueName,
			ValueType:   vt,
			Value:       val,
			SourceLabel: src,
		}}, nil

	case "multiText":
		lines := toLines(rawVal)
		if len(lines) == 0 {
			if el.Required {
				return nil, fmt.Errorf("element %q (%s) requires at least one line", el.Label, el.ID)
			}
			return nil, nil
		}
		return []protocol.RegistryOperation{{
			Action:      "set_value",
			Hive:        hive,
			KeyPath:     el.Key,
			ValueName:   el.ValueName,
			ValueType:   "REG_MULTI_SZ",
			MultiValues: lines,
			SourceLabel: src,
		}}, nil

	case "decimal", "qword":
		sVal := el.DefaultValue
		if hasVal && rawVal != nil && strings.TrimSpace(fmt.Sprint(rawVal)) != "" {
			sVal = strings.TrimSpace(fmt.Sprint(rawVal))
		}
		if sVal == "" {
			sVal = "0"
		}
		n, err := strconv.ParseInt(sVal, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("element %q expects an integer, got %q", el.ID, sVal)
		}
		if el.MinValue != nil && n < *el.MinValue {
			return nil, fmt.Errorf("element %q value %d is below min %d", el.ID, n, *el.MinValue)
		}
		if el.MaxValue != nil && n > *el.MaxValue {
			return nil, fmt.Errorf("element %q value %d exceeds max %d", el.ID, n, *el.MaxValue)
		}
		vt := "REG_DWORD"
		if el.Type == "qword" {
			vt = "REG_QWORD"
		}
		return []protocol.RegistryOperation{{
			Action:      "set_value",
			Hive:        hive,
			KeyPath:     el.Key,
			ValueName:   el.ValueName,
			ValueType:   vt,
			Value:       strconv.FormatInt(n, 10),
			SourceLabel: src,
		}}, nil

	case "boolean":
		checked := strings.EqualFold(el.DefaultValue, "true")
		if hasVal && rawVal != nil {
			switch v := rawVal.(type) {
			case bool:
				checked = v
			default:
				s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
				checked = (s == "true" || s == "1" || s == "yes" || s == "on")
			}
		}
		if checked {
			sp := ValueSpec{Kind: "decimal", IntValue: 1}
			if el.TrueValue != nil {
				sp = *el.TrueValue
			}
			return []protocol.RegistryOperation{specToOp(hive, el.Key, el.ValueName, sp, src)}, nil
		}
		sp := ValueSpec{Kind: "decimal", IntValue: 0}
		if el.FalseValue != nil {
			sp = *el.FalseValue
		}
		return []protocol.RegistryOperation{specToOp(hive, el.Key, el.ValueName, sp, src)}, nil

	case "enum":
		if len(el.Options) == 0 {
			return nil, nil
		}
		selStr := el.DefaultValue
		if hasVal && rawVal != nil && strings.TrimSpace(fmt.Sprint(rawVal)) != "" {
			selStr = strings.TrimSpace(fmt.Sprint(rawVal))
		}
		var chosen *EnumOption
		if idx, err := strconv.Atoi(selStr); err == nil && idx >= 0 && idx < len(el.Options) {
			chosen = &el.Options[idx]
		} else {
			for i := range el.Options {
				opt := &el.Options[i]
				if strings.EqualFold(opt.Value.StringValue, selStr) || strconv.FormatUint(opt.Value.IntValue, 10) == selStr {
					chosen = opt
					break
				}
			}
		}
		if chosen == nil {
			chosen = &el.Options[0]
		}
		return []protocol.RegistryOperation{specToOp(hive, el.Key, el.ValueName, chosen.Value, src)}, nil

	case "list":
		if el.ExplicitValue {
			kv := toKeyValues(rawVal)
			var ops []protocol.RegistryOperation
			if !el.Additive {
				ops = append(ops, protocol.RegistryOperation{
					Action:      "create_key",
					Hive:        hive,
					KeyPath:     el.Key,
					ClearKey:    true,
					SourceLabel: src,
				})
			}
			keys := make([]string, 0, len(kv))
			for k := range kv {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				ops = append(ops, protocol.RegistryOperation{
					Action:      "set_value",
					Hive:        hive,
					KeyPath:     el.Key,
					ValueName:   k,
					ValueType:   "REG_SZ",
					Value:       kv[k],
					SourceLabel: src,
				})
			}
			return ops, nil
		}

		items := toLines(rawVal)
		var ops []protocol.RegistryOperation
		// The primary key plus any fan-out keys receive the same numbered values
		// (universal cross-browser URL lists).
		for _, keyPath := range append([]string{el.Key}, el.FanoutKeys...) {
			if !el.Additive {
				ops = append(ops, protocol.RegistryOperation{
					Action:      "create_key",
					Hive:        hive,
					KeyPath:     keyPath,
					ClearKey:    true,
					SourceLabel: src,
				})
			}
			for i, item := range items {
				valName := strconv.Itoa(i + 1)
				if el.ValuePrefix != "" {
					valName = el.ValuePrefix + strconv.Itoa(i+1)
				}
				ops = append(ops, protocol.RegistryOperation{
					Action:      "set_value",
					Hive:        hive,
					KeyPath:     keyPath,
					ValueName:   valName,
					ValueType:   "REG_SZ",
					Value:       item,
					SourceLabel: src,
				})
			}
		}
		return ops, nil
	}

	return nil, nil
}

// NormalizeAndValidateOperation validates and normalizes an arbitrary Windows Registry operation.
func NormalizeAndValidateOperation(op protocol.RegistryOperation) (protocol.RegistryOperation, error) {
	op.Action = strings.ToLower(strings.TrimSpace(op.Action))
	if op.Action == "" {
		op.Action = "set_value"
	}
	switch op.Action {
	case "set_value", "create_key", "delete_value", "delete_key":
	default:
		return op, fmt.Errorf("invalid action %q (expected set_value, create_key, delete_value, or delete_key)", op.Action)
	}

	switch strings.ToUpper(strings.TrimSpace(op.Hive)) {
	case "HKLM", "HKEY_LOCAL_MACHINE":
		op.Hive = "HKLM"
	case "HKCU", "HKEY_CURRENT_USER", "HKU_ACTIVE":
		op.Hive = "HKCU"
	case "HKCR", "HKEY_CLASSES_ROOT":
		op.Hive = "HKCR"
	case "HKU", "HKEY_USERS":
		op.Hive = "HKU"
	default:
		return op, fmt.Errorf("invalid hive %q (expected HKLM, HKCU, HKCR, or HKU)", op.Hive)
	}

	op.KeyPath = normalizeRegKeyPath(op.KeyPath)
	if op.KeyPath == "" {
		return op, fmt.Errorf("key_path is required")
	}
	if op.Action == "delete_key" {
		// Safety guardrail: block top-level hive/system trunk deletion.
		low := strings.ToLower(op.KeyPath)
		if !strings.Contains(op.KeyPath, `\`) || low == `software\microsoft` || low == `software\policies` || low == `system\currentcontrolset` {
			return op, fmt.Errorf("refusing unsafe delete_key on protected root trunk %q", op.KeyPath)
		}
	}

	op.ValueName = strings.TrimSpace(op.ValueName)
	if strings.EqualFold(op.ValueName, "(Default)") || op.ValueName == "@" {
		op.ValueName = ""
	}

	if op.Action != "set_value" {
		return op, nil
	}

	op.ValueType = strings.ToUpper(strings.TrimSpace(op.ValueType))
	if op.ValueType == "" {
		op.ValueType = "REG_SZ"
	}
	switch op.ValueType {
	case "REG_SZ", "REG_EXPAND_SZ":
	case "REG_DWORD":
		n, err := strconv.ParseUint(strings.TrimSpace(op.Value), 0, 32)
		if err != nil {
			// Also accept signed negative int32 if entered
			sn, sErr := strconv.ParseInt(strings.TrimSpace(op.Value), 0, 32)
			if sErr != nil {
				return op, fmt.Errorf("REG_DWORD value %q is not a valid 32-bit integer", op.Value)
			}
			n = uint64(uint32(sn))
		}
		op.Value = strconv.FormatUint(n, 10)
	case "REG_QWORD":
		n, err := strconv.ParseUint(strings.TrimSpace(op.Value), 0, 64)
		if err != nil {
			sn, sErr := strconv.ParseInt(strings.TrimSpace(op.Value), 0, 64)
			if sErr != nil {
				return op, fmt.Errorf("REG_QWORD value %q is not a valid 64-bit integer", op.Value)
			}
			n = uint64(sn)
		}
		op.Value = strconv.FormatUint(n, 10)
	case "REG_MULTI_SZ":
		if len(op.MultiValues) == 0 && op.Value != "" {
			op.MultiValues = toLines(op.Value)
		}
		op.Value = ""
	case "REG_BINARY":
		cleanHex := strings.NewReplacer(" ", "", ",", "", ":", "", "-", "", "0x", "", "0X", "").Replace(strings.TrimSpace(op.Value))
		if len(cleanHex)%2 != 0 {
			return op, fmt.Errorf("REG_BINARY hex string must have an even number of hex digits")
		}
		if _, err := hex.DecodeString(cleanHex); err != nil {
			return op, fmt.Errorf("invalid REG_BINARY hex bytes: %w", err)
		}
		op.Value = strings.ToLower(cleanHex)
	default:
		return op, fmt.Errorf("unsupported value_type %q", op.ValueType)
	}

	return op, nil
}

// RenderRegFile formats compiled RegistryOperations into standard Windows Registry Editor Version 5.00 (.reg) syntax.
func RenderRegFile(ops []protocol.RegistryOperation) string {
	var sb strings.Builder
	sb.WriteString("Windows Registry Editor Version 5.00\r\n\r\n")
	if len(ops) == 0 {
		sb.WriteString("; No registry operations configured.\r\n")
		return sb.String()
	}

	hiveFull := func(h string) string {
		switch strings.ToUpper(h) {
		case "HKCU":
			return "HKEY_CURRENT_USER"
		case "HKCR":
			return "HKEY_CLASSES_ROOT"
		case "HKU":
			return "HKEY_USERS"
		default:
			return "HKEY_LOCAL_MACHINE"
		}
	}

	lastKey := ""
	for _, op := range ops {
		fullKey := hiveFull(op.Hive) + `\` + op.KeyPath
		switch op.Action {
		case "delete_key":
			fmt.Fprintf(&sb, "\r\n[-%s]\r\n", fullKey)
			lastKey = ""
		case "create_key":
			if op.ClearKey {
				fmt.Fprintf(&sb, "\r\n; Clear stale list entries before writing\r\n[-%s]\r\n", fullKey)
			}
			fmt.Fprintf(&sb, "[%s]\r\n", fullKey)
			lastKey = fullKey
		case "delete_value":
			if fullKey != lastKey {
				fmt.Fprintf(&sb, "\r\n[%s]\r\n", fullKey)
				lastKey = fullKey
			}
			fmt.Fprintf(&sb, "%s=-\r\n", formatRegValueName(op.ValueName))
		case "set_value":
			if fullKey != lastKey {
				fmt.Fprintf(&sb, "\r\n[%s]\r\n", fullKey)
				lastKey = fullKey
			}
			fmt.Fprintf(&sb, "%s=%s\r\n", formatRegValueName(op.ValueName), formatRegValueData(op))
		}
	}
	return sb.String()
}

func formatRegValueName(name string) string {
	if name == "" {
		return "@"
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(name, `\`, `\\`), `"`, `\"`)
	return `"` + escaped + `"`
}

func formatRegValueData(op protocol.RegistryOperation) string {
	switch op.ValueType {
	case "REG_DWORD":
		n, _ := strconv.ParseUint(op.Value, 10, 32)
		return fmt.Sprintf("dword:%08x", n)
	case "REG_QWORD":
		n, _ := strconv.ParseUint(op.Value, 10, 64)
		var b [8]byte
		for i := 0; i < 8; i++ {
			b[i] = byte(n >> (8 * i))
		}
		parts := make([]string, 8)
		for i := 0; i < 8; i++ {
			parts[i] = fmt.Sprintf("%02x", b[i])
		}
		return "hex(b):" + strings.Join(parts, ",")
	case "REG_BINARY":
		raw, _ := hex.DecodeString(op.Value)
		parts := make([]string, len(raw))
		for i, c := range raw {
			parts[i] = fmt.Sprintf("%02x", c)
		}
		return "hex:" + strings.Join(parts, ",")
	case "REG_EXPAND_SZ":
		return encodeRegUTF16Hex("hex(2):", []string{op.Value}, false)
	case "REG_MULTI_SZ":
		return encodeRegUTF16Hex("hex(7):", op.MultiValues, true)
	default:
		escaped := strings.ReplaceAll(strings.ReplaceAll(op.Value, `\`, `\\`), `"`, `\"`)
		return `"` + escaped + `"`
	}
}

func encodeRegUTF16Hex(prefix string, items []string, multi bool) string {
	var bytesOut []byte
	for _, s := range items {
		for _, r := range s {
			u := uint16(r)
			bytesOut = append(bytesOut, byte(u), byte(u>>8))
		}
		bytesOut = append(bytesOut, 0x00, 0x00)
	}
	if multi || len(bytesOut) == 0 {
		bytesOut = append(bytesOut, 0x00, 0x00)
	}
	parts := make([]string, len(bytesOut))
	for i, b := range bytesOut {
		parts[i] = fmt.Sprintf("%02x", b)
	}
	return prefix + strings.Join(parts, ",")
}

func toLines(v any) []string {
	if v == nil {
		return nil
	}
	var out []string
	switch val := v.(type) {
	case []string:
		for _, s := range val {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
	case []any:
		for _, item := range val {
			if t := strings.TrimSpace(fmt.Sprint(item)); t != "" {
				out = append(out, t)
			}
		}
	case string:
		for _, line := range strings.Split(strings.ReplaceAll(val, "\r\n", "\n"), "\n") {
			if t := strings.TrimSpace(line); t != "" {
				out = append(out, t)
			}
		}
	default:
		if t := strings.TrimSpace(fmt.Sprint(val)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func toKeyValues(v any) map[string]string {
	out := map[string]string{}
	switch val := v.(type) {
	case map[string]string:
		for k, valStr := range val {
			if tk := strings.TrimSpace(k); tk != "" {
				out[tk] = valStr
			}
		}
	case map[string]any:
		for k, valAny := range val {
			if tk := strings.TrimSpace(k); tk != "" {
				out[tk] = fmt.Sprint(valAny)
			}
		}
	default:
		for _, line := range toLines(v) {
			if idx := strings.IndexByte(line, '='); idx > 0 {
				out[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
			}
		}
	}
	return out
}
