//go:build windows

package terminal

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	procThreadAttributePseudoConsole = 0x00020016
)

var (
	modKernel32                       = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePseudoConsole           = modKernel32.NewProc("CreatePseudoConsole")
	procResizePseudoConsole           = modKernel32.NewProc("ResizePseudoConsole")
	procClosePseudoConsole            = modKernel32.NewProc("ClosePseudoConsole")
	procInitializeProcThreadAttrList  = modKernel32.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttribute     = modKernel32.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttributeList = modKernel32.NewProc("DeleteProcThreadAttributeList")
)

type conptySession struct {
	hPC        windows.Handle
	inWrite    windows.Handle
	outRead    windows.Handle
	procHandle windows.Handle
	closeOnce  sync.Once
	mu         sync.Mutex
	closed     bool
}

func packCoord(cols, rows int) uintptr {
	if cols < 20 {
		cols = 20
	}
	if cols > 400 {
		cols = 400
	}
	if rows < 5 {
		rows = 5
	}
	if rows > 160 {
		rows = 160
	}
	return uintptr(uint32(uint16(cols)) | (uint32(uint16(rows)) << 16))
}

func resolveShellCommandLine(shell string) (string, error) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "", "powershell":
		exe := filepath.Join(sysRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`)
		return fmt.Sprintf(`"%s" -NoLogo`, exe), nil
	case "cmd":
		exe := filepath.Join(sysRoot, `System32\cmd.exe`)
		return fmt.Sprintf(`"%s"`, exe), nil
	case "pwsh":
		if p, err := exec.LookPath("pwsh.exe"); err == nil {
			return fmt.Sprintf(`"%s" -NoLogo`, p), nil
		}
		candidates := []string{
			`C:\Program Files\PowerShell\7\pwsh.exe`,
			`C:\Program Files\PowerShell\7-preview\pwsh.exe`,
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				return fmt.Sprintf(`"%s" -NoLogo`, c), nil
			}
		}
		if matches, _ := filepath.Glob(`C:\Program Files\WindowsApps\Microsoft.PowerShell*\pwsh.exe`); len(matches) > 0 {
			return fmt.Sprintf(`"%s" -NoLogo`, matches[len(matches)-1]), nil
		}
		return "", fmt.Errorf("PowerShell 7 (pwsh.exe) is not installed on this endpoint")
	default:
		return "", fmt.Errorf("shell %q is not supported on Windows", shell)
	}
}

func startPlatformPTY(
	_ context.Context,
	_ string,
	shell string,
	cols, rows int,
	onOutput func([]byte),
	onClosed func(exitCode int, errMsg string),
) (ptySession, error) {
	if err := procCreatePseudoConsole.Find(); err != nil {
		return nil, fmt.Errorf("ConPTY (CreatePseudoConsole) unavailable on this Windows build: %w", err)
	}
	cmdLine, err := resolveShellCommandLine(shell)
	if err != nil {
		return nil, err
	}

	var ptyInRead, ptyInWrite windows.Handle
	if err := windows.CreatePipe(&ptyInRead, &ptyInWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("create pty stdin pipe: %w", err)
	}
	var ptyOutRead, ptyOutWrite windows.Handle
	if err := windows.CreatePipe(&ptyOutRead, &ptyOutWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		return nil, fmt.Errorf("create pty stdout pipe: %w", err)
	}

	var hPC windows.Handle
	hr, _, _ := procCreatePseudoConsole.Call(
		packCoord(cols, rows),
		uintptr(ptyInRead),
		uintptr(ptyOutWrite),
		0,
		uintptr(unsafe.Pointer(&hPC)),
	)
	// ConPTY duplicates ptyInRead & ptyOutWrite; close our copies immediately so EOF propagates cleanly on exit.
	_ = windows.CloseHandle(ptyInRead)
	_ = windows.CloseHandle(ptyOutWrite)
	if hr != 0 {
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("CreatePseudoConsole failed: HRESULT 0x%08X", uint32(hr))
	}

	// Build PROC_THREAD_ATTRIBUTE_LIST with PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE.
	var attrSize uintptr
	_, _, _ = procInitializeProcThreadAttrList.Call(0, 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if attrSize == 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hPC))
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("InitializeProcThreadAttributeList size probe returned 0")
	}
	attrBuf := make([]byte, attrSize)
	attrPtr := unsafe.Pointer(&attrBuf[0])

	r1, _, callErr := procInitializeProcThreadAttrList.Call(uintptr(attrPtr), 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if r1 == 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hPC))
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("InitializeProcThreadAttributeList: %w", callErr)
	}
	defer func() { _, _, _ = procDeleteProcThreadAttributeList.Call(uintptr(attrPtr)) }()

	// NOTE: Win32 ConPTY requires passing the HPCON handle value directly as lpValue, NOT &hPC.
	r1, _, callErr = procUpdateProcThreadAttribute.Call(
		uintptr(attrPtr),
		0,
		procThreadAttributePseudoConsole,
		uintptr(hPC),
		unsafe.Sizeof(hPC),
		0,
		0,
	)
	if r1 == 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hPC))
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("UpdateProcThreadAttribute(PSEUDOCONSOLE): %w", callErr)
	}

	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = (*windows.ProcThreadAttributeList)(attrPtr)

	cmdUTF16, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hPC))
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, err
	}
	workDirUTF16, _ := windows.UTF16PtrFromString(`C:\`)

	var pi windows.ProcessInformation
	err = windows.CreateProcess(
		nil,
		cmdUTF16,
		nil,
		nil,
		false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		nil,
		workDirUTF16,
		&si.StartupInfo,
		&pi,
	)
	if err != nil {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hPC))
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("CreateProcess(ConPTY): %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)

	sess := &conptySession{
		hPC:        hPC,
		inWrite:    ptyInWrite,
		outRead:    ptyOutRead,
		procHandle: pi.Process,
	}

	// Reader goroutine streams ConPTY VT output directly to WebSocket.
	go func() {
		buf := make([]byte, 8192)
		for {
			var n uint32
			err := windows.ReadFile(sess.outRead, buf, &n, nil)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				onOutput(chunk)
			}
			if err != nil {
				break
			}
		}
	}()

	// Waiter goroutine reports process exit and cleans up ConPTY handles.
	go func() {
		_, _ = windows.WaitForSingleObject(sess.procHandle, windows.INFINITE)
		var code uint32
		_ = windows.GetExitCodeProcess(sess.procHandle, &code)
		_ = sess.Close()
		onClosed(int(code), "")
	}()

	return sess, nil
}

func (s *conptySession) Write(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.inWrite == 0 {
		return fmt.Errorf("terminal session closed")
	}
	for len(data) > 0 {
		var n uint32
		if err := windows.WriteFile(s.inWrite, data, &n, nil); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (s *conptySession) Resize(cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.hPC == 0 {
		return nil
	}
	hr, _, _ := procResizePseudoConsole.Call(uintptr(s.hPC), packCoord(cols, rows))
	if hr != 0 {
		return fmt.Errorf("ResizePseudoConsole failed: HRESULT 0x%08X", uint32(hr))
	}
	return nil
}

func (s *conptySession) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		hPC := s.hPC
		inWrite := s.inWrite
		outRead := s.outRead
		proc := s.procHandle
		s.hPC = 0
		s.inWrite = 0
		s.outRead = 0
		s.procHandle = 0
		s.mu.Unlock()

		if inWrite != 0 {
			_ = windows.CloseHandle(inWrite)
		}
		if hPC != 0 {
			_, _, _ = procClosePseudoConsole.Call(uintptr(hPC))
		}
		if proc != 0 {
			_ = windows.TerminateProcess(proc, 0)
			_ = windows.CloseHandle(proc)
		}
		if outRead != 0 {
			_ = windows.CloseHandle(outRead)
		}
	})
	return nil
}
