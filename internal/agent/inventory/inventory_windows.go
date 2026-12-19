//go:build windows

package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

var (
	modKernel32              = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemTimes       = modKernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetLogicalDriveStrsW = modKernel32.NewProc("GetLogicalDriveStringsW")
	procGetDriveTypeW        = modKernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceExW  = modKernel32.NewProc("GetDiskFreeSpaceExW")
	procGetTickCount64       = modKernel32.NewProc("GetTickCount64")
)

const driveFixed = 3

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

type platformSamplerState struct {
	mu          sync.Mutex
	hasPrevCPU  bool
	prevIdle    uint64
	prevKernel  uint64
	prevUser    uint64
	lastEvtPoll time.Time
	lastEvtTime time.Time
}

func filetimeToUint64(ft windows.Filetime) uint64 {
	return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
}

func readSystemTimes() (idle, kernel, user uint64, ok bool) {
	var ftIdle, ftKernel, ftUser windows.Filetime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&ftIdle)),
		uintptr(unsafe.Pointer(&ftKernel)),
		uintptr(unsafe.Pointer(&ftUser)),
	)
	if r1 == 0 {
		return 0, 0, 0, false
	}
	return filetimeToUint64(ftIdle), filetimeToUint64(ftKernel), filetimeToUint64(ftUser), true
}

func (s *Sampler) sampleCPUPercent() float64 {
	idle, kernel, user, ok := readSystemTimes()
	if !ok {
		return 0
	}

	s.state.mu.Lock()
	defer s.state.mu.Unlock()

	if !s.state.hasPrevCPU {
		s.state.prevIdle = idle
		s.state.prevKernel = kernel
		s.state.prevUser = user
		s.state.hasPrevCPU = true
		// Brief 150ms sample on first tick so the initial value is non-zero and accurate.
		time.Sleep(150 * time.Millisecond)
		idle2, kernel2, user2, ok2 := readSystemTimes()
		if !ok2 {
			return 0
		}
		idle, kernel, user = idle2, kernel2, user2
	}

	dIdle := idle - s.state.prevIdle
	dKernel := kernel - s.state.prevKernel
	dUser := user - s.state.prevUser
	s.state.prevIdle = idle
	s.state.prevKernel = kernel
	s.state.prevUser = user

	total := dKernel + dUser
	if total == 0 {
		return 0
	}
	busy := float64(total-dIdle) / float64(total) * 100.0
	if busy < 0 {
		busy = 0
	}
	if busy > 100 {
		busy = 100
	}
	return round1(busy)
}

func readMemoryStats() (usedPct float64, usedMB, totalMB uint64) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 || ms.TotalPhys == 0 {
		return 0, 0, 0
	}
	totalMB = ms.TotalPhys / (1024 * 1024)
	usedBytes := ms.TotalPhys - ms.AvailPhys
	usedMB = usedBytes / (1024 * 1024)
	usedPct = round1(float64(usedBytes) / float64(ms.TotalPhys) * 100.0)
	return usedPct, usedMB, totalMB
}

func readUptimeSeconds() uint64 {
	r1, _, _ := procGetTickCount64.Call()
	return uint64(r1) / 1000
}

