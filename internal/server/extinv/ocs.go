package extinv

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"
)

type ocsRequest struct {
	DeviceID string     `xml:"DEVICEID"`
	Query    string     `xml:"QUERY"`
	Content  ocsContent `xml:"CONTENT"`
}

type ocsContent struct {
	Hardware        ocsHardware         `xml:"HARDWARE"`
	BIOS            ocsBIOS             `xml:"BIOS"`
	CPUs            []ocsCPU            `xml:"CPUS"`
	Memories        []ocsMemory         `xml:"MEMORIES"`
	Monitors        []ocsMonitor        `xml:"MONITORS"`
	Storages        []ocsStorage        `xml:"STORAGES"`
	Drives          []ocsDrive          `xml:"DRIVES"`
	Networks        []ocsNetwork        `xml:"NETWORKS"`
	Printers        []ocsPrinter        `xml:"PRINTERS"`
	Batteries       []ocsBattery        `xml:"BATTERIES"`
	USBDevices      []ocsUSBDevice      `xml:"USBDEVICES"`
	Videos          []ocsVideo          `xml:"VIDEOS"`
	VirtualMachines []ocsVirtualMachine `xml:"VIRTUALMACHINES"`
	Softwares       []ocsSoftware       `xml:"SOFTWARES"`
}

type ocsHardware struct {
	Name           string `xml:"NAME"`
	Workgroup      string `xml:"WORKGROUP"`
	UserID         string `xml:"USERID"`
	LastLoggedUser string `xml:"LASTLOGGEDUSER"`
	OSName         string `xml:"OSNAME"`
	OSVersion      string `xml:"OSVERSION"`
	OSComments     string `xml:"OSCOMMENTS"`
	Arch           string `xml:"ARCH"`
	ProcessorT     string `xml:"PROCESSORT"`
	ProcessorN     int    `xml:"PROCESSORN"`
	Memory         string `xml:"MEMORY"`
	IPAddr         string `xml:"IPADDR"`
	UUID           string `xml:"UUID"`
	UserAgent      string `xml:"USERAGENT"`
}

type ocsBIOS struct {
	SManufacturer string `xml:"SMANUFACTURER"`
	MManufacturer string `xml:"MMANUFACTURER"`
	BManufacturer string `xml:"BMANUFACTURER"`
	SModel        string `xml:"SMODEL"`
	MModel        string `xml:"MMODEL"`
	SSN           string `xml:"SSN"`
	MSN           string `xml:"MSN"`
	BSN           string `xml:"BSN"`
	AssetTag      string `xml:"ASSETTAG"`
	BVersion      string `xml:"BVERSION"`
	BDate         string `xml:"BDATE"`
	Type          string `xml:"TYPE"`
}

type ocsCPU struct {
	Type    string `xml:"TYPE"`
	Name    string `xml:"NAME"`
	Cores   string `xml:"CORES"`
	Threads string `xml:"LOGICAL_CPUS"`
}

type ocsMemory struct {
	Caption      string `xml:"CAPTION"`
	Description  string `xml:"DESCRIPTION"`
	Capacity     string `xml:"CAPACITY"`
	Purpose      string `xml:"PURPOSE"`
	Type         string `xml:"TYPE"`
	Speed        string `xml:"SPEED"`
	NumSlots     string `xml:"NUMSLOTS"`
	SerialNumber string `xml:"SERIALNUMBER"`
	Manufacturer string `xml:"MANUFACTURER"`
}

type ocsMonitor struct {
	Caption         string `xml:"CAPTION"`
	Description     string `xml:"DESCRIPTION"`
	Type            string `xml:"TYPE"`
	Serial          string `xml:"SERIAL"`
	Manufacturer    string `xml:"MANUFACTURER"`
	ManufactureDate string `xml:"MANUFACTUREDATE"`
}

type ocsStorage struct {
	Manufacturer string `xml:"MANUFACTURER"`
	Name         string `xml:"NAME"`
	Model        string `xml:"MODEL"`
	Description  string `xml:"DESCRIPTION"`
	Type         string `xml:"TYPE"`
	DiskSize     string `xml:"DISKSIZE"`
	SerialNumber string `xml:"SERIALNUMBER"`
	Firmware     string `xml:"FIRMWARE"`
	Interface    string `xml:"INTERFACE"`
}

type ocsDrive struct {
	Letter     string `xml:"LETTER"`
	Type       string `xml:"TYPE"`
	FileSystem string `xml:"FILESYSTEM"`
	Total      string `xml:"TOTAL"`
	Free       string `xml:"FREE"`
	Volumn     string `xml:"VOLUMN"`
}

