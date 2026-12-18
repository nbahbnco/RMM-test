package extinv

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseGLPIJSON parses a GLPI-Agent native JSON payload.
// Returns (action, asset, err). For non-inventory actions (e.g. "contact"),
// asset is nil and err is nil so the HTTP handler can return an appropriate ACK.
func ParseGLPIJSON(raw []byte) (string, *NormalizedAsset, error) {
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", nil, fmt.Errorf("decode GLPI JSON: %w", err)
	}
	action := strings.ToLower(strings.TrimSpace(mapStr(env, "action")))
	if action == "" {
		if _, hasContent := env["content"]; hasContent {
			action = "inventory"
		} else if _, hasHW := env["hardware"]; hasHW {
			action = "inventory"
		}
	}
	if action != "inventory" && action != "" {
		return action, nil, nil
	}

	content := env
	if sub, ok := env["content"].(map[string]any); ok {
		content = sub
	}
	if len(content) == 0 {
		return action, nil, errors.New("GLPI inventory payload has empty content")
	}

	asset := &NormalizedAsset{
		Source:       "glpi",
		DeviceID:     strings.TrimSpace(mapStr(env, "deviceid")),
		AgentVersion: strings.TrimSpace(mapStr(content, "versionclient")),
		CollectedAt:  time.Now().UTC(),
	}

	// Hardware
	if hw := firstObj(content, "hardware"); hw != nil {
		asset.Hostname = firstNonEmpty(mapStr(hw, "name"), asset.Hostname)
		asset.Domain = firstNonEmpty(mapStr(hw, "workgroup"), mapStr(hw, "dnsdomain"))
		asset.UserName = firstNonEmpty(mapStr(hw, "lastloggeduser"), mapStr(hw, "userid"))
		asset.UUID = firstNonEmpty(mapStr(hw, "uuid"), asset.UUID)
		asset.OSName = firstNonEmpty(mapStr(hw, "osname"), asset.OSName)
		asset.OSVersion = firstNonEmpty(mapStr(hw, "osversion"), asset.OSVersion)
		asset.OSArch = firstNonEmpty(mapStr(hw, "archname"), mapStr(hw, "oscomments"))
		if ram := mapInt64(hw, "memory"); ram > 0 {
			asset.RAMMB = ram
		}
		if ip := mapStr(hw, "ipaddr"); ip != "" {
			asset.IPAddresses = append(asset.IPAddresses, ip)
		}
		if asset.DeviceID == "" {
			asset.DeviceID = strings.TrimSpace(mapStr(hw, "uuid"))
		}
	}

	// BIOS / System
	if bios := firstObj(content, "bios"); bios != nil {
		asset.Manufacturer = firstNonEmpty(mapStr(bios, "smanufacturer"), mapStr(bios, "mmanufacturer"), mapStr(bios, "bmanufacturer"))
		asset.Model = firstNonEmpty(mapStr(bios, "smodel"), mapStr(bios, "mmodel"))
		asset.SerialNumber = CleanSerial(firstNonEmpty(mapStr(bios, "ssn"), mapStr(bios, "msn"), mapStr(bios, "bsn")))
		asset.AssetTag = strings.TrimSpace(mapStr(bios, "assettag"))
		asset.BIOSVersion = strings.TrimSpace(mapStr(bios, "bversion"))
		asset.BIOSDate = strings.TrimSpace(mapStr(bios, "bdate"))
		asset.ChassisType = strings.TrimSpace(mapStr(bios, "type"))
	}

	// Operating System (GLPI 1.x preferred section)
	if osObj := firstObj(content, "operatingsystem"); osObj != nil {
		asset.OSName = firstNonEmpty(mapStr(osObj, "full_name"), mapStr(osObj, "name"), asset.OSName)
		asset.OSVersion = firstNonEmpty(mapStr(osObj, "version"), asset.OSVersion)
		asset.OSBuild = firstNonEmpty(mapStr(osObj, "kernel_version"), mapStr(osObj, "service_pack"))
		asset.OSArch = firstNonEmpty(mapStr(osObj, "arch"), asset.OSArch)
		if fqdn := strings.TrimSpace(mapStr(osObj, "fqdn")); fqdn != "" && asset.Hostname == "" {
			asset.Hostname = fqdn
		}
		if dns := strings.TrimSpace(mapStr(osObj, "dns_domain")); dns != "" && asset.Domain == "" {
			asset.Domain = dns
		}
	}

	// CPUs
	for _, c := range objSlice(content, "cpus") {
		if asset.CPUName == "" {
			asset.CPUName = strings.TrimSpace(mapStr(c, "name"))
		}
		asset.CPUCores += int(mapInt64(c, "core"))
		threads := int(mapInt64(c, "thread"))
		if threads == 0 {
			threads = int(mapInt64(c, "core"))
		}
		asset.CPULogical += threads
	}

	// Memory DIMMs
	var totalDIMM int64
	for _, m := range objSlice(content, "memories") {
		capMB := mapInt64(m, "capacity")
		totalDIMM += capMB
		asset.Details.Memories = append(asset.Details.Memories, MemoryModule{
			Slot:         firstNonEmpty(mapStr(m, "numslots"), mapStr(m, "caption"), mapStr(m, "purpose")),
			CapacityMB:   capMB,
			Type:         strings.TrimSpace(mapStr(m, "type")),
			SpeedMHz:     int(mapInt64(m, "speed")),
			Manufacturer: strings.TrimSpace(mapStr(m, "manufacturer")),
			Serial:       CleanSerial(mapStr(m, "serialnumber")),
			Description:  strings.TrimSpace(mapStr(m, "description")),
		})
	}
	if asset.RAMMB == 0 && totalDIMM > 0 {
		asset.RAMMB = totalDIMM
	}

	// Monitors (EDID)
	for _, mon := range objSlice(content, "monitors") {
		asset.Details.Monitors = append(asset.Details.Monitors, MonitorInfo{
			Caption:         strings.TrimSpace(mapStr(mon, "caption")),
			Manufacturer:    strings.TrimSpace(mapStr(mon, "manufacturer")),
			Serial:          CleanSerial(mapStr(mon, "serial")),
			Description:     strings.TrimSpace(mapStr(mon, "description")),
			ManufactureDate: strings.TrimSpace(mapStr(mon, "manufacturedate")),
			Type:            strings.TrimSpace(mapStr(mon, "type")),
		})
	}

	// Physical Storages
	for _, st := range objSlice(content, "storages") {
		asset.Details.Storages = append(asset.Details.Storages, StorageDevice{
			Name:         strings.TrimSpace(mapStr(st, "name")),
			Model:        strings.TrimSpace(mapStr(st, "model")),
			Manufacturer: strings.TrimSpace(mapStr(st, "manufacturer")),
			Serial:       CleanSerial(mapStr(st, "serialnumber")),
			Interface:    strings.TrimSpace(mapStr(st, "interface")),
			MediaType:    strings.TrimSpace(mapStr(st, "type")),
			SizeMB:       mapInt64(st, "disksize"),
			Firmware:     strings.TrimSpace(mapStr(st, "firmware")),
		})
	}

	// Logical Drives
	for _, d := range objSlice(content, "drives") {
		asset.Details.Drives = append(asset.Details.Drives, LogicalDrive{
			Letter:     firstNonEmpty(mapStr(d, "letter"), mapStr(d, "volumn"), mapStr(d, "type")),
			Label:      strings.TrimSpace(mapStr(d, "label")),
			FileSystem: strings.TrimSpace(mapStr(d, "filesystem")),
			TotalMB:    mapInt64(d, "total"),
			FreeMB:     mapInt64(d, "free"),
		})
	}

	// Network Adapters
	for _, n := range objSlice(content, "networks") {
		mac := strings.TrimSpace(mapStr(n, "macaddr"))
		ip := strings.TrimSpace(mapStr(n, "ipaddress"))
		if ip != "" {
			asset.IPAddresses = append(asset.IPAddresses, ip)
		}
		if mac != "" {
			asset.MACAddresses = append(asset.MACAddresses, mac)
		}
		asset.Details.Networks = append(asset.Details.Networks, NetworkAdapter{
			Description: firstNonEmpty(mapStr(n, "description"), mapStr(n, "name")),
			MAC:         mac,
			IPAddress:   ip,
			IPMask:      strings.TrimSpace(mapStr(n, "ipmask")),
			Gateway:     strings.TrimSpace(mapStr(n, "ipgateway")),
			Speed:       strings.TrimSpace(mapStr(n, "speed")),
			Status:      strings.TrimSpace(mapStr(n, "status")),
			Type:        strings.TrimSpace(mapStr(n, "type")),
			DHCP:        strings.TrimSpace(mapStr(n, "ipdhcp")),
			DNS:         strings.TrimSpace(mapStr(n, "ipdns")),
		})
	}

	// Printers
	for _, p := range objSlice(content, "printers") {
		asset.Details.Printers = append(asset.Details.Printers, PrinterInfo{
			Name:    strings.TrimSpace(mapStr(p, "name")),
			Port:    strings.TrimSpace(mapStr(p, "port")),
			Driver:  strings.TrimSpace(mapStr(p, "driver")),
			Network: mapBool(p, "network"),
			Shared:  mapBool(p, "shared"),
		})
	}

	// Batteries
	for _, b := range objSlice(content, "batteries") {
		design := mapFloat(b, "capacity")
		full := mapFloat(b, "real_capacity")
		if full == 0 {
			full = mapFloat(b, "realcapacity")
		}
		asset.Details.Batteries = append(asset.Details.Batteries, BatteryInfo{
			Name:               strings.TrimSpace(mapStr(b, "name")),
			Manufacturer:       strings.TrimSpace(mapStr(b, "manufacturer")),
			Serial:             CleanSerial(mapStr(b, "serial")),
			Chemistry:          strings.TrimSpace(mapStr(b, "chemistry")),
			DesignCapacity:     design,
			FullChargeCapacity: full,
			Voltage:            mapFloat(b, "voltage"),
			HealthPct:          computeBatteryHealth(design, full),
		})
	}

	// USB Devices
	for _, u := range objSlice(content, "usbdevices") {
		asset.Details.USBDevices = append(asset.Details.USBDevices, USBDevice{
			Name:         firstNonEmpty(mapStr(u, "name"), mapStr(u, "caption")),
			Manufacturer: strings.TrimSpace(mapStr(u, "manufacturer")),
			VendorID:     strings.TrimSpace(mapStr(u, "vendorid")),
			ProductID:    strings.TrimSpace(mapStr(u, "productid")),
			Serial:       CleanSerial(mapStr(u, "serial")),
			Class:        strings.TrimSpace(mapStr(u, "class")),
		})
	}

	// Video / GPU
	for _, v := range objSlice(content, "videos") {
		asset.Details.Videos = append(asset.Details.Videos, VideoAdapter{
			Name:          strings.TrimSpace(mapStr(v, "name")),
			Chipset:       strings.TrimSpace(mapStr(v, "chipset")),
			MemoryMB:      mapInt64(v, "memory"),
			Resolution:    strings.TrimSpace(mapStr(v, "resolution")),
			DriverVersion: strings.TrimSpace(mapStr(v, "driver")),
		})
	}

	// Virtual Machines
	for _, vm := range objSlice(content, "virtualmachines") {
		asset.Details.VirtualMachines = append(asset.Details.VirtualMachines, VirtualMachine{
			Name:     strings.TrimSpace(mapStr(vm, "name")),
			VMType:   strings.TrimSpace(mapStr(vm, "vmtype")),
			Status:   strings.TrimSpace(mapStr(vm, "status")),
			VCPU:     int(mapInt64(vm, "vcpu")),
			MemoryMB: mapInt64(vm, "memory"),
			UUID:     strings.TrimSpace(mapStr(vm, "uuid")),
		})
	}

	// Software
	for _, sw := range objSlice(content, "softwares") {
		name := strings.TrimSpace(mapStr(sw, "name"))
		if name == "" {
			continue
		}
		asset.Details.Software = append(asset.Details.Software, SoftwareItem{
			Name:         name,
			Version:      strings.TrimSpace(mapStr(sw, "version")),
			Publisher:    strings.TrimSpace(mapStr(sw, "publisher")),
			InstallDate:  strings.TrimSpace(mapStr(sw, "installdate")),
			Architecture: strings.TrimSpace(mapStr(sw, "arch")),
			Folder:       strings.TrimSpace(mapStr(sw, "folder")),
		})
	}

	asset.IPAddresses = dedupeStrings(asset.IPAddresses)
	asset.MACAddresses = dedupeStrings(asset.MACAddresses)
	if asset.DeviceID == "" {
		asset.DeviceID = firstNonEmpty(asset.SerialNumber, asset.Hostname)
	}
	if asset.Hostname == "" && asset.DeviceID != "" {
		asset.Hostname = asset.DeviceID
	}
	return "inventory", asset, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func findCI(m map[string]any, key string) any {
	if v, ok := m[key]; ok {
		return v
	}
	low := strings.ToLower(key)
	for k, v := range m {
		if strings.ToLower(k) == low {
			return v
		}
	}
	return nil
}

func firstObj(m map[string]any, key string) map[string]any {
	v := findCI(m, key)
	if obj, ok := v.(map[string]any); ok {
		return obj
	}
	if arr, ok := v.([]any); ok && len(arr) > 0 {
		if obj, ok := arr[0].(map[string]any); ok {
			return obj
		}
	}
	return nil
}

func objSlice(m map[string]any, key string) []map[string]any {
	v := findCI(m, key)
	if v == nil {
		return nil
	}
	if obj, ok := v.(map[string]any); ok {
		return []map[string]any{obj}
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func mapStr(m map[string]any, key string) string {
	v := findCI(m, key)
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func mapInt64(m map[string]any, key string) int64 {
	s := strings.TrimSpace(mapStr(m, key))
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func mapFloat(m map[string]any, key string) float64 {
	s := strings.TrimSpace(mapStr(m, key))
	if s == "" {
		return 0
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func mapBool(m map[string]any, key string) bool {
	s := strings.ToLower(strings.TrimSpace(mapStr(m, key)))
	return s == "1" || s == "true" || s == "yes"
}