func readFixedDisks() []protocol.DiskTelemetry {
	buf := make([]uint16, 256)
	r1, _, _ := procGetLogicalDriveStrsW.Call(uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if r1 == 0 {
		return []protocol.DiskTelemetry{}
	}
	var out []protocol.DiskTelemetry
	i := 0
	for i < int(r1) {
		end := i
		for end < int(r1) && buf[end] != 0 {
			end++
		}
		if end == i {
			break
		}
		root := syscall.UTF16ToString(buf[i:end])
		i = end + 1

		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		if dt != driveFixed {
			continue
		}

		var freeBytesAvail, totalBytes, totalFreeBytes uint64
		ok, _, _ := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&freeBytesAvail)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFreeBytes)),
		)
		if ok == 0 || totalBytes == 0 {
			continue
		}
		totalGB := round2(float64(totalBytes) / (1024 * 1024 * 1024))
		freeGB := round2(float64(freeBytesAvail) / (1024 * 1024 * 1024))
		freePct := round1(float64(freeBytesAvail) / float64(totalBytes) * 100.0)
		usedPct := round1(100.0 - freePct)
		devID := strings.TrimRight(root, `\`)
		out = append(out, protocol.DiskTelemetry{
			DeviceID:    devID,
			TotalGB:     totalGB,
			FreeGB:      freeGB,
			UsedPercent: usedPct,
			FreePercent: freePct,
		})
	}
	return out
}

func (s *Sampler) collectPlatformTelemetry(ctx context.Context) (*protocol.TelemetryPayload, error) {
	cpuPct := s.sampleCPUPercent()
	memPct, memUsedMB, memTotalMB := readMemoryStats()
	disks := readFixedDisks()
	uptime := readUptimeSeconds()

	_, stoppedAuto := collectWindowsServices(false)

	var newEvents []protocol.EventLogEntry
	s.state.mu.Lock()
	shouldPollEvents := s.state.lastEvtPoll.IsZero() || time.Since(s.state.lastEvtPoll) >= 90*time.Second
	since := s.state.lastEvtTime
	if since.IsZero() {
		since = time.Now().UTC().Add(-5 * time.Minute)
	}
	s.state.mu.Unlock()

	if shouldPollEvents {
		evts := pollRecentCriticalEvents(ctx, since)
		now := time.Now().UTC()
		maxT := since
		for _, e := range evts {
			if e.TimeCreated.After(maxT) {
				maxT = e.TimeCreated
			}
		}
		s.state.mu.Lock()
		s.state.lastEvtPoll = now
		if maxT.After(s.state.lastEvtTime) {
			s.state.lastEvtTime = maxT.Add(time.Second)
		} else if s.state.lastEvtTime.IsZero() {
			s.state.lastEvtTime = now
		}
		s.state.mu.Unlock()
		newEvents = evts
	}

	return &protocol.TelemetryPayload{
		CollectedAt:         time.Now().UTC(),
		CPUPercent:          cpuPct,
		MemoryPercent:       memPct,
		MemoryUsedMB:        memUsedMB,
		MemoryTotalMB:       memTotalMB,
		UptimeSeconds:       uptime,
		Disks:               disks,
		StoppedAutoServices: stoppedAuto,
		NewEvents:           newEvents,
	}, nil
}

// collectWindowsServices uses the native Win32 Service Control Manager (pure Go, zero subprocesses).
func collectWindowsServices(includeAll bool) (all []protocol.ServiceInfo, stoppedAuto []string) {
	m, err := mgr.Connect()
	if err != nil {
		return []protocol.ServiceInfo{}, nil
	}
	defer func() { _ = m.Disconnect() }()

	names, err := m.ListServices()
	if err != nil {
		return []protocol.ServiceInfo{}, nil
	}
	sort.Strings(names)

	// Known Windows one-shot / trigger-start automatic services that legitimately stop after boot.
	ignoreStoppedAuto := map[string]bool{
		"edgeupdate":        true,
		"gupdate":           true,
		"mapsbroker":        true,
		"sppsvc":            true,
		"wbiSrvc":           true,
		"cdpsvc":            true,
		"dosvc":             true,
		"gpsvc":             true,
		"tiledatamodelsvc":  true,
		"cbdhsvc":           true,
		"onesyncsvc":        true,
		"wlidsvc":           true,
		"remoteRegistry":    true,
		"remoteregistry":    true,
		"brave":             true,
		"bravem":            true,
		"googleupdater":     true,
		"googleupdatersvc":  true,
		"waasmedicsvc":      true,
		"wuauserv":          true,
		"trustedinstaller":  true,
		"usosvc":            true,
		"sysmain":           true,
		"diagtrack":         true,
		"wisvc":             true,
		"bits":              true,
		"cryptsvc":          false,
		"windefend":         false,
		"mpssvc":            false,
		"eventlog":          false,
		"lanmanserver":      false,
		"lanmanworkstation": false,
		"dnscache":          false,
		"dhcp":              false,
		"spooler":           false,
		"rmmagent":          false,
	}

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

		if startType == "automatic" && status == "stopped" {
			lower := strings.ToLower(name)
			// Skip per-user session services (e.g. OneSyncSvc_5a2b3), versioned browser updaters, and known trigger-start services.
			if !strings.Contains(lower, "_") &&
				!strings.HasPrefix(lower, "googleupdater") &&
				!strings.HasPrefix(lower, "edgeupdate") &&
				!ignoreStoppedAuto[lower] {
				stoppedAuto = append(stoppedAuto, name)
			}
		}

		if includeAll {
			all = append(all, protocol.ServiceInfo{
				Name:        name,
				DisplayName: cfg.DisplayName,
				Status:      status,
				StartType:   startType,
			})
		}
	}
	return all, stoppedAuto
}

// collectInstalledSoftware reads 64-bit and 32-bit HKLM Uninstall registry hives natively in pure Go.
func collectInstalledSoftware() []protocol.InstalledSoftware {
	type hiveSpec struct {
		path string
		arch string
	}
	specs := []hiveSpec{
		{`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, "x64"},
		{`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`, "x86"},
	}

	seen := make(map[string]bool)
	var list []protocol.InstalledSoftware

	for _, sp := range specs {
		root, err := registry.OpenKey(registry.LOCAL_MACHINE, sp.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		subkeys, err := root.ReadSubKeyNames(-1)
		_ = root.Close()
		if err != nil {
			continue
		}
		for _, sub := range subkeys {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, sp.path+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			sysComp, _, _ := k.GetIntegerValue("SystemComponent")
			if sysComp == 1 {
				_ = k.Close()
				continue
			}
			name, _, _ := k.GetStringValue("DisplayName")
			ver, _, _ := k.GetStringValue("DisplayVersion")
			pub, _, _ := k.GetStringValue("Publisher")
			instDate, _, _ := k.GetStringValue("InstallDate")
			_ = k.Close()

			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			dedup := strings.ToLower(name) + "|" + strings.ToLower(strings.TrimSpace(ver))
			if seen[dedup] {
				continue
			}
			seen[dedup] = true
			list = append(list, protocol.InstalledSoftware{
				Name:         name,
				Version:      strings.TrimSpace(ver),
				Publisher:    strings.TrimSpace(pub),
				InstallDate:  strings.TrimSpace(instDate),
				Architecture: sp.arch,
			})
		}
	}

	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

func collectNetworkAddresses() (ips []string, macs []string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}, []string{}
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		if hw := iface.HardwareAddr.String(); hw != "" {
			macs = append(macs, hw)
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP != nil && !ipnet.IP.IsLoopback() {
				if v4 := ipnet.IP.To4(); v4 != nil {
					ips = append(ips, v4.String())
				}
			}
		}
	}
	return ips, macs
}

func readRegistryBoolDWORD(keyPath, valName string, expected uint64) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer func() { _ = k.Close() }()
	v, _, err := k.GetIntegerValue(valName)
	return err == nil && v == expected
}

