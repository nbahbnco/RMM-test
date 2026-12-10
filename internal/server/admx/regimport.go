package admx

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/ivan/rmm/pkg/protocol"
)

// ParseRegFile parses a Windows .reg file (Version 5.00 or REGEDIT4, UTF-8 or UTF-16LE)
// into normalized, validated RegistryOperations ready to stage or deploy.
func ParseRegFile(raw []byte) ([]protocol.RegistryOperation, error) {
	text := decodeRegBytes(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	lines := joinRegContinuationLines(strings.Split(text, "\n"))

	isV5 := true
	var (
		curHive    string
		curKeyPath string
		curHasVal  bool
		ops        []protocol.RegistryOperation
	)

	flushEmptyKey := func() {
		if curHive != "" && curKeyPath != "" && !curHasVal {
			ops = append(ops, protocol.RegistryOperation{
				Action:      "create_key",
				Hive:        curHive,
				KeyPath:     curKeyPath,
				SourceLabel: "reg-import",
			})
		}
	}

	for lineNo, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		upper := strings.ToUpper(line)
		if upper == "WINDOWS REGISTRY EDITOR VERSION 5.00" {
			isV5 = true
			continue
		}
		if upper == "REGEDIT4" {
			isV5 = false
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flushEmptyKey()
			curHive = ""
			curKeyPath = ""
			curHasVal = false

			inner := strings.TrimSpace(line[1 : len(line)-1])
			deleteKey := false
			if strings.HasPrefix(inner, "-") {
				deleteKey = true
				inner = strings.TrimSpace(inner[1:])
			}
			hive, keyPath, err := splitRegHiveAndPath(inner)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNo+1, err)
			}
			if deleteKey {
				ops = append(ops, protocol.RegistryOperation{
					Action:      "delete_key",
					Hive:        hive,
					KeyPath:     keyPath,
					SourceLabel: "reg-import",
				})
				continue
			}
			curHive = hive
			curKeyPath = keyPath
			continue
		}

		if curHive == "" || curKeyPath == "" {
			return nil, fmt.Errorf("line %d: value entry appears before any [HKEY_...] section", lineNo+1)
		}

		valName, rhs, err := parseRegAssignment(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo+1, err)
		}
		curHasVal = true

		if rhs == "-" {
			ops = append(ops, protocol.RegistryOperation{
				Action:      "delete_value",
				Hive:        curHive,
				KeyPath:     curKeyPath,
				ValueName:   valName,
				SourceLabel: "reg-import",
			})
			continue
		}

		op, err := parseRegValueRHS(curHive, curKeyPath, valName, rhs, isV5)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo+1, err)
		}
		op.SourceLabel = "reg-import"
		ops = append(ops, op)
	}

	flushEmptyKey()

	if len(ops) == 0 {
		return nil, fmt.Errorf("no registry operations found in .reg content")
	}

	validated := make([]protocol.RegistryOperation, 0, len(ops))
	for i, op := range ops {
		norm, err := NormalizeAndValidateOperation(op)
		if err != nil {
			return nil, fmt.Errorf("operation #%d (%s %s\\%s): %w", i+1, op.Action, op.Hive, op.KeyPath, err)
		}
		validated = append(validated, norm)
	}
	return validated, nil
}

func decodeRegBytes(raw []byte) string {
	// UTF-16LE BOM (standard Windows regedit export format)
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16(raw[2:], binary.LittleEndian)
	}
	// UTF-16BE BOM
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16(raw[2:], binary.BigEndian)
	}
	// UTF-8 BOM
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return string(raw[3:])
	}
	return string(raw)
}

