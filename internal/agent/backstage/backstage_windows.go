//go:build windows

package backstage

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unsafe"

	"github.com/ivan/rmm/pkg/protocol"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

var (
	modKernel32              = windows.NewLazySystemDLL("kernel32.dll")
	modPsapi                 = windows.NewLazySystemDLL("psapi.dll")
	procGetProcessMemoryInfo = modPsapi.NewProc("GetProcessMemoryInfo")
	procGetLogicalDriveStrsW = modKernel32.NewProc("GetLogicalDriveStringsW")
	procGetDriveTypeW        = modKernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceExW  = modKernel32.NewProc("GetDiskFreeSpaceExW")
)

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func listProcesses(_ context.Context) ([]protocol.ProcessInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, fmt.Errorf("Process32First: %w", err)
	}

	out := make([]protocol.ProcessInfo, 0, 128)
	for {
		pid := pe.ProcessID
		name := windows.UTF16ToString(pe.ExeFile[:])
		var sessID uint32
		_ = windows.ProcessIdToSessionId(pid, &sessID)

		info := protocol.ProcessInfo{
			PID:       pid,
			PPID:      pe.ParentProcessID,
			Name:      name,
			Threads:   pe.Threads,
			SessionID: sessID,
		}

		if pid > 4 {
			h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
			if err == nil {
				var pmc processMemoryCounters
				pmc.CB = uint32(unsafe.Sizeof(pmc))
				r1, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB))
				if r1 != 0 {
					info.MemoryMB = math.Round((float64(pmc.WorkingSetSize)/(1024*1024))*10) / 10
				}

				buf := make([]uint16, 512)
				sz := uint32(len(buf))
				if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &sz); err == nil && sz > 0 {
					info.ExePath = windows.UTF16ToString(buf[:sz])
				}

				var tok windows.Token
				if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err == nil {
					if tu, err := tok.GetTokenUser(); err == nil && tu != nil && tu.User.Sid != nil {
						acct, dom, _, err := tu.User.Sid.LookupAccount("")
						if err == nil {
							if dom != "" {
								info.Username = dom + `\` + acct
							} else {
								info.Username = acct
							}
						}
					}
					_ = tok.Close()
				}
				_ = windows.CloseHandle(h)
			}
		}

		out = append(out, info)
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].MemoryMB != out[j].MemoryMB {
			return out[i].MemoryMB > out[j].MemoryMB
		}
		return out[i].PID < out[j].PID
	})
	return out, nil
}

func killProcess(pid uint32) error {
	if pid <= 4 {
		return fmt.Errorf("refusing to terminate protected kernel PID %d", pid)
	}
	if pid == uint32(os.Getpid()) {
		return fmt.Errorf("refusing to terminate the RMMAgent process itself (PID %d)", pid)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := windows.TerminateProcess(h, 1); err != nil {
		return fmt.Errorf("TerminateProcess(%d): %w", pid, err)
	}
	return nil
}

func listServices(_ context.Context) ([]protocol.ServiceInfo, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, fmt.Errorf("SCM connect: %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	names, err := m.ListServices()
	if err != nil {
		return nil, err
	}
	sort.Strings(names)

	out := make([]protocol.ServiceInfo, 0, len(names))
	for _, name := range names {
		s, err := m.OpenService(name)
		if err != nil {
			continue
		}
		cfg, cfgErr := s.Config()
		st, stErr := s.Query()
		_ = s.Close()
		if cfgErr != nil || stErr != nil {
			continue
		}
		startType := "manual"
		switch cfg.StartType {
		case mgr.StartAutomatic:
			if cfg.DelayedAutoStart {
				startType = "automatic_delayed"
			} else {
				startType = "automatic"
			}
		case mgr.StartDisabled:
			startType = "disabled"
		}
		status := "stopped"
		switch st.State {
		case svc.Running:
			status = "running"
		case svc.Paused:
			status = "paused"
		case svc.StartPending:
			status = "start_pending"
		case svc.StopPending:
			status = "stop_pending"
		}
		out = append(out, protocol.ServiceInfo{
			Name:        name,
			DisplayName: cfg.DisplayName,
			Status:      status,
			StartType:   startType,
		})
	}
	return out, nil
}

func controlService(ctx context.Context, name, op string) (string, error) {
	name = strings.TrimSpace(name)
	op = strings.ToLower(strings.TrimSpace(op))
	if name == "" {
		return "", fmt.Errorf("service_name is required")
	}
	if strings.EqualFold(name, "RMMAgent") && (op == "stop" || op == "restart") {
		return "", fmt.Errorf("refusing to %s the RMMAgent service from backstage to prevent losing endpoint connectivity", op)
	}

	m, err := mgr.Connect()
	if err != nil {
		return "", fmt.Errorf("SCM connect: %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		return "", fmt.Errorf("open service %q: %w", name, err)
	}
	defer func() { _ = s.Close() }()

	waitState := func(target svc.State, timeout time.Duration) error {
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			st, err := s.Query()
			if err != nil {
				return err
			}
			if st.State == target {
				return nil
			}
			time.Sleep(300 * time.Millisecond)
		}
		return fmt.Errorf("timed out waiting for service %q to reach state %v", name, target)
	}

	switch op {
	case "start":
		st, err := s.Query()
		if err == nil && st.State == svc.Running {
			return fmt.Sprintf("Service %s is already running", name), nil
		}
		if err := s.Start(); err != nil {
			return "", fmt.Errorf("start %q: %w", name, err)
		}
		_ = waitState(svc.Running, 15*time.Second)
		return fmt.Sprintf("Service %s started", name), nil

	case "stop":
		st, err := s.Query()
		if err == nil && st.State == svc.Stopped {
			return fmt.Sprintf("Service %s is already stopped", name), nil
		}
		if _, err := s.Control(svc.Stop); err != nil {
			return "", fmt.Errorf("stop %q: %w", name, err)
		}
		if err := waitState(svc.Stopped, 20*time.Second); err != nil {
			return "", err
		}
		return fmt.Sprintf("Service %s stopped", name), nil

	case "restart":
		st, err := s.Query()
		if err == nil && st.State != svc.Stopped {
			if _, err := s.Control(svc.Stop); err != nil {
				return "", fmt.Errorf("stop %q before restart: %w", name, err)
			}
			if err := waitState(svc.Stopped, 20*time.Second); err != nil {
				return "", err
			}
		}
		if err := s.Start(); err != nil {
			return "", fmt.Errorf("start %q after stop: %w", name, err)
		}
		if err := waitState(svc.Running, 20*time.Second); err != nil {
			return "", err
		}
		return fmt.Sprintf("Service %s restarted", name), nil

	default:
		return "", fmt.Errorf("unsupported service_op %q (expected start|stop|restart)", op)
	}
}

func listFilesystemRoots() []protocol.FileEntry {
	buf := make([]uint16, 256)
	n, _, _ := procGetLogicalDriveStrsW.Call(uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 {
		return []protocol.FileEntry{{Name: `C:\`, Path: `C:\`, IsDir: true, Mode: "drive"}}
	}
	var out []protocol.FileEntry
	start := 0
	for i := 0; i < int(n); i++ {
		if buf[i] == 0 {
			if i > start {
				root := windows.UTF16ToString(buf[start:i])
				rootPtr, _ := windows.UTF16PtrFromString(root)
				dtype, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
				if dtype == 2 || dtype == 3 || dtype == 4 || dtype == 5 {
					var freeBytes, totalBytes, totalFree uint64
					r1, _, _ := procGetDiskFreeSpaceExW.Call(
						uintptr(unsafe.Pointer(rootPtr)),
						uintptr(unsafe.Pointer(&freeBytes)),
						uintptr(unsafe.Pointer(&totalBytes)),
						uintptr(unsafe.Pointer(&totalFree)),
					)
					label := root
					if r1 != 0 && totalBytes > 0 {
						label = fmt.Sprintf("%s (%.1f GB free / %.1f GB)", root, float64(freeBytes)/(1024*1024*1024), float64(totalBytes)/(1024*1024*1024))
					}
					out = append(out, protocol.FileEntry{
						Name:      label,
						Path:      root,
						IsDir:     true,
						SizeBytes: int64(totalBytes),
						Mode:      "drive",
					})
				}
			}
			start = i + 1
		}
	}
	return out
}

func normalizePath(p string) string {
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "/", `\`)
	if len(p) == 2 && p[1] == ':' {
		return strings.ToUpper(p) + `\`
	}
	return filepath.Clean(p)
}

func computeParentPath(absPath string) string {
	clean := filepath.Clean(absPath)
	// If at drive root (e.g. "C:\"), parent is "" (drives list)
	if len(clean) <= 3 && strings.HasSuffix(clean, `:\`) {
		return ""
	}
	parent := filepath.Dir(clean)
	if parent == clean {
		return ""
	}
	return parent
}

func isProtectedPath(absPath string) bool {
	lower := strings.ToLower(strings.TrimRight(filepath.Clean(absPath), `\`))
	if len(lower) <= 2 && strings.HasSuffix(lower, ":") {
		return true
	}
	protected := []string{
		`c:\windows`,
		`c:\windows\system32`,
		`c:\program files`,
		`c:\program files (x86)`,
		`c:\program files\rmmagent`,
		`c:\programdata\rmmagent`,
		`c:\users`,
	}
	for _, p := range protected {
		if lower == p {
			return true
		}
	}
	return false
}