type ocsNetwork struct {
	Description string `xml:"DESCRIPTION"`
	Type        string `xml:"TYPE"`
	Speed       string `xml:"SPEED"`
	MACAddr     string `xml:"MACADDR"`
	Status      string `xml:"STATUS"`
	IPAddress   string `xml:"IPADDRESS"`
	IPMask      string `xml:"IPMASK"`
	IPGateway   string `xml:"IPGATEWAY"`
	IPDHCP      string `xml:"IPDHCP"`
	IPDNS       string `xml:"IPDNS"`
}

type ocsPrinter struct {
	Name    string `xml:"NAME"`
	Driver  string `xml:"DRIVER"`
	Port    string `xml:"PORT"`
	Network string `xml:"NETWORK"`
	Shared  string `xml:"SHARED"`
}

type ocsBattery struct {
	Name               string `xml:"NAME"`
	Manufacturer       string `xml:"MANUFACTURER"`
	SerialNumber       string `xml:"SERIALNUMBER"`
	Chemistry          string `xml:"CHEMISTRY"`
	DesignCapacity     string `xml:"DESIGNCAPACITY"`
	RealCapacity       string `xml:"REALCAPACITY"`
	DesignVoltage      string `xml:"DESIGNVOLTAGE"`
}

type ocsUSBDevice struct {
	Caption      string `xml:"CAPTION"`
	Name         string `xml:"NAME"`
	Manufacturer string `xml:"MANUFACTURER"`
	VendorID     string `xml:"VENDORID"`
	ProductID    string `xml:"PRODUCTID"`
	Serial       string `xml:"SERIAL"`
	Class        string `xml:"CLASS"`
}

type ocsVideo struct {
	Name       string `xml:"NAME"`
	Chipset    string `xml:"CHIPSET"`
	Memory     string `xml:"MEMORY"`
	Resolution string `xml:"RESOLUTION"`
}

type ocsVirtualMachine struct {
	Name   string `xml:"NAME"`
	VMType string `xml:"VMTYPE"`
	Status string `xml:"STATUS"`
	VCPU   string `xml:"VCPU"`
	Memory string `xml:"MEMORY"`
	UUID   string `xml:"UUID"`
}

type ocsSoftware struct {
	Publisher   string `xml:"PUBLISHER"`
	Name        string `xml:"NAME"`
	Version     string `xml:"VERSION"`
	InstallDate string `xml:"INSTALLDATE"`
	BitsWidth   string `xml:"BITSWIDTH"`
	Folder      string `xml:"FOLDER"`
}