func decodeUTF16(b []byte, order binary.ByteOrder) string {
	n := len(b) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = order.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func joinRegContinuationLines(rawLines []string) []string {
	var out []string
	var buf strings.Builder
	continuing := false
	for _, line := range rawLines {
		trimmedRight := strings.TrimRight(line, " \t")
		if continuing {
			trimmed := strings.TrimLeft(trimmedRight, " \t")
			if strings.HasSuffix(trimmed, `\`) {
				buf.WriteString(strings.TrimSuffix(trimmed, `\`))
				continue
			}
			buf.WriteString(trimmed)
			out = append(out, buf.String())
			buf.Reset()
			continuing = false
			continue
		}
		if strings.HasSuffix(trimmedRight, `\`) && !strings.HasPrefix(strings.TrimSpace(trimmedRight), ";") && !strings.HasPrefix(strings.TrimSpace(trimmedRight), "[") {
			buf.WriteString(strings.TrimSuffix(trimmedRight, `\`))
			continuing = true
			continue
		}
		out = append(out, line)
	}
	if continuing {
		out = append(out, buf.String())
	}
	return out
}

func splitRegHiveAndPath(full string) (string, string, error) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(full), "/", `\`)
	idx := strings.IndexByte(cleaned, '\\')
	if idx <= 0 {
		return "", "", fmt.Errorf("invalid registry key header [%s]", full)
	}
	rawHive := strings.ToUpper(strings.TrimSpace(cleaned[:idx]))
	keyPath := strings.Trim(strings.TrimSpace(cleaned[idx+1:]), `\`)
	if keyPath == "" {
		return "", "", fmt.Errorf("registry key path cannot be empty in [%s]", full)
	}
	switch rawHive {
	case "HKEY_LOCAL_MACHINE", "HKLM":
		return "HKLM", keyPath, nil
	case "HKEY_CURRENT_USER", "HKCU":
		return "HKCU", keyPath, nil
	case "HKEY_CLASSES_ROOT", "HKCR":
		return "HKCR", keyPath, nil
	case "HKEY_USERS", "HKU":
		return "HKU", keyPath, nil
	default:
		return "", "", fmt.Errorf("unsupported registry root hive %q", rawHive)
	}
}

func parseRegAssignment(line string) (string, string, error) {
	if strings.HasPrefix(line, "@") {
		rest := strings.TrimSpace(line[1:])
		if !strings.HasPrefix(rest, "=") {
			return "", "", fmt.Errorf("expected '=' after '@'")
		}
		return "", strings.TrimSpace(rest[1:]), nil
	}
	if !strings.HasPrefix(line, `"`) {
		return "", "", fmt.Errorf("expected quoted value name or '@' in %q", line)
	}
	var nameBuf strings.Builder
	escaped := false
	endQuote := -1
	for i := 1; i < len(line); i++ {
		ch := line[i]
		if escaped {
			nameBuf.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			endQuote = i
			break
		}
		nameBuf.WriteByte(ch)
	}
	if endQuote < 0 {
		return "", "", fmt.Errorf("unterminated quoted value name")
	}
	rest := strings.TrimSpace(line[endQuote+1:])
	if !strings.HasPrefix(rest, "=") {
		return "", "", fmt.Errorf("expected '=' after value name %q", nameBuf.String())
	}
	return nameBuf.String(), strings.TrimSpace(rest[1:]), nil
}

func parseRegValueRHS(hive, keyPath, valName, rhs string, isV5 bool) (protocol.RegistryOperation, error) {
	op := protocol.RegistryOperation{
		Action:    "set_value",
		Hive:      hive,
		KeyPath:   keyPath,
		ValueName: valName,
	}

	// Quoted string -> REG_SZ
	if strings.HasPrefix(rhs, `"`) && strings.HasSuffix(rhs, `"`) && len(rhs) >= 2 {
		op.ValueType = "REG_SZ"
		op.Value = unescapeRegString(rhs[1 : len(rhs)-1])
		return op, nil
	}

	lower := strings.ToLower(rhs)
	switch {
	case strings.HasPrefix(lower, "dword:"):
		hexStr := strings.TrimSpace(rhs[len("dword:"):])
		v, err := strconv.ParseUint(hexStr, 16, 32)
		if err != nil {
			return op, fmt.Errorf("invalid dword value %q: %w", hexStr, err)
		}
		op.ValueType = "REG_DWORD"
		op.Value = strconv.FormatUint(v, 10)
		return op, nil

	case strings.HasPrefix(lower, "hex(b):"):
		raw, err := parseCommaHex(rhs[len("hex(b):"):])
		if err != nil {
			return op, fmt.Errorf("invalid hex(b) QWORD: %w", err)
		}
		if len(raw) != 8 {
			return op, fmt.Errorf("hex(b) QWORD must be 8 bytes, got %d", len(raw))
		}
		v := binary.LittleEndian.Uint64(raw)
		op.ValueType = "REG_QWORD"
		op.Value = strconv.FormatUint(v, 10)
		return op, nil

	case strings.HasPrefix(lower, "hex(2):"):
		raw, err := parseCommaHex(rhs[len("hex(2):"):])
		if err != nil {
			return op, fmt.Errorf("invalid hex(2) REG_EXPAND_SZ: %w", err)
		}
		op.ValueType = "REG_EXPAND_SZ"
		op.Value = decodeRegHexString(raw, isV5)
		return op, nil

	case strings.HasPrefix(lower, "hex(7):"):
		raw, err := parseCommaHex(rhs[len("hex(7):"):])
		if err != nil {
			return op, fmt.Errorf("invalid hex(7) REG_MULTI_SZ: %w", err)
		}
		op.ValueType = "REG_MULTI_SZ"
		op.MultiValues = decodeRegHexMultiString(raw, isV5)
		return op, nil

	case strings.HasPrefix(lower, "hex:"):
		raw, err := parseCommaHex(rhs[len("hex:"):])
		if err != nil {
			return op, fmt.Errorf("invalid hex REG_BINARY: %w", err)
		}
		op.ValueType = "REG_BINARY"
		op.Value = hex.EncodeToString(raw)
		return op, nil

	default:
		return op, fmt.Errorf("unsupported registry value format %q", rhs)
	}
}

func unescapeRegString(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			b.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		b.WriteByte(ch)
	}
	if escaped {
		b.WriteByte('\\')
	}
	return b.String()
}

func parseCommaHex(s string) ([]byte, error) {
	cleaned := strings.TrimSpace(s)
	if cleaned == "" {
		return []byte{}, nil
	}
	parts := strings.Split(cleaned, ",")
	out := make([]byte, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid hex byte %q: %w", p, err)
		}
		out = append(out, byte(v))
	}
	return out, nil
}

func decodeRegHexString(raw []byte, isV5 bool) string {
	if isV5 {
		s := decodeUTF16(raw, binary.LittleEndian)
		return strings.TrimRight(s, "\x00")
	}
	return strings.TrimRight(string(raw), "\x00")
}

func decodeRegHexMultiString(raw []byte, isV5 bool) []string {
	var full string
	if isV5 {
		full = decodeUTF16(raw, binary.LittleEndian)
	} else {
		full = string(raw)
	}
	parts := strings.Split(full, "\x00")
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
