package inventory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ivan/rmm/pkg/protocol"
)

// DeepHardwareCacheTTL limits expensive WMI/CIM deep hardware queries on
// background inventory scans to at most once every 24 hours.
const DeepHardwareCacheTTL = 24 * time.Hour

// DeepHardwareSnapshot stores the 24h-cached deep WMI/CIM hardware inventory fields.
type DeepHardwareSnapshot struct {
	CollectedAt      time.Time                       `json:"collected_at"`
	BIOSDate         string                          `json:"bios_date,omitempty"`
	AssetTag         string                          `json:"asset_tag,omitempty"`
	BaseBoardProduct string                          `json:"base_board_product,omitempty"`
	BaseBoardSerial  string                          `json:"base_board_serial,omitempty"`
	MemorySlotsTotal int                             `json:"memory_slots_total,omitempty"`
	MemoryModules    []protocol.MemoryModuleInfo     `json:"memory_modules,omitempty"`
	PhysicalDisks    []protocol.PhysicalDiskInfo     `json:"physical_disks,omitempty"`
	Monitors         []protocol.MonitorInfo          `json:"monitors,omitempty"`
	NetworkAdapters  []protocol.NetworkAdapterDetail `json:"network_adapters,omitempty"`
	GPUs             []protocol.GPUInfo              `json:"gpus,omitempty"`
	Batteries        []protocol.BatteryInfo          `json:"batteries,omitempty"`
	Printers         []protocol.PrinterInfo          `json:"printers,omitempty"`
	USBDevices       []protocol.USBDeviceInfo        `json:"usb_devices,omitempty"`
	VirtualMachines  []protocol.VirtualMachineInfo   `json:"virtual_machines,omitempty"`
}

var (
	deepHWCacheMu   sync.Mutex
	deepHWCache     *DeepHardwareSnapshot
	deepHWCacheFile string
)

func init() {
	if progData := os.Getenv("ProgramData"); progData != "" {
		deepHWCacheFile = filepath.Join(progData, "RMMAgent", "deep_hw_cache.json")
	}
}

var bogusSerials = map[string]struct{}{
	"to be filled by o.e.m.":  {},
	"to be filled by oem":     {},
	"default string":          {},
	"system serial number":    {},
	"base board serial number": {},
	"chassis serial number":   {},
	"asset tag":               {},
	"not specified":           {},
	"unknown":                 {},
	"none":                    {},
	"n/a":                     {},
	"na":                      {},
	"null":                    {},
	"undefined":               {},
	"123456789":               {},
	"x.x":                     {},
	"chassis serial#":         {},
	"oem":                     {},
}

// CleanSerial trims whitespace and drops bogus OEM placeholder or all-zero serial strings.
func CleanSerial(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if _, bad := bogusSerials[lower]; bad {
		return ""
	}
	hasNonZero := false
	for _, r := range trimmed {
		if r != '0' && r != '-' && r != '_' && r != '.' && r != ' ' && r != ':' {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		return ""
	}
	return trimmed
}

func loadDeepHWCacheLocked() {
	if deepHWCache != nil || deepHWCacheFile == "" {
		return
	}
	raw, err := os.ReadFile(deepHWCacheFile)
	if err != nil {
		return
	}
	var snap DeepHardwareSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || snap.CollectedAt.IsZero() {
		return
	}
	deepHWCache = &snap
}

// shouldCollectDeepHW returns true if deep hardware WMI/CIM queries should run now.
// When force is true (explicit on-demand scan jobs), it always returns true.
func shouldCollectDeepHW(now time.Time, force bool) bool {
	if force {
		return true
	}
	deepHWCacheMu.Lock()
	defer deepHWCacheMu.Unlock()
	loadDeepHWCacheLocked()
	if deepHWCache == nil || deepHWCache.CollectedAt.IsZero() {
		return true
	}
	return now.Sub(deepHWCache.CollectedAt) >= DeepHardwareCacheTTL
}

func getCachedDeepHW() *DeepHardwareSnapshot {
	deepHWCacheMu.Lock()
	defer deepHWCacheMu.Unlock()
	loadDeepHWCacheLocked()
	if deepHWCache == nil {
		return nil
	}
	cp := cloneDeepHWSnapshot(*deepHWCache)
	return &cp
}

func storeDeepHW(snap DeepHardwareSnapshot) {
	if snap.CollectedAt.IsZero() {
		snap.CollectedAt = time.Now().UTC()
	}
	cp := cloneDeepHWSnapshot(snap)

	deepHWCacheMu.Lock()
	deepHWCache = &cp
	cachePath := deepHWCacheFile
	deepHWCacheMu.Unlock()

	if cachePath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(cp)
	if err != nil {
		return
	}
	tmpPath := cachePath + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmpPath, cachePath)
}

