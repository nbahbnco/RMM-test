//go:build !windows

package inventory

import (
	"bufio"
	"context"
	"math"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ivan/rmm/pkg/protocol"
)

type platformSamplerState struct {
	mu        sync.Mutex
	hasCPU    bool
	prevTotal uint64
	prevIdle  uint64
}

func (s *Sampler) collectPlatformTelemetry(_ context.Context) (*protocol.TelemetryPayload, error) {
	cpuPct := s.sampleUnixCPU()
	memPct, memUsedMB, memTotalMB := readUnixMem()
	disks := readUnixDisks()
	uptime := readUnixUptime()

	return &protocol.TelemetryPayload{
		CollectedAt:   time.Now().UTC(),
		CPUPercent:    cpuPct,
		MemoryPercent: memPct,
		MemoryUsedMB:  memUsedMB,
		MemoryTotalMB: memTotalMB,
		UptimeSeconds: uptime,
		Disks:         disks,
	}, nil
}

func collectPlatformInventory(
	_ context.Context,
	jobID string,
	_ *protocol.InventoryJobPayload,
	emit func(string),
) (*protocol.InventoryReportPayload, error) {
	if emit != nil {
		emit("[inventory] collecting Unix host inventory...")
	}
	_, _, memTotalMB := readUnixMem()
	disks := readUnixDisks()
	uptime := readUnixUptime()
	ips, macs := collectUnixNet()

	var diskInv []protocol.DiskInventory
	for _, d := range disks {
		diskInv = append(diskInv, protocol.DiskInventory{
			DeviceID:    d.DeviceID,
			TotalGB:     d.TotalGB,
			FreeGB:      d.FreeGB,
			UsedPercent: d.UsedPercent,
			FreePercent: d.FreePercent,
		})
	}

	boot := time.Now().UTC().Add(-time.Duration(uptime) * time.Second)
	rep := &protocol.InventoryReportPayload{
		CollectedAt:  time.Now().UTC(),
		TriggerJobID: jobID,
		Hardware: protocol.HardwareInfo{
			Manufacturer:  readTrimFile("/sys/devices/virtual/dmi/id/sys_vendor"),
			Model:         readTrimFile("/sys/devices/virtual/dmi/id/product_name"),
			SerialNumber:  readTrimFile("/sys/devices/virtual/dmi/id/product_serial"),
			BIOSVersion:   readTrimFile("/sys/devices/virtual/dmi/id/bios_version"),
			CPUCores:      runtime.NumCPU(),
			CPULogical:    runtime.NumCPU(),
			TotalRAMMB:    memTotalMB,
			IPAddresses:   ips,
			MACAddresses:  macs,
			OSName:        runtime.GOOS,
			OSBuild:       runtime.GOARCH,
			LastBootAt:    &boot,
			UptimeSeconds: uptime,
		},
		Disks: diskInv,
	}
	return rep, nil
}

func (s *Sampler) sampleUnixCPU() float64 {
	idle, total, ok := readProcStat()
	if !ok {
		return 0
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if !s.state.hasCPU {
		s.state.prevIdle = idle
		s.state.prevTotal = total
		s.state.hasCPU = true
		return 0
	}
	dIdle := idle - s.state.prevIdle
	dTotal := total - s.state.prevTotal
	s.state.prevIdle = idle
	s.state.prevTotal = total
	if dTotal == 0 {
		return 0
	}
	pct := float64(dTotal-dIdle) / float64(dTotal) * 100.0
	return math.Round(pct*10) / 10
}

func readProcStat() (idle, total uint64, ok bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	for i := 1; i < len(fields); i++ {
		v, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			continue
		}
		total += v
		if i == 4 || i == 5 {
			idle += v
		}
	}
	return idle, total, true
}

func readUnixMem() (pct float64, usedMB, totalMB uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	defer func() { _ = f.Close() }()
	var totalKB, availKB uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Fields(sc.Text())
		if len(parts) < 2 {
			continue
		}
		val, _ := strconv.ParseUint(parts[1], 10, 64)
		switch parts[0] {
		case "MemTotal:":
			totalKB = val
		case "MemAvailable:":
			availKB = val
		}
	}
	if totalKB == 0 {
		return 0, 0, 0
	}
	usedKB := totalKB - availKB
	return math.Round(float64(usedKB)/float64(totalKB)*1000) / 10, usedKB / 1024, totalKB / 1024
}

func readUnixDisks() []protocol.DiskTelemetry {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil || st.Blocks == 0 {
		return []protocol.DiskTelemetry{}
	}
	total := float64(st.Blocks) * float64(st.Bsize)
	free := float64(st.Bavail) * float64(st.Bsize)
	freePct := math.Round((free/total)*1000) / 10
	return []protocol.DiskTelemetry{
		{
			DeviceID:    "/",
			TotalGB:     math.Round((total/(1024*1024*1024))*100) / 100,
			FreeGB:      math.Round((free/(1024*1024*1024))*100) / 100,
			UsedPercent: math.Round((100-freePct)*10) / 10,
			FreePercent: freePct,
		},
	}
}

func readUnixUptime() uint64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	parts := strings.Fields(string(b))
	if len(parts) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0
	}
	return uint64(f)
}

func collectUnixNet() (ips, macs []string) {
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		if hw := iface.HardwareAddr.String(); hw != "" {
			macs = append(macs, hw)
		}
		addrs, _ := iface.Addrs()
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

func readTrimFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