// ParseOCSXML parses an OCS-Inventory agent XML request (<REQUEST><QUERY>...</QUERY>...</REQUEST>).
// For PROLOG/UPDATE queries, asset is nil and err is nil.
func ParseOCSXML(raw []byte) (string, *NormalizedAsset, error) {
	var req ocsRequest
	if err := xml.Unmarshal(raw, &req); err != nil {
		return "", nil, fmt.Errorf("decode OCS XML: %w", err)
	}
	query := strings.ToUpper(strings.TrimSpace(req.Query))
	if query == "" {
		return "", nil, errors.New("OCS XML missing <QUERY>")
	}
	if query != "INVENTORY" {
		return query, nil, nil
	}

	c := req.Content
	asset := &NormalizedAsset{
		Source:       "ocs",
		DeviceID:     strings.TrimSpace(req.DeviceID),
		Hostname:     strings.TrimSpace(c.Hardware.Name),
		Domain:       strings.TrimSpace(c.Hardware.Workgroup),
		UserName:     firstNonEmpty(c.Hardware.LastLoggedUser, c.Hardware.UserID),
		AgentVersion: strings.TrimSpace(c.Hardware.UserAgent),
		UUID:         strings.TrimSpace(c.Hardware.UUID),
		OSName:       strings.TrimSpace(c.Hardware.OSName),
		OSVersion:    strings.TrimSpace(c.Hardware.OSVersion),
		OSBuild:      strings.TrimSpace(c.Hardware.OSComments),
		OSArch:       strings.TrimSpace(c.Hardware.Arch),
		RAMMB:        parseLooseInt64(c.Hardware.Memory),
		Manufacturer: firstNonEmpty(c.BIOS.SManufacturer, c.BIOS.MManufacturer, c.BIOS.BManufacturer),
		Model:        firstNonEmpty(c.BIOS.SModel, c.BIOS.MModel),
		SerialNumber: CleanSerial(firstNonEmpty(c.BIOS.SSN, c.BIOS.MSN, c.BIOS.BSN)),
		AssetTag:     strings.TrimSpace(c.BIOS.AssetTag),
		BIOSVersion:  strings.TrimSpace(c.BIOS.BVersion),
		BIOSDate:     strings.TrimSpace(c.BIOS.BDate),
		ChassisType:  strings.TrimSpace(c.BIOS.Type),
		CollectedAt:  time.Now().UTC(),
	}
	if ip := strings.TrimSpace(c.Hardware.IPAddr); ip != "" {
		asset.IPAddresses = append(asset.IPAddresses, ip)
	}
	if asset.CPUName == "" && c.Hardware.ProcessorT != "" {
		asset.CPUName = strings.TrimSpace(c.Hardware.ProcessorT)
	}
	for _, cpu := range c.CPUs {
		if asset.CPUName == "" {
			asset.CPUName = firstNonEmpty(cpu.Type, cpu.Name)
		}
		asset.CPUCores += int(parseLooseInt64(cpu.Cores))
		asset.CPULogical += int(parseLooseInt64(cpu.Threads))
	}
	if asset.CPULogical == 0 && c.Hardware.ProcessorN > 0 {
		asset.CPULogical = c.Hardware.ProcessorN
	}

	var totalDIMM int64
	for _, m := range c.Memories {
		capMB := parseLooseInt64(m.Capacity)
		totalDIMM += capMB
		asset.Details.Memories = append(asset.Details.Memories, MemoryModule{
			Slot:         firstNonEmpty(m.NumSlots, m.Caption, m.Purpose),
			CapacityMB:   capMB,
			Type:         strings.TrimSpace(m.Type),
			SpeedMHz:     int(parseLooseInt64(m.Speed)),
			Manufacturer: strings.TrimSpace(m.Manufacturer),
			Serial:       CleanSerial(m.SerialNumber),
			Description:  strings.TrimSpace(m.Description),
		})
	}
	if asset.RAMMB == 0 && totalDIMM > 0 {
		asset.RAMMB = totalDIMM
	}

	for _, mon := range c.Monitors {
		asset.Details.Monitors = append(asset.Details.Monitors, MonitorInfo{
			Caption:         strings.TrimSpace(mon.Caption),
			Manufacturer:    strings.TrimSpace(mon.Manufacturer),
			Serial:          CleanSerial(mon.Serial),
			Description:     strings.TrimSpace(mon.Description),
			ManufactureDate: strings.TrimSpace(mon.ManufactureDate),
			Type:            strings.TrimSpace(mon.Type),
		})
	}

	for _, st := range c.Storages {
		asset.Details.Storages = append(asset.Details.Storages, StorageDevice{
			Name:         strings.TrimSpace(st.Name),
			Model:        firstNonEmpty(st.Model, st.Description),
			Manufacturer: strings.TrimSpace(st.Manufacturer),
			Serial:       CleanSerial(st.SerialNumber),
			Interface:    strings.TrimSpace(st.Interface),
			MediaType:    strings.TrimSpace(st.Type),
			SizeMB:       parseLooseInt64(st.DiskSize),
			Firmware:     strings.TrimSpace(st.Firmware),
		})
	}

	for _, d := range c.Drives {
		asset.Details.Drives = append(asset.Details.Drives, LogicalDrive{
			Letter:     firstNonEmpty(d.Letter, d.Type),
			Label:      strings.TrimSpace(d.Volumn),
			FileSystem: strings.TrimSpace(d.FileSystem),
			TotalMB:    parseLooseInt64(d.Total),
			FreeMB:     parseLooseInt64(d.Free),
		})
	}

	for _, n := range c.Networks {
		mac := strings.TrimSpace(n.MACAddr)
		ip := strings.TrimSpace(n.IPAddress)
		if ip != "" {
			asset.IPAddresses = append(asset.IPAddresses, ip)
		}
		if mac != "" {
			asset.MACAddresses = append(asset.MACAddresses, mac)
		}
		asset.Details.Networks = append(asset.Details.Networks, NetworkAdapter{
			Description: strings.TrimSpace(n.Description),
			MAC:         mac,
			IPAddress:   ip,
			IPMask:      strings.TrimSpace(n.IPMask),
			Gateway:     strings.TrimSpace(n.IPGateway),
			Speed:       strings.TrimSpace(n.Speed),
			Status:      strings.TrimSpace(n.Status),
			Type:        strings.TrimSpace(n.Type),
			DHCP:        strings.TrimSpace(n.IPDHCP),
			DNS:         strings.TrimSpace(n.IPDNS),
		})
	}

	for _, p := range c.Printers {
		netLow := strings.ToLower(strings.TrimSpace(p.Network))
		shLow := strings.ToLower(strings.TrimSpace(p.Shared))
		asset.Details.Printers = append(asset.Details.Printers, PrinterInfo{
			Name:    strings.TrimSpace(p.Name),
			Port:    strings.TrimSpace(p.Port),
			Driver:  strings.TrimSpace(p.Driver),
			Network: netLow == "1" || netLow == "true" || netLow == "yes",
			Shared:  shLow == "1" || shLow == "true" || shLow == "yes",
		})
	}

	for _, b := range c.Batteries {
		design := parseLooseFloat(b.DesignCapacity)
		full := parseLooseFloat(b.RealCapacity)
		asset.Details.Batteries = append(asset.Details.Batteries, BatteryInfo{
			Name:               strings.TrimSpace(b.Name),
			Manufacturer:       strings.TrimSpace(b.Manufacturer),
			Serial:             CleanSerial(b.SerialNumber),
			Chemistry:          strings.TrimSpace(b.Chemistry),
			DesignCapacity:     design,
			FullChargeCapacity: full,
			Voltage:            parseLooseFloat(b.DesignVoltage),
			HealthPct:          computeBatteryHealth(design, full),
		})
	}

	for _, u := range c.USBDevices {
		asset.Details.USBDevices = append(asset.Details.USBDevices, USBDevice{
			Name:         firstNonEmpty(u.Name, u.Caption),
			Manufacturer: strings.TrimSpace(u.Manufacturer),
			VendorID:     strings.TrimSpace(u.VendorID),
			ProductID:    strings.TrimSpace(u.ProductID),
			Serial:       CleanSerial(u.Serial),
			Class:        strings.TrimSpace(u.Class),
		})
	}

	for _, v := range c.Videos {
		asset.Details.Videos = append(asset.Details.Videos, VideoAdapter{
			Name:       strings.TrimSpace(v.Name),
			Chipset:    strings.TrimSpace(v.Chipset),
			MemoryMB:   parseLooseInt64(v.Memory),
			Resolution: strings.TrimSpace(v.Resolution),
		})
	}

	for _, vm := range c.VirtualMachines {
		asset.Details.VirtualMachines = append(asset.Details.VirtualMachines, VirtualMachine{
			Name:     strings.TrimSpace(vm.Name),
			VMType:   strings.TrimSpace(vm.VMType),
			Status:   strings.TrimSpace(vm.Status),
			VCPU:     int(parseLooseInt64(vm.VCPU)),
			MemoryMB: parseLooseInt64(vm.Memory),
			UUID:     strings.TrimSpace(vm.UUID),
		})
	}

	for _, sw := range c.Softwares {
		name := strings.TrimSpace(sw.Name)
		if name == "" {
			continue
		}
		asset.Details.Software = append(asset.Details.Software, SoftwareItem{
			Name:         name,
			Version:      strings.TrimSpace(sw.Version),
			Publisher:    strings.TrimSpace(sw.Publisher),
			InstallDate:  strings.TrimSpace(sw.InstallDate),
			Architecture: strings.TrimSpace(sw.BitsWidth),
			Folder:       strings.TrimSpace(sw.Folder),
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
	return query, asset, nil
}

// BuildOCSPrologResponse returns the standard OCS XML REPLY instructing the agent
// to send its full inventory immediately.
func BuildOCSPrologResponse(prologFreqHours int) []byte {
	if prologFreqHours <= 0 {
		prologFreqHours = 24
	}
	return []byte(fmt.Sprintf(
		"<?xml version='1.0' encoding='UTF-8'?>\n<REPLY>\n  <RESPONSE>SEND</RESPONSE>\n  <PROLOG_FREQ>%d</PROLOG_FREQ>\n  <INVENTORY_ON_STARTUP>1</INVENTORY_ON_STARTUP>\n</REPLY>\n",
		prologFreqHours,
	))
}

// BuildOCSAccountUpdateResponse acknowledges an OCS INVENTORY submission.
func BuildOCSAccountUpdateResponse() []byte {
	return []byte("<?xml version='1.0' encoding='UTF-8'?>\n<REPLY>\n  <RESPONSE>ACCOUNT_UPDATE</RESPONSE>\n</REPLY>\n")
}

func parseLooseInt64(s string) int64 {
	return int64(parseLooseFloat(s))
}

func parseLooseFloat(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var b strings.Builder
	for i, r := range s {
		if (r >= '0' && r <= '9') || r == '.' || (r == '-' && i == 0) {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break
		}
	}
	var val float64
	_, _ = fmt.Sscanf(b.String(), "%f", &val)
	return val
}
