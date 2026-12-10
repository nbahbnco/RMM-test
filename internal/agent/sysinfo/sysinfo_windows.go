//go:build windows

package sysinfo

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modKernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	modWtsapi32                 = windows.NewLazySystemDLL("wtsapi32.dll")
	procGlobalMemoryStatusEx    = modKernel32.NewProc("GlobalMemoryStatusEx")
	procWTSGetActiveConsoleSess = modKernel32.NewProc("WTSGetActiveConsoleSessionId")
	procWTSQuerySessionInfoW    = modWtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory           = modWtsapi32.NewProc("WTSFreeMemory")
)

const (
	wtsUserName   = 5
	wtsDomainName = 7
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func platformDetails() (osVersion string, totalRAMMB uint64, activeUser string, rustdeskID string) {
	osVersion = readWindowsOSVersion()
	totalRAMMB = readTotalRAMMB()
	activeUser = ActiveConsoleUsername()
	rustdeskID = readRustDeskID()
	return
}

func readWindowsOSVersion() string {
	ver := windows.RtlGetVersion()
	productName := "Windows"
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if pn, _, err := k.GetStringValue("ProductName"); err == nil && pn != "" {
			// Windows 11 keeps "Windows 10" in ProductName for legacy compat even on build >= 22000; fix accurately!
			if ver.BuildNumber >= 22000 && strings.Contains(pn, "Windows 10") {
				pn = strings.Replace(pn, "Windows 10", "Windows 11", 1)
			}
			productName = pn
		}
	}
	return fmt.Sprintf("%s (%d.%d.%d)", productName, ver.MajorVersion, ver.MinorVersion, ver.BuildNumber)
}

func readTotalRAMMB() uint64 {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return 0
	}
	return ms.TotalPhys / (1024 * 1024)
}

// ActiveConsoleSessionID returns the active interactive console session ID (or 0xFFFFFFFF if none).
func ActiveConsoleSessionID() uint32 {
	r1, _, _ := procWTSGetActiveConsoleSess.Call()
	return uint32(r1)
}

// ActiveConsoleUsername queries WTS for DOMAIN\Username logged into the physical/console session.
func ActiveConsoleUsername() string {
	sid := ActiveConsoleSessionID()
	if sid == 0xFFFFFFFF {
		return ""
	}
	user := queryWTSString(sid, wtsUserName)
	if user == "" {
		return ""
	}
	domain := queryWTSString(sid, wtsDomainName)
	if domain != "" {
		return domain + `\` + user
	}
	return user
}

func queryWTSString(sessionID uint32, infoClass uint32) string {
	var buf *uint16
	var bytesReturned uint32
	r1, _, _ := procWTSQuerySessionInfoW.Call(
		0, // WTS_CURRENT_SERVER_HANDLE
		uintptr(sessionID),
		uintptr(infoClass),
		uintptr(unsafe.Pointer(&buf)),
		uintptr(unsafe.Pointer(&bytesReturned)),
	)
	if r1 == 0 || buf == nil {
		return ""
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	return windows.UTF16PtrToString(buf)
}

func readRustDeskID() string {
	const rdExe = `C:\Program Files\RustDesk\rustdesk.exe`
	if _, err := os.Stat(rdExe); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, rdExe, "--get-id")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}
