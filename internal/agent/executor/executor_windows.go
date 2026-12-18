//go:build windows

package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modWtsapi32                 = windows.NewLazySystemDLL("wtsapi32.dll")
	modUserenv                  = windows.NewLazySystemDLL("userenv.dll")
	procWTSGetActiveConsoleSess = modKernel32Proc("WTSGetActiveConsoleSessionId")
	procWTSEnumerateSessionsW   = modWtsapi32.NewProc("WTSEnumerateSessionsW")
	procWTSFreeMemory           = modWtsapi32.NewProc("WTSFreeMemory")
	procCreateEnvironmentBlock  = modUserenv.NewProc("CreateEnvironmentBlock")
	procDestroyEnvironmentBlock = modUserenv.NewProc("DestroyEnvironmentBlock")

	// spawnMu serializes inheritable pipe handle creation + CreateProcess so concurrent jobs never leak pipe handles.
	spawnMu         sync.Mutex
	stagingInitOnce sync.Once
)

func modKernel32Proc(name string) *windows.LazyProc {
	return windows.NewLazySystemDLL("kernel32.dll").NewProc(name)
}

type wtsSessionInfo struct {
	SessionID      uint32
	WinStationName *uint16
	State          uint32
}

const wtsActive = 0

func prepareStagingRoot(runAs string) (string, error) {
	if runAs != "active_user" {
		return "", nil
	}
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	root := filepath.Join(pd, "RMMAgent", "work")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	stagingInitOnce.Do(func() {
		grantUsersReadAccess(root)
	})
	return root, nil
}

