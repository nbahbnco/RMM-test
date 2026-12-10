package sysinfo

import (
	"os"
	"runtime"

	"github.com/ivan/rmm/internal/agent/config"
	"github.com/ivan/rmm/pkg/protocol"
)

func CollectHello() protocol.HelloPayload {
	hostname, _ := os.Hostname()
	osVer, totalRAM, activeUser, rdID := platformDetails()
	return protocol.HelloPayload{
		Hostname:     hostname,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		OSVersion:    osVer,
		AgentVersion: config.AgentVersion,
		CPUCount:     runtime.NumCPU(),
		TotalRAMMB:   totalRAM,
		ActiveUser:   activeUser,
		RustDeskID:   rdID,
	}
}

func CollectHeartbeat(uptimeSec uint64) protocol.HeartbeatPayload {
	_, _, activeUser, rdID := platformDetails()
	return protocol.HeartbeatPayload{
		UptimeSeconds: uptimeSec,
		ActiveUser:    activeUser,
		RustDeskID:    rdID,
	}
}
