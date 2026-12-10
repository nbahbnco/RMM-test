//go:build windows

package winreg

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unsafe"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modWtsapi32                 = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSEnumerateSessionsW   = modWtsapi32.NewProc("WTSEnumerateSessionsW")
	procWTSFreeMemory           = modWtsapi32.NewProc("WTSFreeMemory")
	procWTSGetActiveConsoleSess = windows.NewLazySystemDLL("kernel32.dll").NewProc("WTSGetActiveConsoleSessionId")
)

type wtsSessionInfo struct {
	SessionID      uint32
	WinStationName *uint16
	State          uint32
}

const wtsActive = 0

func applyPlatformRegistry(
	ctx context.Context,
	req *protocol.RegistryJobPayload,
	onChunk executor.OutputCallback,
) (*Outcome, error) {
	emit := func(stream, msg string) {
		if onChunk != nil {
			onChunk(stream, msg+"\r\n")
		}
	}

	title := strings.TrimSpace(req.PolicyName)
	if title == "" {
		title = "Registry & ADMX Policy Bundle"
	}
	emit("stdout", fmt.Sprintf("[reg] applying %q (%d operation(s))...", title, len(req.Operations)))

	var (
		applied       int
		failed        int
		cachedUserSID string
		resolvedHKCU  bool
	)

	getHKCUSID := func() (string, error) {
		if resolvedHKCU {
			if cachedUserSID == "" {
				return "", errors.New("no interactive user profile hive is currently loaded under HKEY_USERS")
			}
			return cachedUserSID, nil
		}
		resolvedHKCU = true
		sid, err := resolveActiveUserSID()
		if err != nil {
			return "", err
		}
		cachedUserSID = sid
		emit("stdout", fmt.Sprintf("[reg] resolved HKCU target to active user hive HKEY_USERS\\%s", sid))
		return sid, nil
	}

	for idx, op := range req.Operations {
		if err := ctx.Err(); err != nil {
			return &Outcome{ExitCode: -1, AppliedCount: applied, FailedCount: failed}, err
		}

		err := executeSingleOp(op, getHKCUSID, emit)
		if err != nil {
			failed++
			emit("stderr", fmt.Sprintf("[reg] ERROR (%d/%d) [%s %s\\%s]: %v", idx+1, len(req.Operations), op.Action, op.Hive, op.KeyPath, err))
		} else {
			applied++
		}
	}

	emit("stdout", fmt.Sprintf("[reg] completed: applied=%d, failed=%d", applied, failed))
	if failed > 0 {
		return &Outcome{
			ExitCode:     1,
			AppliedCount: applied,
			FailedCount:  failed,
		}, fmt.Errorf("%d of %d registry operation(s) failed", failed, len(req.Operations))
	}

	return &Outcome{
		ExitCode:     0,
		AppliedCount: applied,
		FailedCount:  0,
	}, nil
}

