package inventory

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/ivan/rmm/pkg/protocol"
)

func resetDeepHWCacheForTest(cacheFile string) {
	deepHWCacheMu.Lock()
	defer deepHWCacheMu.Unlock()
	deepHWCache = nil
	deepHWCacheFile = cacheFile
}

func TestCleanSerial(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"To be filled by O.E.M.", ""},
		{"to be filled by oem", ""},
		{"Default string", ""},
		{"System Serial Number", ""},
		{"None", ""},
		{"N/A", ""},
		{"00000000", ""},
		{"0000-0000-0000", ""},
		{"0.0.0", ""},
		{"PF3XYZ12", "PF3XYZ12"},
		{"  S64ENX0R123456A  ", "S64ENX0R123456A"},
	}
	for _, tc := range cases {
		if got := CleanSerial(tc.in); got != tc.want {
			t.Errorf("CleanSerial(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDeepHWCacheTTLAndPersistence(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "deep_hw_cache.json")
	resetDeepHWCacheForTest(cachePath)
	t.Cleanup(func() { resetDeepHWCacheForTest("") })

	baseTime := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	// Empty cache should collect.
	if !shouldCollectDeepHW(baseTime, false) {
		t.Fatal("expected empty cache to trigger deep hardware collection")
	}

	snap := DeepHardwareSnapshot{
		CollectedAt:      baseTime,
		BIOSDate:         "2025-05-01",
		AssetTag:         "ASSET-001",
		BaseBoardProduct: "Pro B650M",
		BaseBoardSerial:  "MB-12345",
		MemorySlotsTotal: 4,
		MemoryModules: []protocol.MemoryModuleInfo{
			{DeviceLocator: "DIMM A1", CapacityMB: 16384, SpeedMHz: 4800, MemoryType: "DDR5", Manufacturer: "Crucial", SerialNumber: "CR123"},
		},
		PhysicalDisks: []protocol.PhysicalDiskInfo{
			{Model: "Samsung 990 PRO", SerialNumber: "S6Z2", BusType: "NVMe", MediaType: "NVMe SSD", SizeGB: 931.5, HealthStatus: "Healthy", OperationalStatus: "OK"},
		},
	}
	storeDeepHW(snap)

	// Within 24h TTL on background scan: skip collection.
	if shouldCollectDeepHW(baseTime.Add(6*time.Hour), false) {
		t.Fatal("expected background scan at +6h to reuse 24h cache")
	}
	if shouldCollectDeepHW(baseTime.Add(23*time.Hour+59*time.Minute), false) {
		t.Fatal("expected background scan at +23h59m to reuse 24h cache")
	}
	// Forced (on-demand job) always collects.
	if !shouldCollectDeepHW(baseTime.Add(1*time.Minute), true) {
		t.Fatal("expected forced on-demand scan to bypass 24h cache")
	}
	// After 24h TTL: collect again.
	if !shouldCollectDeepHW(baseTime.Add(24*time.Hour), false) {
		t.Fatal("expected background scan at +24h to refresh deep hardware")
	}

	// Simulate agent restart: clear in-memory pointer and reload from disk.
	deepHWCacheMu.Lock()
	deepHWCache = nil
	deepHWCacheMu.Unlock()

	if shouldCollectDeepHW(baseTime.Add(6*time.Hour), false) {
		t.Fatal("expected persisted cache to survive restart within 24h TTL")
	}

	cached := getCachedDeepHW()
	if cached == nil {
		t.Fatal("expected cached snapshot to load from disk")
	}
	var hw protocol.HardwareInfo
	applyDeepHW(&hw, cached)
	if hw.AssetTag != "ASSET-001" || hw.MemorySlotsTotal != 4 || len(hw.MemoryModules) != 1 || len(hw.PhysicalDisks) != 1 {
		t.Fatalf("unexpected applied deep hardware: %+v", hw)
	}
	if hw.DeepHWCollectedAt == nil || !hw.DeepHWCollectedAt.Equal(baseTime) {
		t.Fatalf("unexpected DeepHWCollectedAt: %v", hw.DeepHWCollectedAt)
	}
}

func TestSanitizeHardwareDeepFields(t *testing.T) {
	hw := protocol.HardwareInfo{
		SerialNumber:    "To be filled by O.E.M.",
		AssetTag:        "Default string",
		BaseBoardSerial: "0000000000",
		MemoryModules:   []protocol.MemoryModuleInfo{{SerialNumber: "N/A"}, {SerialNumber: "MEM123"}},
		PhysicalDisks:   []protocol.PhysicalDiskInfo{{SerialNumber: "None"}, {SerialNumber: "DSK456"}},
		Monitors:        []protocol.MonitorInfo{{SerialNumber: "0000"}, {SerialNumber: "MON789"}},
		Batteries:       []protocol.BatteryInfo{{SerialNumber: "Unknown"}, {SerialNumber: "BAT012"}},
	}
	sanitizeHardwareDeepFields(&hw)
	if hw.SerialNumber != "" || hw.AssetTag != "" || hw.BaseBoardSerial != "" {
		t.Fatalf("expected bogus top-level serials cleared: %+v", hw)
	}
	if hw.MemoryModules[0].SerialNumber != "" || hw.MemoryModules[1].SerialNumber != "MEM123" {
		t.Fatalf("unexpected memory serials: %+v", hw.MemoryModules)
	}
	if hw.PhysicalDisks[0].SerialNumber != "" || hw.PhysicalDisks[1].SerialNumber != "DSK456" {
		t.Fatalf("unexpected disk serials: %+v", hw.PhysicalDisks)
	}
	if hw.Monitors[0].SerialNumber != "" || hw.Monitors[1].SerialNumber != "MON789" {
		t.Fatalf("unexpected monitor serials: %+v", hw.Monitors)
	}
	if hw.Batteries[0].SerialNumber != "" || hw.Batteries[1].SerialNumber != "BAT012" {
		t.Fatalf("unexpected battery serials: %+v", hw.Batteries)
	}
}

func TestHardwareInfoDeepJSONRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	hw := protocol.HardwareInfo{
		Manufacturer:      "Dell Inc.",
		Model:             "Latitude 5540",
		BIOSDate:          "2025-11-10",
		AssetTag:          "IT-9921",
		BaseBoardProduct:  "0ABCD1",
		BaseBoardSerial:   "BB9988",
		MemorySlotsTotal:  2,
		DeepHWCollectedAt: &now,
		MemoryModules:     []protocol.MemoryModuleInfo{{DeviceLocator: "DIMM A", CapacityMB: 16384, SpeedMHz: 4800, MemoryType: "DDR5"}},
		PhysicalDisks:     []protocol.PhysicalDiskInfo{{Model: "Kioxia NVMe", BusType: "NVMe", MediaType: "NVMe SSD", SizeGB: 476.9, HealthStatus: "Healthy"}},
		Monitors:          []protocol.MonitorInfo{{Manufacturer: "DEL", Name: "DELL U2723QE", SerialNumber: "CN0ABC", Year: 2024, Week: 12, Active: true}},
		NetworkAdapters:   []protocol.NetworkAdapterDetail{{Description: "Intel I219-LM", Gateways: []string{"192.168.1.1"}, DNSServers: []string{"192.168.1.2"}, DHCPEnabled: true, LinkSpeed: "1 Gbps", Status: "Up"}},
		GPUs:              []protocol.GPUInfo{{Name: "Intel Iris Xe", Vendor: "Intel", VRAMMB: 1024, DriverVersion: "31.0.101", Resolution: "1920x1080"}},
		Batteries:         []protocol.BatteryInfo{{Name: "DELL 54Wh", Chemistry: "Lithium-ion", DesignedCapacityMWh: 54000, FullChargedMWh: 49680, HealthPercent: 92.0}},
		Printers:          []protocol.PrinterInfo{{Name: "HP LaserJet", Port: "IP_192.168.1.50", Network: true, Status: "OK"}},
		USBDevices:        []protocol.USBDeviceInfo{{Name: "Logitech Receiver", VID: "046D", PID: "C52B", PNPClass: "USB", Status: "OK"}},
		VirtualMachines:   []protocol.VirtualMachineInfo{{Name: "LabDC", ID: "1111-2222", State: "Running"}},
	}
	raw, err := json.Marshal(hw)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got protocol.HardwareInfo
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.Monitors) != 1 || got.Monitors[0].Name != "DELL U2723QE" ||
		len(got.Batteries) != 1 || got.Batteries[0].HealthPercent != 92.0 ||
		len(got.USBDevices) != 1 || got.USBDevices[0].VID != "046D" ||
		len(got.VirtualMachines) != 1 || got.VirtualMachines[0].State != "Running" {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
}
