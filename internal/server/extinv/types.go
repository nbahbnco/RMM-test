package extinv

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const MaxDecompressedBytes = 32 << 20 // 32 MiB cap prevents gzip/zlib bomb exhaustion

// NormalizedAsset holds canonical summary metadata plus full peripheral/physical
// asset sections parsed from either GLPI-Agent JSON or OCS-Inventory XML.
type NormalizedAsset struct {
	Source       string    `json:"source"` // glpi | ocs
	DeviceID     string    `json:"device_id"`
	Hostname     string    `json:"hostname"`
	Domain       string    `json:"domain,omitempty"`
	UserName     string    `json:"user_name,omitempty"`
	AgentVersion string    `json:"agent_version,omitempty"`
	Manufacturer string    `json:"manufacturer,omitempty"`
	Model        string    `json:"model,omitempty"`
	SerialNumber string    `json:"serial_number,omitempty"`
	AssetTag     string    `json:"asset_tag,omitempty"`
	UUID         string    `json:"uuid,omitempty"`
	BIOSVersion  string    `json:"bios_version,omitempty"`
	BIOSDate     string    `json:"bios_date,omitempty"`
	ChassisType  string    `json:"chassis_type,omitempty"`
	OSName       string    `json:"os_name,omitempty"`
	OSVersion    string    `json:"os_version,omitempty"`
	OSBuild      string    `json:"os_build,omitempty"`
	OSArch       string    `json:"os_arch,omitempty"`
	CPUName      string    `json:"cpu_name,omitempty"`
	CPUCores     int       `json:"cpu_cores,omitempty"`
	CPULogical   int       `json:"cpu_logical,omitempty"`
	RAMMB        int64     `json:"ram_mb,omitempty"`
	IPAddresses  []string  `json:"ip_addresses,omitempty"`
	MACAddresses []string  `json:"mac_addresses,omitempty"`
	CollectedAt  time.Time `json:"collected_at"`
	Details      Details   `json:"details"`
}

// Details preserves the deep hardware/peripheral sections that GLPI-Agent and
// OCS-Inventory specialize in (EDID monitors, DIMMs, physical disks, batteries,
// printers, USB devices, GPUs, NICs, local VMs, and software).
type Details struct {
	Monitors        []MonitorInfo    `json:"monitors,omitempty"`
	Memories        []MemoryModule   `json:"memories,omitempty"`
	Storages        []StorageDevice  `json:"storages,omitempty"`
	Drives          []LogicalDrive   `json:"drives,omitempty"`
	Networks        []NetworkAdapter `json:"networks,omitempty"`
	Printers        []PrinterInfo    `json:"printers,omitempty"`
	Batteries       []BatteryInfo    `json:"batteries,omitempty"`
	USBDevices      []USBDevice      `json:"usb_devices,omitempty"`
	Videos          []VideoAdapter   `json:"videos,omitempty"`
	VirtualMachines []VirtualMachine `json:"virtual_machines,omitempty"`
	Software        []SoftwareItem   `json:"software,omitempty"`
}

type MonitorInfo struct {
	Caption         string `json:"caption,omitempty"`
	Manufacturer    string `json:"manufacturer,omitempty"`
	Serial          string `json:"serial,omitempty"`
	Description     string `json:"description,omitempty"`
	ManufactureDate string `json:"manufacture_date,omitempty"`
	Type            string `json:"type,omitempty"`
}

type MemoryModule struct {
	Slot         string `json:"slot,omitempty"`
	CapacityMB   int64  `json:"capacity_mb,omitempty"`
	Type         string `json:"type,omitempty"`
	SpeedMHz     int    `json:"speed_mhz,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Serial       string `json:"serial,omitempty"`
	Description  string `json:"description,omitempty"`
}

type StorageDevice struct {
	Name         string `json:"name,omitempty"`
	Model        string `json:"model,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Serial       string `json:"serial,omitempty"`
	Interface    string `json:"interface,omitempty"`
	MediaType    string `json:"media_type,omitempty"`
	SizeMB       int64  `json:"size_mb,omitempty"`
	Firmware     string `json:"firmware,omitempty"`
}

type LogicalDrive struct {
	Letter     string `json:"letter,omitempty"`
	Label      string `json:"label,omitempty"`
	FileSystem string `json:"file_system,omitempty"`
	TotalMB    int64  `json:"total_mb,omitempty"`
	FreeMB     int64  `json:"free_mb,omitempty"`
}

type NetworkAdapter struct {
	Description string `json:"description,omitempty"`
	MAC         string `json:"mac,omitempty"`
	IPAddress   string `json:"ip_address,omitempty"`
	IPMask      string `json:"ip_mask,omitempty"`
	Gateway     string `json:"gateway,omitempty"`
	Speed       string `json:"speed,omitempty"`
	Status      string `json:"status,omitempty"`
	Type        string `json:"type,omitempty"`
	DHCP        string `json:"dhcp,omitempty"`
	DNS         string `json:"dns,omitempty"`
}

