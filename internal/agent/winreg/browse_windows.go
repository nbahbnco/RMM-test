//go:build windows

package winreg

import (
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ivan/rmm/pkg/protocol"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// BrowseKey enumerates immediate subkeys and values under the requested Windows Registry hive and path.
func BrowseKey(
	hive, keyPath string,
	wow6432 bool,
) (string, []protocol.RegistrySubkeyInfo, []protocol.RegistryValueInfo, error) {
	cleanPath := strings.Trim(strings.TrimSpace(strings.ReplaceAll(keyPath, "/", `\`)), `\`)

	root, openPath, resolvedHive, err := resolveBrowseRoot(hive, cleanPath)
	if err != nil {
		return "", nil, nil, err
	}

	viewFlag := uint32(registry.WOW64_64KEY)
	if wow6432 {
		viewFlag = registry.WOW64_32KEY
	}

	var k registry.Key
	var closeKey bool
	if openPath == "" {
		k = root
	} else {
		opened, oErr := registry.OpenKey(root, openPath, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE|viewFlag)
		if oErr != nil {
			return resolvedHive, nil, nil, fmt.Errorf("open %s\\%s: %w", resolvedHive, cleanPath, oErr)
		}
		k = opened
		closeKey = true
	}
	if closeKey {
		defer func() { _ = k.Close() }()
	}

	subNames, err := k.ReadSubKeyNames(-1)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		// Some protected keys allow value reads or partial access; treat enumeration error explicitly.
		return resolvedHive, nil, nil, fmt.Errorf("read subkeys of %s\\%s: %w", resolvedHive, cleanPath, err)
	}
	sort.Slice(subNames, func(i, j int) bool {
		return strings.ToLower(subNames[i]) < strings.ToLower(subNames[j])
	})

	subkeys := make([]protocol.RegistrySubkeyInfo, 0, len(subNames))
	for _, name := range subNames {
		info := protocol.RegistrySubkeyInfo{Name: name}
		childPath := name
		if openPath != "" {
			childPath = openPath + `\` + name
		}
		if ck, cErr := registry.OpenKey(root, childPath, registry.QUERY_VALUE|viewFlag); cErr == nil {
			if st, sErr := ck.Stat(); sErr == nil && st != nil {
				info.SubkeyCount = int(st.SubKeyCount)
				info.ValueCount = int(st.ValueCount)
			}
			_ = ck.Close()
		}
		subkeys = append(subkeys, info)
	}

	valNames, err := k.ReadValueNames(-1)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		valNames = nil
	}
	sort.Slice(valNames, func(i, j int) bool {
		if valNames[i] == "" {
			return true
		}
		if valNames[j] == "" {
			return false
		}
		return strings.ToLower(valNames[i]) < strings.ToLower(valNames[j])
	})

	values := make([]protocol.RegistryValueInfo, 0, len(valNames))
	for _, vname := range valNames {
		vi := readRegistryValueInfo(k, vname)
		values = append(values, vi)
	}

	return resolvedHive, subkeys, values, nil
}

// ExecuteLiveOp runs a single live registry mutation with active-user HKCU resolution and read-back verification.
func ExecuteLiveOp(op protocol.RegistryOperation) (string, error) {
	var (
		cachedSID    string
		resolvedHKCU bool
		lastMsg      string
	)
	getHKCUSID := func() (string, error) {
		if resolvedHKCU {
			if cachedSID == "" {
				return "", errors.New("no interactive user profile hive is currently loaded under HKEY_USERS")
			}
			return cachedSID, nil
		}
		resolvedHKCU = true
		sid, err := resolveActiveUserSID()
		if err != nil {
			return "", err
		}
		cachedSID = sid
		return sid, nil
	}
	emit := func(_ string, msg string) {
		lastMsg = msg
	}
	if err := executeSingleOp(op, getHKCUSID, emit); err != nil {
		return "", err
	}
	if lastMsg == "" {
		lastMsg = fmt.Sprintf("Executed %s on %s\\%s", op.Action, op.Hive, op.KeyPath)
	}
	return lastMsg, nil
}

func resolveBrowseRoot(hive, cleanPath string) (registry.Key, string, string, error) {
	switch strings.ToUpper(strings.TrimSpace(hive)) {
	case "", "HKLM", "HKEY_LOCAL_MACHINE":
		return registry.LOCAL_MACHINE, cleanPath, "HKLM", nil
	case "HKCR", "HKEY_CLASSES_ROOT":
		return registry.CLASSES_ROOT, cleanPath, "HKCR", nil
	case "HKU", "HKEY_USERS":
		return registry.USERS, cleanPath, "HKU", nil
	case "HKCU", "HKEY_CURRENT_USER", "HKU_ACTIVE":
		var curSess uint32
		if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &curSess) == nil && curSess == 0 {
			sid, err := resolveActiveUserSID()
			if err != nil {
				return 0, "", "", fmt.Errorf("resolve HKCU from SYSTEM service: %w", err)
			}
			fullPath := sid
			if cleanPath != "" {
				fullPath = sid + `\` + cleanPath
			}
			return registry.USERS, fullPath, fmt.Sprintf("HKU\\%s", sid), nil
		}
		return registry.CURRENT_USER, cleanPath, "HKCU", nil
	default:
		return 0, "", "", fmt.Errorf("unsupported registry hive %q", hive)
	}
}

func readRegistryValueInfo(k registry.Key, name string) protocol.RegistryValueInfo {
	vi := protocol.RegistryValueInfo{Name: name}
	n, valType, err := k.GetValue(name, nil)
	if err != nil {
		vi.Type = "REG_UNKNOWN"
		vi.Value = fmt.Sprintf("<unreadable: %v>", err)
		return vi
	}

	switch valType {
	case registry.SZ:
		vi.Type = "REG_SZ"
		if s, _, sErr := k.GetStringValue(name); sErr == nil {
			vi.Value = s
		}
	case registry.EXPAND_SZ:
		vi.Type = "REG_EXPAND_SZ"
		if s, _, sErr := k.GetStringValue(name); sErr == nil {
			vi.Value = s
		}
	case registry.DWORD:
		vi.Type = "REG_DWORD"
		if v, _, iErr := k.GetIntegerValue(name); iErr == nil {
			vi.Value = strconv.FormatUint(uint64(uint32(v)), 10)
		}
	case registry.QWORD:
		vi.Type = "REG_QWORD"
		if v, _, iErr := k.GetIntegerValue(name); iErr == nil {
			vi.Value = strconv.FormatUint(v, 10)
		}
	case registry.MULTI_SZ:
		vi.Type = "REG_MULTI_SZ"
		if list, _, mErr := k.GetStringsValue(name); mErr == nil {
			vi.MultiValues = list
			vi.Value = strings.Join(list, "\n")
		}
	case registry.BINARY:
		vi.Type = "REG_BINARY"
		if raw, _, bErr := k.GetBinaryValue(name); bErr == nil {
			vi.Value = formatHexBytes(raw)
		}
	default:
		vi.Type = fmt.Sprintf("REG_TYPE_%d", valType)
		if n > 0 && n <= 65536 {
			buf := make([]byte, n)
			if readN, _, rErr := k.GetValue(name, buf); rErr == nil {
				vi.Value = formatHexBytes(buf[:readN])
			}
		}
	}
	return vi
}

func formatHexBytes(raw []byte) string {
	const maxPreview = 4096
	truncated := false
	if len(raw) > maxPreview {
		raw = raw[:maxPreview]
		truncated = true
	}
	encoded := hex.EncodeToString(raw)
	if len(encoded) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(encoded) + len(encoded)/2)
	for i := 0; i < len(encoded); i += 2 {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(encoded[i : i+2])
	}
	if truncated {
		b.WriteString(" ...")
	}
	return b.String()
}
