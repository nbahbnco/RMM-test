//go:build windows

package updater

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const defaultServiceName = "RMMAgent"

func triggerPlatformSwap(curExe, slotB, slotA, stateDir, targetVersion string, emit func(string)) error {
	stageDir := filepath.Join(stateDir, "staging")
	_ = os.MkdirAll(stageDir, 0o700)
	helperExe := filepath.Join(stageDir, "rmm-updater.exe")

	// Copy the verified Slot B binary as a standalone detached updater helper so targetExe can be overwritten cleanly.
	if err := copyFile(slotB, helperExe); err != nil {
		return fmt.Errorf("stage updater helper: %w", err)
	}

	cmdLine := fmt.Sprintf(
		`"%s" apply-update --target "%s" --slot-b "%s" --slot-a "%s" --state-dir "%s" --service "%s" --version "%s"`,
		helperExe, curExe, slotB, slotA, stateDir, defaultServiceName, targetVersion,
	)

	cmdUTF16, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return err
	}
	dirUTF16, _ := windows.UTF16PtrFromString(stageDir)

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation

	flags := uint32(windows.DETACHED_PROCESS | windows.CREATE_NO_WINDOW | windows.CREATE_BREAKAWAY_FROM_JOB | windows.CREATE_UNICODE_ENVIRONMENT)
	err = windows.CreateProcess(nil, cmdUTF16, nil, nil, false, flags, nil, dirUTF16, &si, &pi)
	if err != nil {
		// Fallback without CREATE_BREAKAWAY_FROM_JOB in case parent token disallows breakaway.
		flags = uint32(windows.DETACHED_PROCESS | windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT)
		err = windows.CreateProcess(nil, cmdUTF16, nil, nil, false, flags, nil, dirUTF16, &si, &pi)
	}
	if err != nil {
		return fmt.Errorf("spawn detached A/B updater: %w", err)
	}
	pid := pi.ProcessId
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)

	emit(fmt.Sprintf("[self-update] spawned detached A/B updater (PID %d); service will swap to v%s with 45s automatic rollback protection.", pid, targetVersion))
	return nil
}