type PrinterInfo struct {
	Name    string `json:"name,omitempty"`
	Port    string `json:"port,omitempty"`
	Driver  string `json:"driver,omitempty"`
	Network bool   `json:"network,omitempty"`
	Shared  bool   `json:"shared,omitempty"`
}

type BatteryInfo struct {
	Name               string  `json:"name,omitempty"`
	Manufacturer       string  `json:"manufacturer,omitempty"`
	Serial             string  `json:"serial,omitempty"`
	Chemistry          string  `json:"chemistry,omitempty"`
	DesignCapacity     float64 `json:"design_capacity,omitempty"`
	FullChargeCapacity float64 `json:"full_charge_capacity,omitempty"`
	Voltage            float64 `json:"voltage,omitempty"`
	HealthPct          float64 `json:"health_pct,omitempty"`
}

type USBDevice struct {
	Name         string `json:"name,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	VendorID     string `json:"vendor_id,omitempty"`
	ProductID    string `json:"product_id,omitempty"`
	Serial       string `json:"serial,omitempty"`
	Class        string `json:"class,omitempty"`
}

type VideoAdapter struct {
	Name          string `json:"name,omitempty"`
	Chipset       string `json:"chipset,omitempty"`
	MemoryMB      int64  `json:"memory_mb,omitempty"`
	Resolution    string `json:"resolution,omitempty"`
	DriverVersion string `json:"driver_version,omitempty"`
}

type VirtualMachine struct {
	Name     string `json:"name,omitempty"`
	VMType   string `json:"vm_type,omitempty"`
	Status   string `json:"status,omitempty"`
	VCPU     int    `json:"vcpu,omitempty"`
	MemoryMB int64  `json:"memory_mb,omitempty"`
	UUID     string `json:"uuid,omitempty"`
}

type SoftwareItem struct {
	Name         string `json:"name"`
	Version      string `json:"version,omitempty"`
	Publisher    string `json:"publisher,omitempty"`
	InstallDate  string `json:"install_date,omitempty"`
	Architecture string `json:"architecture,omitempty"`
	Folder       string `json:"folder,omitempty"`
}

var junkSerials = map[string]bool{
	"":                        true,
	"none":                    true,
	"n/a":                     true,
	"na":                      true,
	"unknown":                 true,
	"default string":          true,
	"to be filled by o.e.m.":  true,
	"to be filled by oem":     true,
	"system serial number":    true,
	"chassis serial number":   true,
	"base board serial":       true,
	"invalid":                 true,
	"o.e.m.":                  true,
	"0":                       true,
	"00000000":                true,
	"000000000":               true,
	"0000000000":              true,
	"123456789":               true,
	"1234567890":              true,
	"x":                       true,
	"not specified":           true,
	"not applicable":          true,
	"filled by o.e.m.":        true,
	"empty":                   true,
	"0123456789":              true,
	"no asset information":    true,
	"standard":                true,
}

// CleanSerial trims and rejects known placeholder OEM/VM serial numbers so
// unrelated devices never collide during agent correlation.
func CleanSerial(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 3 {
		return ""
	}
	if junkSerials[strings.ToLower(s)] {
		return ""
	}
	allZero := true
	for _, r := range s {
		if r != '0' && r != '-' && r != ' ' {
			allZero = false
			break
		}
	}
	if allZero {
		return ""
	}
	return s
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" || s == "127.0.0.1" || s == "::1" || s == "0.0.0.0" {
			continue
		}
		key := strings.ToLower(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

func computeBatteryHealth(design, full float64) float64 {
	if design <= 0 || full <= 0 {
		return 0
	}
	pct := (full / design) * 100
	if pct > 100 {
		pct = 100
	}
	return float64(int(pct*10+0.5)) / 10
}

// DecompressPayload transparently inflates gzip or zlib payloads (used by both
// GLPI-Agent and OCS-Inventory agents) while enforcing MaxDecompressedBytes.
func DecompressPayload(raw []byte, contentEncoding, contentType string) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty payload")
	}
	enc := strings.ToLower(strings.TrimSpace(contentEncoding))
	ct := strings.ToLower(strings.TrimSpace(contentType))

	isGzip := enc == "gzip" || (len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b)
	if isGzip {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("gzip open: %w", err)
		}
		defer func() { _ = gr.Close() }()
		return readLimited(gr, MaxDecompressedBytes)
	}

	isZlibHeader := len(raw) >= 2 && raw[0] == 0x78 && (raw[1] == 0x01 || raw[1] == 0x5e || raw[1] == 0x9c || raw[1] == 0xda)
	isZlib := enc == "deflate" || strings.Contains(ct, "compress-zlib") || strings.Contains(ct, "x-compress") || isZlibHeader
	if isZlib {
		zr, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("zlib open: %w", err)
		}
		defer func() { _ = zr.Close() }()
		return readLimited(zr, MaxDecompressedBytes)
	}

	if int64(len(raw)) > MaxDecompressedBytes {
		return nil, fmt.Errorf("payload exceeds %d bytes", MaxDecompressedBytes)
	}
	return raw, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("decompressed payload exceeds %d bytes", limit)
	}
	return data, nil
}
