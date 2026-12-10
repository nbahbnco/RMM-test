//go:build !windows

package backstage

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/ivan/rmm/pkg/protocol"
)

func listProcesses(_ context.Context) ([]protocol.ProcessInfo, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []protocol.ProcessInfo
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		pidVal, err := strconv.Atoi(de.Name())
		if err != nil || pidVal <= 0 {
			continue
		}
		statusBytes, err := os.ReadFile(filepath.Join("/proc", de.Name(), "status"))
		if err != nil {
			continue
		}
		info := protocol.ProcessInfo{PID: uint32(pidVal)}
		for _, line := range strings.Split(string(statusBytes), "\n") {
			if strings.HasPrefix(line, "Name:") {
				info.Name = strings.TrimSpace(strings.TrimPrefix(line, "Name:"))
			} else if strings.HasPrefix(line, "PPid:") {
				if v, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:"))); err == nil && v >= 0 {
					info.PPID = uint32(v)
				}
			} else if strings.HasPrefix(line, "Threads:") {
				if v, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Threads:"))); err == nil && v >= 0 {
					info.Threads = uint32(v)
				}
			} else if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
						info.MemoryMB = math.Round((kb/1024.0)*10) / 10
					}
				}
			}
		}
		if exe, err := os.Readlink(filepath.Join("/proc", de.Name(), "exe")); err == nil {
			info.ExePath = exe
		}
		out = append(out, info)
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
	if pid <= 1 {
		return fmt.Errorf("refusing to terminate protected PID %d", pid)
	}
	if int(pid) == os.Getpid() {
		return fmt.Errorf("refusing to terminate the rmm-agent process itself (PID %d)", pid)
	}
	return syscall.Kill(int(pid), syscall.SIGKILL)
}

func listServices(ctx context.Context) ([]protocol.ServiceInfo, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return []protocol.ServiceInfo{}, nil
	}
	cmd := exec.CommandContext(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend")
	b, err := cmd.Output()
	if err != nil {
		return []protocol.ServiceInfo{}, nil
	}
	var out []protocol.ServiceInfo
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		name := strings.TrimSuffix(fields[0], ".service")
		status := "stopped"
		if fields[2] == "active" || fields[3] == "running" {
			status = "running"
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		out = append(out, protocol.ServiceInfo{
			Name:        name,
			DisplayName: desc,
			Status:      status,
			StartType:   "systemd",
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
	if op != "start" && op != "stop" && op != "restart" {
		return "", fmt.Errorf("unsupported service_op %q", op)
	}
	cmd := exec.CommandContext(ctx, "systemctl", op, name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("systemctl %s %s: %v (%s)", op, name, err, strings.TrimSpace(string(out)))
	}
	return fmt.Sprintf("Service %s %sed", name, op), nil
}

func listFilesystemRoots() []protocol.FileEntry {
	return []protocol.FileEntry{
		{Name: "/", Path: "/", IsDir: true, Mode: "root"},
	}
}

func normalizePath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

func computeParentPath(absPath string) string {
	clean := filepath.Clean(absPath)
	if clean == "/" {
		return ""
	}
	return filepath.Dir(clean)
}

func isProtectedPath(absPath string) bool {
	clean := filepath.Clean(absPath)
	switch clean {
	case "/", "/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/proc", "/root", "/sbin", "/sys", "/usr", "/var":
		return true
	}
	return false
}