func executeSingleOp(
	op protocol.RegistryOperation,
	getHKCUSID func() (string, error),
	emit func(stream, msg string),
) error {
	root, subPath, dispHive, err := resolveHiveAndPath(op.Hive, op.KeyPath, getHKCUSID)
	if err != nil {
		return err
	}

	viewFlag := uint32(registry.WOW64_64KEY)
	viewLabel := ""
	if op.Wow6432 {
		viewFlag = registry.WOW64_32KEY
		viewLabel = " (WOW6432)"
	}

	srcTag := ""
	if op.SourceLabel != "" {
		srcTag = fmt.Sprintf(" [%s]", op.SourceLabel)
	}
	valDisp := op.ValueName
	if valDisp == "" {
		valDisp = "(Default)"
	}

	switch strings.ToLower(strings.TrimSpace(op.Action)) {
	case "create_key":
		k, _, err := registry.CreateKey(root, subPath, registry.QUERY_VALUE|registry.SET_VALUE|viewFlag)
		if err != nil {
			return fmt.Errorf("CreateKey: %w", err)
		}
		defer func() { _ = k.Close() }()

		cleared := 0
		if op.ClearKey {
			names, _ := k.ReadValueNames(-1)
			for _, n := range names {
				if k.DeleteValue(n) == nil {
					cleared++
				}
			}
		}
		if op.ClearKey {
			emit("stdout", fmt.Sprintf("[reg] KEY  %s\\%s%s (cleared %d prior value(s))%s", dispHive, op.KeyPath, viewLabel, cleared, srcTag))
		} else {
			emit("stdout", fmt.Sprintf("[reg] KEY  %s\\%s%s%s", dispHive, op.KeyPath, viewLabel, srcTag))
		}
		return nil

	case "set_value":
		k, _, err := registry.CreateKey(root, subPath, registry.QUERY_VALUE|registry.SET_VALUE|viewFlag)
		if err != nil {
			return fmt.Errorf("CreateKey: %w", err)
		}
		defer func() { _ = k.Close() }()

		if op.ClearKey {
			names, _ := k.ReadValueNames(-1)
			for _, n := range names {
				_ = k.DeleteValue(n)
			}
		}

		vt := strings.ToUpper(strings.TrimSpace(op.ValueType))
		if vt == "" {
			vt = "REG_SZ"
		}

		var summaryVal string
		switch vt {
		case "REG_SZ":
			if err := k.SetStringValue(op.ValueName, op.Value); err != nil {
				return fmt.Errorf("SetStringValue(%q): %w", valDisp, err)
			}
			got, _, rErr := k.GetStringValue(op.ValueName)
			if rErr != nil || got != op.Value {
				return fmt.Errorf("read-back verification failed for %q", valDisp)
			}
			summaryVal = fmt.Sprintf("%q", op.Value)

		case "REG_EXPAND_SZ":
			if err := k.SetExpandStringValue(op.ValueName, op.Value); err != nil {
				return fmt.Errorf("SetExpandStringValue(%q): %w", valDisp, err)
			}
			summaryVal = fmt.Sprintf("%q", op.Value)

		case "REG_DWORD":
			n, err := strconv.ParseUint(strings.TrimSpace(op.Value), 0, 32)
			if err != nil {
				sn, sErr := strconv.ParseInt(strings.TrimSpace(op.Value), 0, 32)
				if sErr != nil {
					return fmt.Errorf("invalid REG_DWORD %q: %w", op.Value, err)
				}
				n = uint64(uint32(sn))
			}
			if err := k.SetDWordValue(op.ValueName, uint32(n)); err != nil {
				return fmt.Errorf("SetDWordValue(%q): %w", valDisp, err)
			}
			got, _, rErr := k.GetIntegerValue(op.ValueName)
			if rErr != nil || uint32(got) != uint32(n) {
				return fmt.Errorf("read-back verification failed for %q", valDisp)
			}
			summaryVal = fmt.Sprintf("%d (0x%08x)", uint32(n), uint32(n))

		case "REG_QWORD":
			n, err := strconv.ParseUint(strings.TrimSpace(op.Value), 0, 64)
			if err != nil {
				sn, sErr := strconv.ParseInt(strings.TrimSpace(op.Value), 0, 64)
				if sErr != nil {
					return fmt.Errorf("invalid REG_QWORD %q: %w", op.Value, err)
				}
				n = uint64(sn)
			}
			if err := k.SetQWordValue(op.ValueName, n); err != nil {
				return fmt.Errorf("SetQWordValue(%q): %w", valDisp, err)
			}
			summaryVal = fmt.Sprintf("%d", n)

		case "REG_MULTI_SZ":
			vals := op.MultiValues
			if len(vals) == 0 && op.Value != "" {
				vals = strings.Split(strings.ReplaceAll(op.Value, "\r\n", "\n"), "\n")
			}
			if err := k.SetStringsValue(op.ValueName, vals); err != nil {
				return fmt.Errorf("SetStringsValue(%q): %w", valDisp, err)
			}
			summaryVal = fmt.Sprintf("[%d string(s)]", len(vals))

		case "REG_BINARY":
			cleanHex := strings.NewReplacer(" ", "", ",", "", ":", "", "-", "", "0x", "", "0X", "").Replace(strings.TrimSpace(op.Value))
			raw, err := hex.DecodeString(cleanHex)
			if err != nil {
				return fmt.Errorf("decode REG_BINARY hex: %w", err)
			}
			if err := k.SetBinaryValue(op.ValueName, raw); err != nil {
				return fmt.Errorf("SetBinaryValue(%q): %w", valDisp, err)
			}
			summaryVal = fmt.Sprintf("%d byte(s)", len(raw))

		default:
			return fmt.Errorf("unsupported registry value type %q", vt)
		}

		emit("stdout", fmt.Sprintf("[reg] SET  %s\\%s%s :: %s (%s) = %s [verified]%s", dispHive, op.KeyPath, viewLabel, valDisp, vt, summaryVal, srcTag))
		return nil

	case "delete_value":
		k, err := registry.OpenKey(root, subPath, registry.SET_VALUE|viewFlag)
		if errors.Is(err, registry.ErrNotExist) {
			emit("stdout", fmt.Sprintf("[reg] DELV %s\\%s%s :: %s [already absent]%s", dispHive, op.KeyPath, viewLabel, valDisp, srcTag))
			return nil
		}
		if err != nil {
			return fmt.Errorf("OpenKey: %w", err)
		}
		defer func() { _ = k.Close() }()

		err = k.DeleteValue(op.ValueName)
		if errors.Is(err, registry.ErrNotExist) {
			emit("stdout", fmt.Sprintf("[reg] DELV %s\\%s%s :: %s [already absent]%s", dispHive, op.KeyPath, viewLabel, valDisp, srcTag))
			return nil
		}
		if err != nil {
			return fmt.Errorf("DeleteValue(%q): %w", valDisp, err)
		}
		emit("stdout", fmt.Sprintf("[reg] DELV %s\\%s%s :: %s [deleted]%s", dispHive, op.KeyPath, viewLabel, valDisp, srcTag))
		return nil

	case "delete_key":
		existed, err := deleteKeyRecursive(root, subPath, viewFlag)
		if err != nil {
			return err
		}
		stateLbl := "deleted"
		if !existed {
			stateLbl = "already absent"
		}
		emit("stdout", fmt.Sprintf("[reg] DELK %s\\%s%s [%s]%s", dispHive, op.KeyPath, viewLabel, stateLbl, srcTag))
		return nil

	default:
		return fmt.Errorf("unknown registry action %q", op.Action)
	}
}