func resolveShellInvocation(shell, scriptPath string, extraArgs []string) (string, []string, error) {
	switch shell {
	case "pwsh":
		exe, err := findPwsh()
		if err != nil {
			return "", nil, err
		}
		args := []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptPath}
		return exe, append(args, extraArgs...), nil

	case "powershell":
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		exe := filepath.Join(sysRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`)
		args := []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptPath}
		return exe, append(args, extraArgs...), nil

	case "cmd":
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		exe := filepath.Join(sysRoot, `System32\cmd.exe`)
		args := []string{"/d", "/c", scriptPath}
		return exe, append(args, extraArgs...), nil

	default:
		return "", nil, fmt.Errorf("shell %q is not supported on Windows endpoints", shell)
	}
}

func findPwsh() (string, error) {
	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		return p, nil
	}
	candidates := []string{
		`C:\Program Files\PowerShell\7\pwsh.exe`,
		`C:\Program Files\PowerShell\7-preview\pwsh.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	if matches, _ := filepath.Glob(`C:\Program Files\WindowsApps\Microsoft.PowerShell*\pwsh.exe`); len(matches) > 0 {
		return matches[len(matches)-1], nil
	}
	return "", errors.New("PowerShell 7 (pwsh.exe) is not installed on this endpoint")
}

func RunIsolatedCommand(ctx context.Context, spec CommandSpec, onChunk OutputCallback) (int, error) {
	jobHandle, err := createKillOnCloseJobObject()
	if err != nil {
		return -1, fmt.Errorf("create Windows Job Object: %w", err)
	}
	var jobClosed bool
	closeJob := func() {
		if !jobClosed {
			jobClosed = true
			_ = windows.CloseHandle(jobHandle)
		}
	}
	defer closeJob()

	if spec.RunAs == "active_user" && spec.WorkDir != "" {
		grantUsersReadAccess(spec.WorkDir)
	}

	stdoutR, stderrR, pi, spawnErr := spawnProcessLocked(spec)
	if spawnErr != nil {
		return -1, spawnErr
	}
	defer func() { _ = windows.CloseHandle(pi.Process) }()
	defer func() { _ = windows.CloseHandle(pi.Thread) }()

	if err := windows.AssignProcessToJobObject(jobHandle, pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = stdoutR.Close()
		_ = stderrR.Close()
		return -1, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = stdoutR.Close()
		_ = stderrR.Close()
		return -1, fmt.Errorf("ResumeThread: %w", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		streamPipe(stdoutR, "stdout", onChunk)
	}()
	go func() {
		defer wg.Done()
		streamPipe(stderrR, "stderr", onChunk)
	}()

	waitDone := make(chan error, 1)
	go func() {
		_, werr := windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		waitDone <- werr
	}()

	select {
	case <-ctx.Done():
		closeJob()
		<-waitDone //nolint:errcheck // job was terminated after context cancellation
		_ = stdoutR.Close()
		_ = stderrR.Close()
		wg.Wait()
		return -1, ctx.Err()

	case werr := <-waitDone:
		wg.Wait()
		if werr != nil {
			return -1, werr
		}
		var code uint32
		if err := windows.GetExitCodeProcess(pi.Process, &code); err != nil {
			return -1, err
		}
		return int(int32(code)), nil
	}
}

func spawnProcessLocked(spec CommandSpec) (*os.File, *os.File, windows.ProcessInformation, error) {
	spawnMu.Lock()
	defer spawnMu.Unlock()

	var pi windows.ProcessInformation
	stdoutR, stdoutW, err := createInheritablePipe()
	if err != nil {
		return nil, nil, pi, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrR, stderrW, err := createInheritablePipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = windows.CloseHandle(stdoutW)
		return nil, nil, pi, fmt.Errorf("create stderr pipe: %w", err)
	}

	var workDirPtr *uint16
	if spec.WorkDir != "" {
		workDirPtr, _ = windows.UTF16PtrFromString(spec.WorkDir)
	}

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	si.ShowWindow = windows.SW_HIDE
	si.StdOutput = stdoutW
	si.StdErr = stderrW
	si.StdInput = 0

	creationFlags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT)

	if spec.RunAs == "active_user" {
		err = spawnAsActiveUser(spec.ExePath, spec.Args, workDirPtr, spec.Env, creationFlags, &si, &pi)
	} else {
		cmdLineUTF16, uerr := windows.UTF16PtrFromString(buildCmdLine(spec.ExePath, spec.Args))
		if uerr != nil {
			err = uerr
		} else {
			envBlock := buildUnicodeEnvBlock(os.Environ(), spec.Env)
			err = windows.CreateProcess(
				nil,
				cmdLineUTF16,
				nil,
				nil,
				true,
				creationFlags,
				&envBlock[0],
				workDirPtr,
				&si,
				&pi,
			)
		}
	}

	_ = windows.CloseHandle(stdoutW)
	_ = windows.CloseHandle(stderrW)

	if err != nil {
		_ = stdoutR.Close()
		_ = stderrR.Close()
		return nil, nil, pi, fmt.Errorf("launch process (%s): %w", spec.ExePath, err)
	}
	return stdoutR, stderrR, pi, nil
}

func createKillOnCloseJobObject() (windows.Handle, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func createInheritablePipe() (readFile *os.File, writeHandle windows.Handle, err error) {
	var rH, wH windows.Handle
	sa := windows.SecurityAttributes{
		Length:        uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		InheritHandle: 1,
	}
	if err := windows.CreatePipe(&rH, &wH, &sa, 0); err != nil {
		return nil, 0, err
	}
	if err := windows.SetHandleInformation(rH, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
		_ = windows.CloseHandle(rH)
		_ = windows.CloseHandle(wH)
		return nil, 0, err
	}
	return os.NewFile(uintptr(rH), "pipe"), wH, nil
}

func spawnAsActiveUser(
	exePath string,
	args []string,
	workDirPtr *uint16,
	extraEnv map[string]string,
	creationFlags uint32,
	si *windows.StartupInfo,
	pi *windows.ProcessInformation,
) error {
	sessID, err := findActiveUserSession()
	if err != nil {
		return err
	}

	var userToken windows.Token
	err = windows.WTSQueryUserToken(sessID, &userToken)
	if err != nil {
		var curSess uint32
		if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &curSess) == nil && curSess == sessID {
			cmdLineUTF16, _ := windows.UTF16PtrFromString(buildCmdLine(exePath, args))
			envBlock := buildUnicodeEnvBlock(os.Environ(), extraEnv)
			return windows.CreateProcess(nil, cmdLineUTF16, nil, nil, true, creationFlags, &envBlock[0], workDirPtr, si, pi)
		}
		return fmt.Errorf("WTSQueryUserToken(session=%d): %w", sessID, err)
	}
	defer func() { _ = userToken.Close() }()

	var primaryToken windows.Token
	err = windows.DuplicateTokenEx(
		userToken,
		windows.MAXIMUM_ALLOWED,
		nil,
		windows.SecurityImpersonation,
		windows.TokenPrimary,
		&primaryToken,
	)
	if err != nil {
		return fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer func() { _ = primaryToken.Close() }()

	baseEnv := readUserEnvironment(primaryToken)
	resolvedExe := resolveMSIXUserAlias(exePath, baseEnv)
	cmdLineUTF16, err := windows.UTF16PtrFromString(buildCmdLine(resolvedExe, args))
	if err != nil {
		return err
	}

	envBlock := buildUnicodeEnvBlock(baseEnv, extraEnv)
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si.Desktop = desktop

	return windows.CreateProcessAsUser(
		primaryToken,
		nil,
		cmdLineUTF16,
		nil,
		nil,
		true,
		creationFlags,
		&envBlock[0],
		workDirPtr,
		si,
		pi,
	)
}

func resolveMSIXUserAlias(exePath string, userEnv []string) string {
	if !strings.Contains(strings.ToLower(exePath), `\windowsapps\`) {
		return exePath
	}
	var localAppData string
	for _, kv := range userEnv {
		if idx := strings.IndexByte(kv, '='); idx > 0 && strings.EqualFold(kv[:idx], "LOCALAPPDATA") {
			localAppData = kv[idx+1:]
			break
		}
	}
	if localAppData == "" {
		return exePath
	}
	alias := filepath.Join(localAppData, "Microsoft", "WindowsApps", filepath.Base(exePath))
	if _, err := os.Stat(alias); err == nil {
		return alias
	}
	return exePath
}

func findActiveUserSession() (uint32, error) {
	var pSessionInfo *wtsSessionInfo
	var count uint32
	r1, _, _ := procWTSEnumerateSessionsW.Call(
		0,
		0,
		1,
		uintptr(unsafe.Pointer(&pSessionInfo)),
		uintptr(unsafe.Pointer(&count)),
	)
	if r1 != 0 && pSessionInfo != nil {
		defer func() { _, _, _ = procWTSFreeMemory.Call(uintptr(unsafe.Pointer(pSessionInfo))) }()
		sessions := unsafe.Slice(pSessionInfo, count)
		for _, s := range sessions {
			if s.State == wtsActive && s.SessionID != 0 {
				return s.SessionID, nil
			}
		}
	}
	rConsole, _, _ := procWTSGetActiveConsoleSess.Call()
	if uint32(rConsole) != 0xFFFFFFFF && uint32(rConsole) != 0 {
		return uint32(rConsole), nil
	}
	return 0, errors.New("no active logged-in Windows user session found")
}

func readUserEnvironment(tok windows.Token) []string {
	var block *uint16
	r1, _, _ := procCreateEnvironmentBlock.Call(
		uintptr(unsafe.Pointer(&block)),
		uintptr(tok),
		0,
	)
	if r1 == 0 || block == nil {
		return os.Environ()
	}
	defer func() { _, _, _ = procDestroyEnvironmentBlock.Call(uintptr(unsafe.Pointer(block))) }()

	var out []string
	p := block
	for {
		s := windows.UTF16PtrToString(p)
		if s == "" {
			break
		}
		out = append(out, s)
		u16, err := syscall.UTF16FromString(s)
		if err != nil {
			break
		}
		p = (*uint16)(unsafe.Add(unsafe.Pointer(p), uintptr(len(u16))*2))
	}
	return out
}

func grantUsersReadAccess(dir string) {
	cmd := exec.Command("icacls.exe", dir, "/grant", "*S-1-5-32-545:(OI)(CI)(RX)", "/Q")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func buildCmdLine(exe string, args []string) string {
	isMsiexec := strings.EqualFold(filepath.Base(exe), "msiexec.exe")
	var b strings.Builder
	b.WriteString(syscall.EscapeArg(exe))
	for _, a := range args {
		b.WriteByte(' ')
		if isMsiexec && isMSIPublicProperty(a) {
			b.WriteString(formatMSIProperty(a))
		} else {
			b.WriteString(syscall.EscapeArg(a))
		}
	}
	return b.String()
}

// isMSIPublicProperty detects Windows Installer public property tokens (UPPERCASE_KEY=value).
func isMSIPublicProperty(arg string) bool {
	eq := strings.IndexByte(arg, '=')
	if eq <= 0 {
		return false
	}
	key := arg[:eq]
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// formatMSIProperty quotes MSI property values as KEY="value" (escaping inner " as "") rather than "KEY=value",
// preventing msiexec error 1639 when parameter values contain spaces.
func formatMSIProperty(arg string) string {
	eq := strings.IndexByte(arg, '=')
	key, val := arg[:eq], arg[eq+1:]
	if strings.ContainsAny(val, " \t\"") {
		return key + `="` + strings.ReplaceAll(val, `"`, `""`) + `"`
	}
	return key + "=" + val
}

func buildUnicodeEnvBlock(base []string, extra map[string]string) []uint16 {
	merged := make([]string, 0, len(base)+len(extra))
	overridden := make(map[string]bool, len(extra))
	for k := range extra {
		overridden[strings.ToUpper(k)] = true
	}
	for _, entry := range base {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			if overridden[strings.ToUpper(entry[:idx])] {
				continue
			}
		}
		merged = append(merged, entry)
	}
	for k, v := range extra {
		merged = append(merged, k+"="+v)
	}

	var u16 []uint16
	for _, entry := range merged {
		enc, err := syscall.UTF16FromString(entry)
		if err == nil {
			u16 = append(u16, enc...)
		}
	}
	u16 = append(u16, 0)
	return u16
}

func streamPipe(r io.ReadCloser, streamName string, onChunk OutputCallback) {
	defer func() { _ = r.Close() }()
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 && onChunk != nil {
			onChunk(streamName, string(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}
