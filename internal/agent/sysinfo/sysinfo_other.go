//go:build !windows

package sysinfo

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

func platformDetails() (osVersion string, totalRAMMB uint64, activeUser string, rustdeskID string) {
	return detectOSVersion(), detectTotalRAMMB(), detectActiveUser(), detectRustDeskID()
}

func detectOSVersion() string {
	data, err := os.ReadFile("/etc/os-release")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
			}
		}
	}
	return runtime.GOOS
}

func detectTotalRAMMB() uint64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					return kb / 1024
				}
			}
		}
	}
	return 0
}

func detectActiveUser() string {
	if u := strings.TrimSpace(os.Getenv("SUDO_USER")); u != "" {
		return u
	}
	return strings.TrimSpace(os.Getenv("USER"))
}

// parseRustDeskIDFromTOML extracts the peer ID from RustDesk's RustDesk.toml config.
func parseRustDeskIDFromTOML(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "peer-id") {
			continue
		}
		_, rest, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		if id := strings.Trim(strings.TrimSpace(rest), `"`); id != "" {
			return id
		}
	}
	return ""
}

func detectRustDeskID() string {
	home, err := os.UserHomeDir()
	candidates := []string{"/root/.config/rustdesk/RustDesk.toml"}
	if err == nil && home != "" {
		candidates = append([]string{filepath.Join(home, ".config", "rustdesk", "RustDesk.toml")}, candidates...)
	}
	for _, p := range candidates {
		if b, err := os.ReadFile(p); err == nil {
			if id := parseRustDeskIDFromTOML(string(b)); id != "" {
				return id
			}
		}
	}
	return ""
}