func collectPlatformInventory(
	ctx context.Context,
	jobID string,
	req *protocol.InventoryJobPayload,
	emit func(string),
) (*protocol.InventoryReportPayload, error) {
	_, _, totalRAMMB := readMemoryStats()
	uptime := readUptimeSeconds()
	ips, macs := collectNetworkAddresses()
	fixedDisks := readFixedDisks()
	ver := windows.RtlGetVersion()

	rep := &protocol.InventoryReportPayload{
		CollectedAt:  time.Now().UTC(),
		TriggerJobID: jobID,
		Hardware: protocol.HardwareInfo{
			CPULogical:    runtime.NumCPU(),
			CPUCores:      runtime.NumCPU(),
			TotalRAMMB:    totalRAMMB,
			IPAddresses:   ips,
			MACAddresses:  macs,
			OSBuild:       fmt.Sprintf("%d.%d.%d", ver.MajorVersion, ver.MinorVersion, ver.BuildNumber),
			UptimeSeconds: uptime,
		},
		Security: protocol.SecurityPosture{
			SecureBoot: readRegistryBoolDWORD(`SYSTEM\CurrentControlSet\Control\SecureBoot\State`, "UEFISecureBootEnabled", 1),
			UACEnabled: readRegistryBoolDWORD(`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, "EnableLUA", 1),
		},
	}

	for _, d := range fixedDisks {
		rep.Disks = append(rep.Disks, protocol.DiskInventory{
			DeviceID:    d.DeviceID,
			TotalGB:     d.TotalGB,
			FreeGB:      d.FreeGB,
			UsedPercent: d.UsedPercent,
			FreePercent: d.FreePercent,
		})
	}

	if req.IncludeSoftware {
		emit("[inventory] enumerating installed software from 64-bit & 32-bit Uninstall hives...")
		rep.Software = collectInstalledSoftware()
	}
	if req.IncludeServices {
		emit("[inventory] enumerating Windows Services via SCM...")
		svcs, _ := collectWindowsServices(true)
		rep.Services = svcs
	}

	// Enrich with CIM/WMI hardware, BitLocker, Defender, Firewall, Local Admins, Entra ID, and Event Logs via isolated PowerShell.
	// Expensive deep hardware WMI/CIM queries run at most once per 24h on background scans, or on every explicit on-demand job.
	includeDeepHW := shouldCollectDeepHW(time.Now().UTC(), jobID != "" || req.IncludeDeepHardware)
	if includeDeepHW {
		emit("[inventory] querying CIM/WMI hardware (including deep physical assets), BitLocker, Defender, Firewall, Local Admins & Event Logs...")
	} else {
		emit("[inventory] querying CIM/WMI hardware (deep physical assets served from 24h cache), BitLocker, Defender, Firewall, Local Admins & Event Logs...")
	}
	psData, psErr := runWindowsInventoryPowerShell(ctx, req.IncludeEvents, includeDeepHW)
	if psErr != nil {
		emit(fmt.Sprintf("[inventory] warning: extended WMI/CIM probe partial error: %v", psErr))
		if cached := getCachedDeepHW(); cached != nil {
			applyDeepHW(&rep.Hardware, cached)
		}
	} else if psData != nil {
		mergePSInventory(rep, psData)
		if includeDeepHW && psData.DeepHWCollected {
			sanitizeHardwareDeepFields(&rep.Hardware)
			storeDeepHW(DeepHardwareSnapshot{
				CollectedAt:      rep.CollectedAt,
				BIOSDate:         rep.Hardware.BIOSDate,
				AssetTag:         rep.Hardware.AssetTag,
				BaseBoardProduct: rep.Hardware.BaseBoardProduct,
				BaseBoardSerial:  rep.Hardware.BaseBoardSerial,
				MemorySlotsTotal: rep.Hardware.MemorySlotsTotal,
				MemoryModules:    rep.Hardware.MemoryModules,
				PhysicalDisks:    rep.Hardware.PhysicalDisks,
				Monitors:         rep.Hardware.Monitors,
				NetworkAdapters:  rep.Hardware.NetworkAdapters,
				GPUs:             rep.Hardware.GPUs,
				Batteries:        rep.Hardware.Batteries,
				Printers:         rep.Hardware.Printers,
				USBDevices:       rep.Hardware.USBDevices,
				VirtualMachines:  rep.Hardware.VirtualMachines,
			})
			t := rep.CollectedAt.UTC()
			rep.Hardware.DeepHWCollectedAt = &t
		} else if cached := getCachedDeepHW(); cached != nil {
			applyDeepHW(&rep.Hardware, cached)
		}
	}
	sanitizeHardwareDeepFields(&rep.Hardware)

	return rep, nil
}

type psInventoryResult struct {
	Manufacturer        string `json:"manufacturer"`
	Model               string `json:"model"`
	SerialNumber        string `json:"serial_number"`
	BIOSVersion         string `json:"bios_version"`
	CPUName             string `json:"cpu_name"`
	CPUCores            int    `json:"cpu_cores"`
	CPULogical          int    `json:"cpu_logical"`
	SystemType          string `json:"system_type"`
	ChassisType         string `json:"chassis_type"`
	DomainOrWorkgroup   string `json:"domain_or_workgroup"`
	DomainJoined        bool   `json:"domain_joined"`
	DomainRole          string `json:"domain_role"`
	IsDomainController  bool   `json:"is_domain_controller"`
	ADForestName        string `json:"ad_forest_name"`
	ADDomainDN          string `json:"ad_domain_dn"`
	ADSiteName          string `json:"ad_site_name"`
	ADDSModuleAvailable bool   `json:"ad_ds_module_available"`
	EntraJoined         bool   `json:"entra_joined"`
	OSName              string `json:"os_name"`
	OSInstallDate       string `json:"os_install_date"`
	LastBootAt          string `json:"last_boot_at"`
	DeepHWCollected     bool   `json:"deep_hw_collected"`
	BIOSDate            string `json:"bios_date"`
	AssetTag            string `json:"asset_tag"`
	BaseBoardProduct    string `json:"base_board_product"`
	BaseBoardSerial     string `json:"base_board_serial"`
	MemorySlotsTotal    int    `json:"memory_slots_total"`

	MemoryModules   []protocol.MemoryModuleInfo     `json:"memory_modules"`
	PhysicalDisks   []protocol.PhysicalDiskInfo     `json:"physical_disks"`
	Monitors        []protocol.MonitorInfo          `json:"monitors"`
	NetworkAdapters []protocol.NetworkAdapterDetail `json:"network_adapters"`
	GPUs            []protocol.GPUInfo              `json:"gpus"`
	Batteries       []protocol.BatteryInfo          `json:"batteries"`
	Printers        []protocol.PrinterInfo          `json:"printers"`
	USBDevices      []protocol.USBDeviceInfo        `json:"usb_devices"`
	VirtualMachines []protocol.VirtualMachineInfo   `json:"virtual_machines"`

	Disks []struct {
		DeviceID            string `json:"device_id"`
		VolumeName          string `json:"volume_name"`
		FileSystem          string `json:"file_system"`
		BitLockerStatus     string `json:"bitlocker_status"`
		BitLockerProtection string `json:"bitlocker_protection"`
	} `json:"disks"`

	Security struct {
		DefenderEnabled    bool     `json:"defender_enabled"`
		RealTimeProtection bool     `json:"realtime_protection"`
		AntivirusProduct   string   `json:"antivirus_product"`
		AntivirusUpdated   bool     `json:"antivirus_updated"`
		FirewallDomain     bool     `json:"firewall_domain"`
		FirewallPrivate    bool     `json:"firewall_private"`
		FirewallPublic     bool     `json:"firewall_public"`
		TPMReady           bool     `json:"tpm_ready"`
		BitLockerOSStatus  string   `json:"bitlocker_os_status"`
		LocalAdmins        []string `json:"local_admins"`
	} `json:"security"`

	RecentEvents []protocol.EventLogEntry `json:"recent_events"`
}

func mergePSInventory(rep *protocol.InventoryReportPayload, ps *psInventoryResult) {
	if ps.Manufacturer != "" {
		rep.Hardware.Manufacturer = ps.Manufacturer
	}
	if ps.Model != "" {
		rep.Hardware.Model = ps.Model
	}
	if ps.SerialNumber != "" {
		rep.Hardware.SerialNumber = ps.SerialNumber
	}
	if ps.BIOSVersion != "" {
		rep.Hardware.BIOSVersion = ps.BIOSVersion
	}
	if ps.CPUName != "" {
		rep.Hardware.CPUName = ps.CPUName
	}
	if ps.CPUCores > 0 {
		rep.Hardware.CPUCores = ps.CPUCores
	}
	if ps.CPULogical > 0 {
		rep.Hardware.CPULogical = ps.CPULogical
	}
	rep.Hardware.SystemType = ps.SystemType
	rep.Hardware.ChassisType = ps.ChassisType
	rep.Hardware.DomainOrWorkgroup = ps.DomainOrWorkgroup
	rep.Hardware.DomainJoined = ps.DomainJoined
	rep.Hardware.DomainRole = ps.DomainRole
	rep.Hardware.IsDomainController = ps.IsDomainController
	rep.Hardware.ADForestName = ps.ADForestName
	rep.Hardware.ADDomainDN = ps.ADDomainDN
	rep.Hardware.ADSiteName = ps.ADSiteName
	rep.Hardware.ADDSModuleAvailable = ps.ADDSModuleAvailable
	rep.Hardware.EntraJoined = ps.EntraJoined
	if ps.OSName != "" {
		rep.Hardware.OSName = ps.OSName
	}
	rep.Hardware.OSInstallDate = ps.OSInstallDate
	if ps.LastBootAt != "" {
		if t, err := time.Parse(time.RFC3339, ps.LastBootAt); err == nil {
			utc := t.UTC()
			rep.Hardware.LastBootAt = &utc
		}
	}
	if ps.DeepHWCollected {
		rep.Hardware.BIOSDate = ps.BIOSDate
		rep.Hardware.AssetTag = ps.AssetTag
		rep.Hardware.BaseBoardProduct = ps.BaseBoardProduct
		rep.Hardware.BaseBoardSerial = ps.BaseBoardSerial
		rep.Hardware.MemorySlotsTotal = ps.MemorySlotsTotal
		rep.Hardware.MemoryModules = ps.MemoryModules
		rep.Hardware.PhysicalDisks = ps.PhysicalDisks
		rep.Hardware.Monitors = ps.Monitors
		rep.Hardware.NetworkAdapters = ps.NetworkAdapters
		rep.Hardware.GPUs = ps.GPUs
		rep.Hardware.Batteries = ps.Batteries
		rep.Hardware.Printers = ps.Printers
		rep.Hardware.USBDevices = ps.USBDevices
		rep.Hardware.VirtualMachines = ps.VirtualMachines
	}

	diskMap := make(map[string]int, len(rep.Disks))
	for i := range rep.Disks {
		diskMap[strings.ToUpper(rep.Disks[i].DeviceID)] = i
	}
	for _, d := range ps.Disks {
		if idx, ok := diskMap[strings.ToUpper(d.DeviceID)]; ok {
			rep.Disks[idx].VolumeName = d.VolumeName
			rep.Disks[idx].FileSystem = d.FileSystem
			rep.Disks[idx].BitLockerStatus = d.BitLockerStatus
			rep.Disks[idx].BitLockerProtection = d.BitLockerProtection
		}
	}

	rep.Security.DefenderEnabled = ps.Security.DefenderEnabled
	rep.Security.RealTimeProtection = ps.Security.RealTimeProtection
	rep.Security.AntivirusProduct = ps.Security.AntivirusProduct
	rep.Security.AntivirusUpdated = ps.Security.AntivirusUpdated
	rep.Security.FirewallDomain = ps.Security.FirewallDomain
	rep.Security.FirewallPrivate = ps.Security.FirewallPrivate
	rep.Security.FirewallPublic = ps.Security.FirewallPublic
	rep.Security.TPMReady = ps.Security.TPMReady
	rep.Security.BitLockerOSStatus = ps.Security.BitLockerOSStatus
	rep.Security.LocalAdmins = ps.Security.LocalAdmins
	rep.RecentEvents = ps.RecentEvents
}

func runWindowsInventoryPowerShell(ctx context.Context, includeEvents, includeDeepHW bool) (*psInventoryResult, error) {
	progData := os.Getenv("ProgramData")
	if progData == "" {
		progData = `C:\ProgramData`
	}
	stageRoot := filepath.Join(progData, "RMMAgent", "staging")
	_ = os.MkdirAll(stageRoot, 0o755)

	workDir, err := os.MkdirTemp(stageRoot, "rmm-inv-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	scriptPath := filepath.Join(workDir, "collect_inventory.ps1")
	outPath := filepath.Join(workDir, "inventory.json")

	bom := []byte{0xEF, 0xBB, 0xBF}
	if err := os.WriteFile(scriptPath, append(bom, []byte(windowsInventoryPS)...), 0o700); err != nil {
		return nil, err
	}

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	psExe := filepath.Join(sysRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`)

	args := []string{
		"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-File", scriptPath,
		"-OutPath", outPath,
	}
	if includeEvents {
		args = append(args, "-IncludeEvents")
	}
	if includeDeepHW {
		args = append(args, "-IncludeDeepHW")
	}

	_, runErr := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: psExe,
		Args:    args,
		WorkDir: workDir,
		RunAs:   "system",
	}, nil)

	raw, readErr := os.ReadFile(outPath)
	if readErr != nil {
		if runErr != nil {
			return nil, runErr
		}
		return nil, readErr
	}
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	var parsed psInventoryResult
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse inventory json: %w", err)
	}
	return &parsed, nil
}