func deleteKeyRecursive(root registry.Key, subPath string, viewFlag uint32) (bool, error) {
	k, err := registry.OpenKey(root, subPath, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE|viewFlag)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("OpenKey(%q): %w", subPath, err)
	}
	children, _ := k.ReadSubKeyNames(-1)
	_ = k.Close()

	for _, child := range children {
		if _, err := deleteKeyRecursive(root, subPath+`\`+child, viewFlag); err != nil {
			return true, err
		}
	}

	if err := registry.DeleteKey(root, subPath); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return true, fmt.Errorf("DeleteKey(%q): %w", subPath, err)
	}
	return true, nil
}

func resolveHiveAndPath(hive, keyPath string, getHKCUSID func() (string, error)) (registry.Key, string, string, error) {
	cleanPath := strings.Trim(strings.TrimSpace(strings.ReplaceAll(keyPath, "/", `\`)), `\`)
	if cleanPath == "" {
		return 0, "", "", errors.New("registry key_path cannot be empty")
	}
	switch strings.ToUpper(strings.TrimSpace(hive)) {
	case "HKLM", "HKEY_LOCAL_MACHINE":
		return registry.LOCAL_MACHINE, cleanPath, "HKLM", nil
	case "HKCR", "HKEY_CLASSES_ROOT":
		return registry.CLASSES_ROOT, cleanPath, "HKCR", nil
	case "HKU", "HKEY_USERS":
		return registry.USERS, cleanPath, "HKU", nil
	case "HKCU", "HKEY_CURRENT_USER", "HKU_ACTIVE":
		var curSess uint32
		// When running in Session 0 as NT AUTHORITY\SYSTEM, map HKCU to HKEY_USERS\<ActiveUserSID>.
		if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &curSess) == nil && curSess == 0 {
			sid, err := getHKCUSID()
			if err != nil {
				return 0, "", "", fmt.Errorf("resolve HKCU from SYSTEM service: %w", err)
			}
			return registry.USERS, sid + `\` + cleanPath, fmt.Sprintf("HKU\\%s", sid), nil
		}
		return registry.CURRENT_USER, cleanPath, "HKCU", nil
	default:
		return 0, "", "", fmt.Errorf("unsupported registry hive %q", hive)
	}
}

func resolveActiveUserSID() (string, error) {
	// 1. Try active console / RDP session token first.
	if sessID, ok := findActiveSessionID(); ok {
		var tok windows.Token
		if err := windows.WTSQueryUserToken(sessID, &tok); err == nil {
			tu, uErr := tok.GetTokenUser()
			_ = tok.Close()
			if uErr == nil && tu != nil && tu.User.Sid != nil {
				sid := tu.User.Sid.String()
				if k, oErr := registry.OpenKey(registry.USERS, sid, registry.QUERY_VALUE); oErr == nil {
					_ = k.Close()
					return sid, nil
				}
			}
		}
	}

	// 2. Fallback: inspect loaded non-service user hives under HKEY_USERS (S-1-5-21-...).
	uRoot, err := registry.OpenKey(registry.USERS, "", registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return "", err
	}
	defer func() { _ = uRoot.Close() }()
	names, _ := uRoot.ReadSubKeyNames(-1)
	for _, n := range names {
		if strings.HasPrefix(n, "S-1-5-21-") && !strings.HasSuffix(strings.ToLower(n), "_classes") {
			return n, nil
		}
	}
	return "", errors.New("no interactive user profile hive (S-1-5-21-*) is currently loaded")
}

func findActiveSessionID() (uint32, bool) {
	var pInfo *wtsSessionInfo
	var count uint32
	r1, _, _ := procWTSEnumerateSessionsW.Call(
		0, 0, 1,
		uintptr(unsafe.Pointer(&pInfo)),
		uintptr(unsafe.Pointer(&count)),
	)
	if r1 != 0 && pInfo != nil {
		defer func() { _, _, _ = procWTSFreeMemory.Call(uintptr(unsafe.Pointer(pInfo))) }()
		sessions := unsafe.Slice(pInfo, count)
		for _, s := range sessions {
			if s.State == wtsActive && s.SessionID != 0 {
				return s.SessionID, true
			}
		}
	}
	sess, _, _ := procWTSGetActiveConsoleSess.Call()
	if uint32(sess) != 0xFFFFFFFF && uint32(sess) != 0 {
		return uint32(sess), true
	}
	return 0, false
}