// ApplyUpdate executes in the detached helper process: stops RMMAgent, saves Slot A backup, promotes Slot B,
// starts RMMAgent, and verifies live mTLS reconnect via healthy.json — rolling back to Slot A on any failure.
func ApplyUpdate(targetExe, slotB, slotA, stateDir, serviceName, targetVersion string) error {
	if serviceName == "" {
		serviceName = defaultServiceName
	}
	logPath := filepath.Join(stateDir, "updater.log")
	logf := func(format string, args ...any) {
		line := fmt.Sprintf("%s [A/B-updater] %s\r\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
	}

	logf("starting A/B self-update to v%s (target=%s)", targetVersion, targetExe)
	// Allow the currently running agent 2 seconds to deliver its job.result frame to the control plane.
	time.Sleep(2 * time.Second)

	m, err := mgr.Connect()
	if err != nil {
		logf("ERROR: SCM connect failed: %v", err)
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(serviceName)
	if err != nil {
		logf("ERROR: open service %s failed: %v", serviceName, err)
		return err
	}
	defer func() { _ = s.Close() }()

	// 1. Stop RMMAgent gracefully.
	if err := stopServiceWait(s, 25*time.Second); err != nil {
		logf("ERROR: stop service failed: %v", err)
		return err
	}
	logf("service %s stopped", serviceName)

	// 2. Snapshot current working binary into Slot A backup.
	if err := copyFile(targetExe, slotA); err != nil {
		logf("ERROR: backup to Slot A (%s) failed: %v", slotA, err)
		_ = s.Start()
		return err
	}
	logf("saved rollback backup to Slot A (%s)", slotA)

	rollback := func(reason string) error {
		logf("ROLLBACK TRIGGERED: %s", reason)
		_ = stopServiceWait(s, 15*time.Second)
		if err := copyFileWithRetry(slotA, targetExe, 10); err != nil {
			logf("CRITICAL: rollback restore from Slot A failed: %v", err)
			return fmt.Errorf("rollback failed: %w", err)
		}
		if err := s.Start(); err != nil {
			logf("CRITICAL: restart after rollback failed: %v", err)
			return fmt.Errorf("restart after rollback failed: %w", err)
		}
		logf("rollback to Slot A completed and %s restarted", serviceName)
		return fmt.Errorf("update rolled back: %s", reason)
	}

	// 3. Promote Slot B -> active target executable.
	swapStart := time.Now().UTC()
	if err := copyFileWithRetry(slotB, targetExe, 15); err != nil {
		return rollback(fmt.Sprintf("promote Slot B failed: %v", err))
	}
	logf("promoted Slot B -> %s; starting service...", targetExe)

	// 4. Start RMMAgent and verify live mTLS health within 45 seconds.
	if err := s.Start(); err != nil {
		return rollback(fmt.Sprintf("StartService failed: %v", err))
	}

	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(1500 * time.Millisecond)
		st, err := s.Query()
		if err == nil && st.State == svc.Stopped {
			return rollback("new agent binary exited unexpectedly during startup health check")
		}
		if hm, err := ReadHealthy(stateDir); err == nil {
			if strings.EqualFold(hm.Version, targetVersion) && hm.UpdatedAt.After(swapStart) {
				logf("HEALTH CHECK PASSED: v%s live & mTLS-connected (PID %d)", hm.Version, hm.PID)
				_ = os.Remove(slotB)
				return nil
			}
		}
	}

	return rollback(fmt.Sprintf("timed out waiting 45s for v%s mTLS health confirmation", targetVersion))
}

// EnsureWatchdog configures native Windows SCM Failure Recovery actions (5s / 15s / 30s auto-restart)
// and installs an idempotent 5-minute SYSTEM Scheduled Task ('RMMAgentWatchdog') for deadlock & corruption recovery.
func EnsureWatchdog(exePath, stateDir string) error {
	if exePath == "" {
		if p, err := os.Executable(); err == nil {
			exePath = p
		}
	}

	// 1. Configure Windows SCM Service Recovery Actions.
	if m, err := mgr.Connect(); err == nil {
		defer func() { _ = m.Disconnect() }()
		if s, err := m.OpenService(defaultServiceName); err == nil {
			defer func() { _ = s.Close() }()
			actions := []mgr.RecoveryAction{
				{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
				{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
				{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
			}
			_ = s.SetRecoveryActions(actions, 86400) // reset failure count after 24h
			_ = s.SetRecoveryActionsOnNonCrashFailures(true)
		}
	}

	// 2. Register idempotent 5-minute SYSTEM Scheduled Task Watchdog.
	if exePath != "" {
		taskCmd := fmt.Sprintf(`"%s" watchdog --dir "%s"`, exePath, stateDir)
		cmd := exec.Command("schtasks.exe",
			"/Create", "/F",
			"/SC", "MINUTE", "/MO", "5",
			"/RU", "SYSTEM",
			"/RL", "HIGHEST",
			"/TN", "RMMAgentWatchdog",
			"/TR", taskCmd,
		)
		_ = cmd.Run()
	}
	return nil
}

// RunWatchdogCheck verifies the RMMAgent Windows Service is alive, uncorrupted, and healthy.
func RunWatchdogCheck(stateDir, serviceName string) error {
	if serviceName == "" {
		serviceName = defaultServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	cfg, err := s.Config()
	if err != nil {
		return err
	}
	if cfg.StartType == mgr.StartDisabled {
		return nil
	}

	// If active binary was somehow removed but Slot A exists, restore it immediately.
	exePath := extractExePath(cfg.BinaryPathName)
	if exePath != "" {
		if _, err := os.Stat(exePath); os.IsNotExist(err) {
			slotA := filepath.Join(filepath.Dir(exePath), "rmm-agent.exe.slot_a")
			if _, errA := os.Stat(slotA); errA == nil {
				_ = copyFile(slotA, exePath)
			}
		}
	}

	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State == svc.Stopped {
		return s.Start()
	}
	// If running, check whether healthy.json has gone stale (>20 minutes -> likely hung/deadlocked).
	if st.State == svc.Running && stateDir != "" {
		if hm, err := ReadHealthy(stateDir); err == nil && time.Since(hm.UpdatedAt) > 20*time.Minute {
			_ = stopServiceWait(s, 15*time.Second)
			return s.Start()
		}
	}
	return nil
}

func stopServiceWait(s *mgr.Service, timeout time.Duration) error {
	st, err := s.Query()
	if err == nil && st.State == svc.Stopped {
		return nil
	}
	_, _ = s.Control(svc.Stop)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st, err := s.Query()
		if err == nil && st.State == svc.Stopped {
			return nil
		}
		time.Sleep(350 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for service to stop")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyFileWithRetry(src, dst string, attempts int) error {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := copyFile(src, dst); err == nil {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return lastErr
}

func extractExePath(binPath string) string {
	binPath = strings.TrimSpace(binPath)
	if strings.HasPrefix(binPath, `"`) {
		if end := strings.Index(binPath[1:], `"`); end >= 0 {
			return binPath[1 : 1+end]
		}
	}
	fields := strings.Fields(binPath)
	if len(fields) > 0 {
		return fields[0]
	}
	return ""
}