func pollRecentCriticalEvents(ctx context.Context, since time.Time) []protocol.EventLogEntry {
	pollCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	psExe := filepath.Join(sysRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`)
	sinceISO := since.UTC().Format(time.RFC3339)

	// Watch high-signal System/Application critical/error events (service crash 7031/7034, unexpected shutdown 6008, BugCheck 1001, Kernel-Power 41, Disk 7/11/55).
	cmdStr := fmt.Sprintf(`
$ErrorActionPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$since = [DateTime]::Parse('%s').ToUniversalTime()
$ids = @(7031, 7034, 6008, 1001, 41, 7, 11, 55)
$evts = @()
foreach ($log in @('System','Application')) {
  $found = Get-WinEvent -FilterHashtable @{ LogName=$log; Level=@(1,2); StartTime=$since; Id=$ids } -MaxEvents 10
  foreach ($e in $found) {
    $msg = ($e.Message -replace '\s+', ' ').Trim()
    if ($msg.Length -gt 280) { $msg = $msg.Substring(0, 280) + '...' }
    $evts += [PSCustomObject]@{
      record_id = [uint64]$e.RecordId
      log_name = $log
      event_id = [int]$e.Id
      level = [string]$e.LevelDisplayName
      source = [string]$e.ProviderName
      message = $msg
      time_created = $e.TimeCreated.ToUniversalTime().ToString('o')
    }
  }
}
if ($evts.Count -gt 0) { ConvertTo-Json -InputObject @($evts) -Compress -Depth 3 } else { '[]' }
`, sinceISO)

	var sb strings.Builder
	_, err := executor.RunIsolatedCommand(pollCtx, executor.CommandSpec{
		ExePath: psExe,
		Args:    []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", cmdStr},
		RunAs:   "system",
	}, func(stream, data string) {
		if stream == "stdout" {
			sb.WriteString(data)
		}
	})
	if err != nil {
		return nil
	}
	out := strings.TrimSpace(sb.String())
	if out == "" || out == "[]" {
		return nil
	}
	var events []protocol.EventLogEntry
	if err := json.Unmarshal([]byte(out), &events); err != nil {
		return nil
	}
	return events
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

const windowsInventoryPS = `
param(
    [Parameter(Mandatory=$true)][string]$OutPath,
    [switch]$IncludeEvents,
    [switch]$IncludeDeepHW
)
$ErrorActionPreference = 'SilentlyContinue'

function Convert-EdidUInt16String {
    param($Arr)
    if (-not $Arr) { return '' }
    try {
        $bytes = @()
        foreach ($v in $Arr) {
            if ($v -and [int]$v -ne 0) { $bytes += [byte]([int]$v -band 0xFF) }
        }
        if ($bytes.Count -eq 0) { return '' }
        return ([System.Text.Encoding]::ASCII.GetString($bytes)).Trim()
    } catch { return '' }
}

$cs = Get-CimInstance -ClassName Win32_ComputerSystem
$bios = Get-CimInstance -ClassName Win32_BIOS
$cpu = Get-CimInstance -ClassName Win32_Processor | Select-Object -First 1
$os = Get-CimInstance -ClassName Win32_OperatingSystem
$enc = Get-CimInstance -ClassName Win32_SystemEnclosure | Select-Object -First 1

$chassisLabel = ''
if ($enc -and $enc.ChassisTypes) {
    $ct = [int]($enc.ChassisTypes | Select-Object -First 1)
    switch ($ct) {
        3 { $chassisLabel = 'Desktop' }
        4 { $chassisLabel = 'Low Profile Desktop' }
        6 { $chassisLabel = 'Mini Tower' }
        7 { $chassisLabel = 'Tower' }
        8 { $chassisLabel = 'Portable' }
        9 { $chassisLabel = 'Laptop' }
        10 { $chassisLabel = 'Notebook' }
        14 { $chassisLabel = 'Sub-Notebook' }
        23 { $chassisLabel = 'Rack Mount Server' }
        30 { $chassisLabel = 'Tablet' }
        31 { $chassisLabel = 'Convertible' }
        default { $chassisLabel = "Chassis #$ct" }
    }
}

$entraJoined = $false
try {
    $dsreg = & "$env:SystemRoot\System32\dsregcmd.exe" /status 2>$null
    if ($dsreg -match 'AzureAdJoined\s*:\s*YES') { $entraJoined = $true }
} catch {}

# Active Directory Domain Role & Forest/Domain DN detection
$domainRoleMap = @{
    0 = 'standalone_workstation'
    1 = 'member_workstation'
    2 = 'standalone_server'
    3 = 'member_server'
    4 = 'backup_dc'
    5 = 'primary_dc'
}
$drInt = if ($cs -and $null -ne $cs.DomainRole) { [int]$cs.DomainRole } else { 0 }
$domainRole = if ($domainRoleMap.ContainsKey($drInt)) { $domainRoleMap[$drInt] } else { 'standalone_workstation' }
$isDC = ($drInt -eq 4 -or $drInt -eq 5)
$adForest = ''
$adDomainDN = ''
$adSite = ''
$adModuleAvail = $false
if ([bool]$cs.PartOfDomain -or $isDC) {
    try {
        $dom = [System.DirectoryServices.ActiveDirectory.Domain]::GetComputerDomain()
        if ($dom) {
            $adForest = [string]$dom.Forest.Name
            $de = $dom.GetDirectoryEntry()
            if ($de -and $de.distinguishedName) { $adDomainDN = [string]$de.distinguishedName }
        }
    } catch {}
    try {
        $site = [System.DirectoryServices.ActiveDirectory.ActiveDirectorySite]::GetComputerSite()
        if ($site) { $adSite = [string]$site.Name }
    } catch {}
    try {
        if (Get-Module -ListAvailable -Name ActiveDirectory) { $adModuleAvail = $true }
    } catch {}
}

# Disks + BitLocker
$blMap = @{}
try {
    $blVols = Get-BitLockerVolume
    foreach ($bv in $blVols) {
        $blMap[$bv.MountPoint.ToUpper()] = @{
            status = [string]$bv.VolumeStatus
            protection = [string]$bv.ProtectionStatus
        }
    }
} catch {}

$disksOut = @()
$logicalDisks = Get-CimInstance -ClassName Win32_LogicalDisk -Filter "DriveType=3"
foreach ($ld in $logicalDisks) {
    $dev = ([string]$ld.DeviceID).ToUpper()
    $blStatus = 'Unknown'
    $blProt = 'Unknown'
    if ($blMap.ContainsKey($dev)) {
        $blStatus = $blMap[$dev].status
        $blProt = $blMap[$dev].protection
    }
    $disksOut += [PSCustomObject]@{
        device_id = $dev
        volume_name = [string]$ld.VolumeName
        file_system = [string]$ld.FileSystem
        bitlocker_status = $blStatus
        bitlocker_protection = $blProt
    }
}

# Defender & AV
$defEnabled = $false
$rtProt = $false
$avProduct = ''
$avUpdated = $false
try {
    $mp = Get-MpComputerStatus
    if ($mp) {
        $defEnabled = [bool]$mp.AntivirusEnabled
        $rtProt = [bool]$mp.RealTimeProtectionEnabled
        $avProduct = 'Microsoft Defender Antivirus'
        $avUpdated = ([int]$mp.AntivirusSignatureAge -le 7)
    }
} catch {}
try {
    $avList = Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntivirusProduct
    if ($avList) {
        $names = @($avList | ForEach-Object { $_.displayName } | Where-Object { $_ })
        if ($names.Count -gt 0) { $avProduct = ($names -join ', ') }
    }
} catch {}

# Firewall Profiles
$fwDomain = $false; $fwPrivate = $false; $fwPublic = $false
try {
    $fws = Get-NetFirewallProfile
    foreach ($f in $fws) {
        if ($f.Name -eq 'Domain') { $fwDomain = [bool]$f.Enabled }
        if ($f.Name -eq 'Private') { $fwPrivate = [bool]$f.Enabled }
        if ($f.Name -eq 'Public') { $fwPublic = [bool]$f.Enabled }
    }
} catch {}

# TPM
$tpmReady = $false
try {
    $tpm = Get-Tpm
    if ($tpm -and $tpm.TpmReady) { $tpmReady = $true }
} catch {}

# Local Administrators (SID S-1-5-32-544 works across all OS languages)
$localAdmins = @()
try {
    $adminGroup = Get-LocalGroup -SID 'S-1-5-32-544'
    if ($adminGroup) {
        $members = Get-LocalGroupMember -Group $adminGroup.Name
        foreach ($m in $members) {
            if ($m.Name) { $localAdmins += [string]$m.Name }
        }
    }
} catch {}

$osDrive = ($env:SystemDrive).ToUpper()
$osBlStatus = 'Unknown'
if ($blMap.ContainsKey($osDrive)) {
    $osBlStatus = "$($blMap[$osDrive].status) ($($blMap[$osDrive].protection))"
}

# Recent Critical/Error Events (last 24h, max 25)
$eventsOut = @()
if ($IncludeEvents) {
    $since = (Get-Date).AddHours(-24)
    foreach ($logName in @('System', 'Application')) {
        try {
            $evts = Get-WinEvent -FilterHashtable @{ LogName=$logName; Level=@(1,2); StartTime=$since } -MaxEvents 15
            foreach ($e in $evts) {
                $msg = ([string]$e.Message -replace '\s+', ' ').Trim()
                if ($msg.Length -gt 280) { $msg = $msg.Substring(0, 280) + '...' }
                $eventsOut += [PSCustomObject]@{
                    record_id = [uint64]$e.RecordId
                    log_name = $logName
                    event_id = [int]$e.Id
                    level = [string]$e.LevelDisplayName
                    source = [string]$e.ProviderName
                    message = $msg
                    time_created = $e.TimeCreated.ToUniversalTime().ToString('o')
                }
            }
        } catch {}
    }
    $eventsOut = @($eventsOut | Sort-Object time_created -Descending | Select-Object -First 25)
}

$lastBoot = ''
if ($os -and $os.LastBootUpTime) {
    $lastBoot = $os.LastBootUpTime.ToUniversalTime().ToString('o')
}
$installDate = ''
if ($os -and $os.InstallDate) {
    $installDate = $os.InstallDate.ToUniversalTime().ToString('yyyy-MM-dd')
}

# Deep Physical Hardware WMI/CIM Queries (gated by -IncludeDeepHW, max once per 24h on background scans)
$biosDate = ''
$assetTag = ''
$bbProduct = ''
$bbSerial = ''
$memSlotsTotal = 0
$memModulesOut = @()
$physDisksOut = @()
$monitorsOut = @()
$netAdaptersOut = @()
$gpusOut = @()
$batteriesOut = @()
$printersOut = @()
$usbOut = @()
$vmsOut = @()

if ($IncludeDeepHW) {
    # 9. Motherboard & BIOS Detail
    try {
        if ($bios -and $bios.ReleaseDate) {
            $biosDate = $bios.ReleaseDate.ToUniversalTime().ToString('yyyy-MM-dd')
        }
        if ($enc -and $enc.SMBIOSAssetTag) {
            $assetTag = ([string]$enc.SMBIOSAssetTag).Trim()
        }
        $bb = Get-CimInstance -ClassName Win32_BaseBoard | Select-Object -First 1
        if ($bb) {
            $bbProduct = ([string]$bb.Product).Trim()
            $bbSerial = ([string]$bb.SerialNumber).Trim()
        }
    } catch {}

    # 1. RAM Modules (DIMMs) & Slot Count
    try {
        $memArrays = Get-CimInstance -ClassName Win32_PhysicalMemoryArray
        foreach ($ma in $memArrays) {
            if ($ma.MemoryDevices) { $memSlotsTotal += [int]$ma.MemoryDevices }
        }
        $smbiosMemMap = @{
            20 = 'DDR'; 21 = 'DDR2'; 22 = 'DDR2 FB-DIMM'; 24 = 'DDR3';
            26 = 'DDR4'; 27 = 'LPDDR'; 28 = 'LPDDR2'; 29 = 'LPDDR3';
            30 = 'LPDDR4'; 34 = 'DDR5'; 35 = 'LPDDR5'
        }
        $dimms = Get-CimInstance -ClassName Win32_PhysicalMemory
        foreach ($d in $dimms) {
            $capMB = if ($d.Capacity) { [uint64]([double]$d.Capacity / 1048576) } else { [uint64]0 }
            $spd = if ($d.ConfiguredClockSpeed -and [int]$d.ConfiguredClockSpeed -gt 0) { [int]$d.ConfiguredClockSpeed } elseif ($d.Speed) { [int]$d.Speed } else { 0 }
            $mtCode = if ($d.SMBIOSMemoryType) { [int]$d.SMBIOSMemoryType } else { 0 }
            $mtLabel = if ($smbiosMemMap.ContainsKey($mtCode)) { $smbiosMemMap[$mtCode] } else { '' }
            $memModulesOut += [PSCustomObject]@{
                device_locator = ([string]$d.DeviceLocator).Trim()
                capacity_mb = $capMB
                speed_mhz = $spd
                memory_type = $mtLabel
                manufacturer = ([string]$d.Manufacturer).Trim()
                serial_number = ([string]$d.SerialNumber).Trim()
            }
        }
    } catch {}

    # 2. Physical Disks & SMART Health (prefer MSFT_PhysicalDisk, fallback Win32_DiskDrive)
    try {
        $busMap = @{
            0='Unknown'; 1='SCSI'; 3='ATA'; 7='USB'; 8='RAID'; 9='iSCSI';
            10='SAS'; 11='SATA'; 12='SD'; 13='MMC'; 17='NVMe'
        }
        $mediaMap = @{ 0='Unspecified'; 3='HDD'; 4='SSD'; 5='SCM' }
        $healthMap = @{ 0='Healthy'; 1='Warning'; 2='Unhealthy'; 5='Unknown' }
        $opStatusMap = @{
            0='Unknown'; 1='Other'; 2='OK'; 3='Degraded'; 4='Stressed';
            5='Predictive Failure'; 6='Error'; 7='Non-Recoverable Error';
            10='Stopped'; 11='In Service'; 15='Lost Communication'
        }
        $msftDisks = Get-CimInstance -Namespace root/Microsoft/Windows/Storage -ClassName MSFT_PhysicalDisk
        if ($msftDisks -and @($msftDisks).Count -gt 0) {
            foreach ($pd in $msftDisks) {
                $busStr = if ($pd.BusType -is [string]) { $pd.BusType } elseif ($null -ne $pd.BusType -and $busMap.ContainsKey([int]$pd.BusType)) { $busMap[[int]$pd.BusType] } else { [string]$pd.BusType }
                $medStr = if ($pd.MediaType -is [string]) { $pd.MediaType } elseif ($null -ne $pd.MediaType -and $mediaMap.ContainsKey([int]$pd.MediaType)) { $mediaMap[[int]$pd.MediaType] } else { '' }
                if ($busStr -eq 'NVMe' -and ($medStr -eq '' -or $medStr -eq 'Unspecified' -or $medStr -eq '0')) { $medStr = 'NVMe SSD' }
                $healthStr = if ($pd.HealthStatus -is [string] -and $pd.HealthStatus -notmatch '^\d+$') { $pd.HealthStatus.Trim() } elseif ($null -ne $pd.HealthStatus -and $healthMap.ContainsKey([int]$pd.HealthStatus)) { $healthMap[[int]$pd.HealthStatus] } else { ([string]$pd.HealthStatus).Trim() }
                $szGB = if ($pd.Size) { [math]::Round([double]$pd.Size / 1GB, 1) } else { 0 }
                $opStatus = ''
                if ($pd.OperationalStatus) {
                    $opArr = @($pd.OperationalStatus | ForEach-Object {
                        if ($_ -is [string] -and $_ -notmatch '^\d+$') { $_.Trim() }
                        elseif ($opStatusMap.ContainsKey([int]$_)) { $opStatusMap[[int]$_] }
                        else { [string]$_ }
                    })
                    $opStatus = ($opArr -join ', ')
                }
                $physDisksOut += [PSCustomObject]@{
                    model = ([string]$pd.FriendlyName).Trim()
                    serial_number = ([string]$pd.SerialNumber).Trim()
                    firmware_version = ([string]$pd.FirmwareVersion).Trim()
                    bus_type = $busStr
                    media_type = $medStr
                    size_gb = $szGB
                    health_status = $healthStr
                    operational_status = $opStatus
                }
            }
        } else {
            $wDisks = Get-CimInstance -ClassName Win32_DiskDrive
            foreach ($wd in $wDisks) {
                $szGB = if ($wd.Size) { [math]::Round([double]$wd.Size / 1GB, 1) } else { 0 }
                $physDisksOut += [PSCustomObject]@{
                    model = ([string]$wd.Model).Trim()
                    serial_number = ([string]$wd.SerialNumber).Trim()
                    firmware_version = ([string]$wd.FirmwareRevision).Trim()
                    bus_type = ([string]$wd.InterfaceType).Trim()
                    media_type = ([string]$wd.MediaType).Trim()
                    size_gb = $szGB
                    health_status = ([string]$wd.Status).Trim()
                    operational_status = ''
                }
            }
        }
    } catch {}

    # 3. Monitors / Displays (EDID)
    try {
        $activeMap = @{}
        $monParams = Get-CimInstance -Namespace root/wmi -ClassName WmiMonitorBasicDisplayParams
        foreach ($mp in $monParams) {
            if ($mp.InstanceName) { $activeMap[[string]$mp.InstanceName] = [bool]$mp.Active }
        }
        $monIDs = Get-CimInstance -Namespace root/wmi -ClassName WmiMonitorID
        foreach ($m in $monIDs) {
            $inst = [string]$m.InstanceName
            $isAct = if ($activeMap.ContainsKey($inst)) { $activeMap[$inst] } else { $true }
            $monitorsOut += [PSCustomObject]@{
                manufacturer = Convert-EdidUInt16String $m.ManufacturerName
                name = Convert-EdidUInt16String $m.UserFriendlyName
                serial_number = Convert-EdidUInt16String $m.SerialNumberID
                year = if ($m.YearOfManufacture) { [int]$m.YearOfManufacture } else { 0 }
                week = if ($m.WeekOfManufacture) { [int]$m.WeekOfManufacture } else { 0 }
                active = $isAct
            }
        }
    } catch {}

    # 4. Network Adapter Details
    try {
        $nicMeta = @{}
        try {
            $msftNics = Get-CimInstance -Namespace root/StandardCimv2 -ClassName MSFT_NetAdapter
            foreach ($mn in $msftNics) {
                if ($mn.InterfaceDescription) {
                    $nicMeta[([string]$mn.InterfaceDescription).Trim().ToLower()] = @{
                        link_speed = ([string]$mn.LinkSpeed).Trim()
                        status = ([string]$mn.Status).Trim()
                    }
                }
            }
        } catch {}
        $nConfigs = Get-CimInstance -ClassName Win32_NetworkAdapterConfiguration -Filter "IPEnabled=True"
        foreach ($nc in $nConfigs) {
            $desc = ([string]$nc.Description).Trim()
            $lk = ''
            $st = ''
            $dKey = $desc.ToLower()
            if ($nicMeta.ContainsKey($dKey)) {
                $lk = $nicMeta[$dKey].link_speed
                $st = $nicMeta[$dKey].status
            }
            $netAdaptersOut += [PSCustomObject]@{
                description = $desc
                mac_address = ([string]$nc.MACAddress).Trim()
                ip_addresses = @($nc.IPAddress | Where-Object { $_ })
                subnets = @($nc.IPSubnet | Where-Object { $_ })
                gateways = @($nc.DefaultIPGateway | Where-Object { $_ })
                dns_servers = @($nc.DNSServerSearchOrder | Where-Object { $_ })
                dhcp_enabled = [bool]$nc.DHCPEnabled
                link_speed = $lk
                status = $st
            }
        }
    } catch {}

    # 5. GPUs / Video Adapters
    try {
        $gpus = Get-CimInstance -ClassName Win32_VideoController
        foreach ($g in $gpus) {
            $vramMB = if ($g.AdapterRAM) { [uint64]([double]$g.AdapterRAM / 1048576) } else { [uint64]0 }
            $res = ''
            if ($g.CurrentHorizontalResolution -and $g.CurrentVerticalResolution) {
                $res = "$($g.CurrentHorizontalResolution)x$($g.CurrentVerticalResolution)"
            }
            $gpusOut += [PSCustomObject]@{
                name = ([string]$g.Name).Trim()
                vendor = ([string]$g.AdapterCompatibility).Trim()
                vram_mb = $vramMB
                driver_version = ([string]$g.DriverVersion).Trim()
                resolution = $res
            }
        }
    } catch {}

    # 6. Laptop Batteries (wear/health %)
    try {
        $bats = Get-CimInstance -ClassName Win32_Battery
        if ($bats -and @($bats).Count -gt 0) {
            $staticList = @(Get-CimInstance -Namespace root/wmi -ClassName BatteryStaticData)
            $fullList = @(Get-CimInstance -Namespace root/wmi -ClassName BatteryFullChargedCapacity)
            $chemMap = @{
                1='Other'; 2='Unknown'; 3='Lead Acid'; 4='Nickel Cadmium';
                5='Nickel Metal Hydride'; 6='Lithium-ion'; 7='Zinc air'; 8='Lithium Polymer'
            }
            $idx = 0
            foreach ($b in $bats) {
                $sd = if ($idx -lt $staticList.Count) { $staticList[$idx] } else { $null }
                $fc = if ($idx -lt $fullList.Count) { $fullList[$idx] } else { $null }
                $design = if ($sd -and $sd.DesignedCapacity) { [uint64]$sd.DesignedCapacity } else { [uint64]0 }
                $fullCap = if ($fc -and $fc.FullChargedCapacity) { [uint64]$fc.FullChargedCapacity } else { [uint64]0 }
                $healthPct = if ($design -gt 0 -and $fullCap -gt 0) { [math]::Round(([double]$fullCap / [double]$design) * 100, 1) } else { 0 }
                $chemCode = if ($b.Chemistry) { [int]$b.Chemistry } else { 0 }
                $chemLabel = if ($chemMap.ContainsKey($chemCode)) { $chemMap[$chemCode] } else { '' }
                $batteriesOut += [PSCustomObject]@{
                    name = ([string]$b.Name).Trim()
                    manufacturer = if ($sd -and $sd.ManufactureName) { ([string]$sd.ManufactureName).Trim() } else { '' }
                    serial_number = if ($sd -and $sd.SerialNumber) { ([string]$sd.SerialNumber).Trim() } else { '' }
                    chemistry = $chemLabel
                    designed_capacity_mwh = $design
                    full_charged_mwh = $fullCap
                    health_percent = $healthPct
                }
                $idx++
            }
        }
    } catch {}

    # 7. Printers (capped at 50)
    try {
        $prns = Get-CimInstance -ClassName Win32_Printer | Select-Object -First 50
        foreach ($p in $prns) {
            $printersOut += [PSCustomObject]@{
                name = ([string]$p.Name).Trim()
                driver = ([string]$p.DriverName).Trim()
                port = ([string]$p.PortName).Trim()
                network = [bool]$p.Network
                shared = [bool]$p.Shared
                share_name = ([string]$p.ShareName).Trim()
                status = ([string]$p.Status).Trim()
            }
        }
    } catch {}

    # 8. USB / Peripherals (capped at 60, VID/PID extracted)
    try {
        $pnpItems = Get-CimInstance -ClassName Win32_PnPEntity -Filter "PNPClass='USB' OR PNPClass='Monitor' OR PNPClass='DiskDrive'" | Select-Object -First 60
        foreach ($p in $pnpItems) {
            $devID = ([string]$p.DeviceID).Trim()
            $vid = ''
            $pidVal = ''
            if ($devID -match 'VID_([0-9A-Fa-f]{4})') { $vid = $matches[1].ToUpper() }
            if ($devID -match 'PID_([0-9A-Fa-f]{4})') { $pidVal = $matches[1].ToUpper() }
            $usbOut += [PSCustomObject]@{
                name = ([string]$p.Name).Trim()
                manufacturer = ([string]$p.Manufacturer).Trim()
                device_id = $devID
                vid = $vid
                pid = $pidVal
                pnp_class = ([string]$p.PNPClass).Trim()
                status = ([string]$p.Status).Trim()
            }
        }
    } catch {}

    # 10. Local Hyper-V VMs (only when virtualization/v2 namespace exists, capped at 50)
    try {
        $vmStateMap = @{
            2='Running'; 3='Off'; 4='Stopping'; 6='Saved'; 9='Paused';
            10='Starting'; 11='Reset'; 32768='Paused'; 32769='Suspended'
        }
        $hvVms = Get-CimInstance -Namespace root/virtualization/v2 -ClassName Msvm_ComputerSystem -ErrorAction Stop | Where-Object { $_.Caption -ne 'Hosting Computer System' } | Select-Object -First 50
        foreach ($vm in $hvVms) {
            $stCode = if ($null -ne $vm.EnabledState) { [int]$vm.EnabledState } else { 0 }
            $stLabel = if ($vmStateMap.ContainsKey($stCode)) { $vmStateMap[$stCode] } else { [string]$stCode }
            $vmsOut += [PSCustomObject]@{
                name = ([string]$vm.ElementName).Trim()
                id = ([string]$vm.Name).Trim()
                state = $stLabel
            }
        }
    } catch {}
}

$result = [PSCustomObject]@{
    manufacturer = ([string]$cs.Manufacturer).Trim()
    model = ([string]$cs.Model).Trim()
    serial_number = ([string]$bios.SerialNumber).Trim()
    bios_version = ([string]$bios.SMBIOSBIOSVersion).Trim()
    bios_date = $biosDate
    asset_tag = $assetTag
    base_board_product = $bbProduct
    base_board_serial = $bbSerial
    memory_slots_total = $memSlotsTotal
    deep_hw_collected = [bool]$IncludeDeepHW
    memory_modules = @($memModulesOut)
    physical_disks = @($physDisksOut)
    monitors = @($monitorsOut)
    network_adapters = @($netAdaptersOut)
    gpus = @($gpusOut)
    batteries = @($batteriesOut)
    printers = @($printersOut)
    usb_devices = @($usbOut)
    virtual_machines = @($vmsOut)
    cpu_name = ([string]$cpu.Name).Trim()
    cpu_cores = [int]$cpu.NumberOfCores
    cpu_logical = [int]$cpu.NumberOfLogicalProcessors
    system_type = ([string]$cs.SystemType).Trim()
    chassis_type = $chassisLabel
    domain_or_workgroup = ([string]$cs.Domain).Trim()
    domain_joined = [bool]$cs.PartOfDomain
    domain_role = $domainRole
    is_domain_controller = [bool]$isDC
    ad_forest_name = $adForest
    ad_domain_dn = $adDomainDN
    ad_site_name = $adSite
    ad_ds_module_available = [bool]$adModuleAvail
    entra_joined = [bool]$entraJoined
    os_name = ([string]$os.Caption).Trim()
    os_install_date = $installDate
    last_boot_at = $lastBoot
    disks = @($disksOut)
    security = [PSCustomObject]@{
        defender_enabled = $defEnabled
        realtime_protection = $rtProt
        antivirus_product = $avProduct
        antivirus_updated = $avUpdated
        firewall_domain = $fwDomain
        firewall_private = $fwPrivate
        firewall_public = $fwPublic
        tpm_ready = $tpmReady
        bitlocker_os_status = $osBlStatus
        local_admins = @($localAdmins)
    }
    recent_events = @($eventsOut)
}

$json = ConvertTo-Json -InputObject $result -Depth 5 -Compress
[System.IO.File]::WriteAllText($OutPath, $json, [System.Text.UTF8Encoding]::new($false))
`