func cloneDeepHWSnapshot(src DeepHardwareSnapshot) DeepHardwareSnapshot {
	dst := src
	if src.MemoryModules != nil {
		dst.MemoryModules = append([]protocol.MemoryModuleInfo(nil), src.MemoryModules...)
	}
	if src.PhysicalDisks != nil {
		dst.PhysicalDisks = append([]protocol.PhysicalDiskInfo(nil), src.PhysicalDisks...)
	}
	if src.Monitors != nil {
		dst.Monitors = append([]protocol.MonitorInfo(nil), src.Monitors...)
	}
	if src.NetworkAdapters != nil {
		dst.NetworkAdapters = make([]protocol.NetworkAdapterDetail, len(src.NetworkAdapters))
		for i, n := range src.NetworkAdapters {
			n.IPAddresses = append([]string(nil), n.IPAddresses...)
			n.Subnets = append([]string(nil), n.Subnets...)
			n.Gateways = append([]string(nil), n.Gateways...)
			n.DNSServers = append([]string(nil), n.DNSServers...)
			dst.NetworkAdapters[i] = n
		}
	}
	if src.GPUs != nil {
		dst.GPUs = append([]protocol.GPUInfo(nil), src.GPUs...)
	}
	if src.Batteries != nil {
		dst.Batteries = append([]protocol.BatteryInfo(nil), src.Batteries...)
	}
	if src.Printers != nil {
		dst.Printers = append([]protocol.PrinterInfo(nil), src.Printers...)
	}
	if src.USBDevices != nil {
		dst.USBDevices = append([]protocol.USBDeviceInfo(nil), src.USBDevices...)
	}
	if src.VirtualMachines != nil {
		dst.VirtualMachines = append([]protocol.VirtualMachineInfo(nil), src.VirtualMachines...)
	}
	return dst
}

func applyDeepHW(hw *protocol.HardwareInfo, snap *DeepHardwareSnapshot) {
	if hw == nil || snap == nil {
		return
	}
	hw.BIOSDate = snap.BIOSDate
	hw.AssetTag = snap.AssetTag
	hw.BaseBoardProduct = snap.BaseBoardProduct
	hw.BaseBoardSerial = snap.BaseBoardSerial
	hw.MemorySlotsTotal = snap.MemorySlotsTotal
	hw.MemoryModules = snap.MemoryModules
	hw.PhysicalDisks = snap.PhysicalDisks
	hw.Monitors = snap.Monitors
	hw.NetworkAdapters = snap.NetworkAdapters
	hw.GPUs = snap.GPUs
	hw.Batteries = snap.Batteries
	hw.Printers = snap.Printers
	hw.USBDevices = snap.USBDevices
	hw.VirtualMachines = snap.VirtualMachines
	t := snap.CollectedAt.UTC()
	hw.DeepHWCollectedAt = &t
}

func sanitizeHardwareDeepFields(hw *protocol.HardwareInfo) {
	if hw == nil {
		return
	}
	hw.SerialNumber = CleanSerial(hw.SerialNumber)
	hw.AssetTag = CleanSerial(hw.AssetTag)
	hw.BaseBoardSerial = CleanSerial(hw.BaseBoardSerial)
	for i := range hw.MemoryModules {
		hw.MemoryModules[i].SerialNumber = CleanSerial(hw.MemoryModules[i].SerialNumber)
	}
	for i := range hw.PhysicalDisks {
		hw.PhysicalDisks[i].SerialNumber = CleanSerial(hw.PhysicalDisks[i].SerialNumber)
	}
	for i := range hw.Monitors {
		hw.Monitors[i].SerialNumber = CleanSerial(hw.Monitors[i].SerialNumber)
	}
	for i := range hw.Batteries {
		hw.Batteries[i].SerialNumber = CleanSerial(hw.Batteries[i].SerialNumber)
	}
}
