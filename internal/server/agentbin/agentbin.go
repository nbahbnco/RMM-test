package agentbin

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ivan/rmm/internal/agent/config"
)

// Version is the matching agent version bundled with this server build.
const Version = config.AgentVersion

//go:embed assets
var embeddedAssets embed.FS

// Binary describes a built-in (or locally staged) agent binary ready for distribution.
type Binary struct {
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Filename  string `json:"filename"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Source    string `json:"source"` // "embedded" or "filesystem"
	Data      []byte `json:"-"`
}

type targetSpec struct {
	osName       string
	arch         string
	assetName    string
	downloadName string
	fallbackName string
}

var supportedTargets = []targetSpec{
	{
		osName:       "windows",
		arch:         "amd64",
		assetName:    "rmm-agent-windows-amd64.exe",
		downloadName: "rmm-agent.exe",
		fallbackName: "rmm-agent.exe",
	},
	{
		osName:       "linux",
		arch:         "amd64",
		assetName:    "rmm-agent-linux-amd64",
		downloadName: "rmm-agent",
		fallbackName: "rmm-agent",
	},
}

// List returns all matching agent binaries available to the server, preferring binaries
// compiled directly into the server via go:embed and falling back to adjacent filesystem
// binaries (for local development without re-embedding).
func List() []Binary {
	return listFromDirs(defaultSearchDirs())
}

// Get returns the matching built-in agent binary for the requested OS and architecture.
func Get(osName, arch string) (*Binary, bool) {
	return getFromDirs(osName, arch, defaultSearchDirs())
}

func listFromDirs(searchDirs []string) []Binary {
	out := make([]Binary, 0, len(supportedTargets))
	for _, spec := range supportedTargets {
		if bin, ok := loadTarget(spec, searchDirs); ok {
			out = append(out, *bin)
		}
	}
	return out
}

func getFromDirs(osName, arch string, searchDirs []string) (*Binary, bool) {
	osName = strings.ToLower(strings.TrimSpace(osName))
	arch = strings.ToLower(strings.TrimSpace(arch))
	for _, spec := range supportedTargets {
		if spec.osName == osName && spec.arch == arch {
			return loadTarget(spec, searchDirs)
		}
	}
	return nil, false
}

func loadTarget(spec targetSpec, searchDirs []string) (*Binary, bool) {
	if data, err := embeddedAssets.ReadFile("assets/" + spec.assetName); err == nil && len(data) > 0 {
		return makeBinary(spec, "embedded", data), true
	}

	for _, dir := range searchDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		for _, candidate := range []string{spec.assetName, spec.fallbackName} {
			p := filepath.Join(dir, candidate)
			info, err := os.Stat(p)
			if err != nil || info.IsDir() || info.Size() == 0 {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil || len(data) == 0 {
				continue
			}
			return makeBinary(spec, "filesystem", data), true
		}
	}

	return nil, false
}

func makeBinary(spec targetSpec, source string, data []byte) *Binary {
	sum := sha256.Sum256(data)
	return &Binary{
		Version:   Version,
		OS:        spec.osName,
		Arch:      spec.arch,
		Filename:  spec.downloadName,
		SHA256:    hex.EncodeToString(sum[:]),
		SizeBytes: int64(len(data)),
		Source:    source,
		Data:      data,
	}
}

func defaultSearchDirs() []string {
	var dirs []string
	if envDir := strings.TrimSpace(os.Getenv("RMM_AGENT_BIN_DIR")); envDir != "" {
		dirs = append(dirs, envDir)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		dirs = append(dirs, exeDir, filepath.Join(exeDir, "agent-bins"))
	}
	if cwd, err := os.Getwd(); err == nil {
		dirs = append(dirs, filepath.Join(cwd, "bin"), cwd)
	}
	return dirs
}

// DownloadPath returns the canonical HTTP download path for a target OS/arch.
func DownloadPath(osName, arch string) string {
	return fmt.Sprintf("/api/v1/agent-binary/%s/%s", strings.ToLower(osName), strings.ToLower(arch))
}

// RustDeskInstaller describes a bundled RustDesk Windows MSI (either the isolated
// RMM sidecar fork rmm-rustdesk-windows-amd64.msi or a bundled upstream MSI).
type RustDeskInstaller struct {
	Filename  string `json:"filename"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Source    string `json:"source"`  // "embedded" or "filesystem"
	Sidecar   bool   `json:"sidecar"` // true when built from the isolated RMMRustDesk fork
	Data      []byte `json:"-"`
}

var rustdeskInstallerSpecs = []struct {
	assetName string
	sidecar   bool
}{
	{assetName: "rmm-rustdesk-windows-amd64.msi", sidecar: true},
	{assetName: "rustdesk-windows-amd64.msi", sidecar: false},
}

// GetRustDeskInstaller returns the bundled Windows RustDesk MSI if embedded or staged on disk,
// preferring the isolated RMMRustDesk sidecar fork over a vanilla MSI.
func GetRustDeskInstaller() (*RustDeskInstaller, bool) {
	return getRustDeskInstallerFromDirs(defaultSearchDirs())
}

func getRustDeskInstallerFromDirs(searchDirs []string) (*RustDeskInstaller, bool) {
	for _, spec := range rustdeskInstallerSpecs {
		if data, err := embeddedAssets.ReadFile("assets/" + spec.assetName); err == nil && len(data) > 0 {
			sum := sha256.Sum256(data)
			return &RustDeskInstaller{
				Filename:  spec.assetName,
				SHA256:    hex.EncodeToString(sum[:]),
				SizeBytes: int64(len(data)),
				Source:    "embedded",
				Sidecar:   spec.sidecar,
				Data:      data,
			}, true
		}
	}
	for _, spec := range rustdeskInstallerSpecs {
		for _, dir := range searchDirs {
			if strings.TrimSpace(dir) == "" {
				continue
			}
			p := filepath.Join(dir, spec.assetName)
			info, err := os.Stat(p)
			if err != nil || info.IsDir() || info.Size() == 0 {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil || len(data) == 0 {
				continue
			}
			sum := sha256.Sum256(data)
			return &RustDeskInstaller{
				Filename:  spec.assetName,
				SHA256:    hex.EncodeToString(sum[:]),
				SizeBytes: int64(len(data)),
				Source:    "filesystem",
				Sidecar:   spec.sidecar,
				Data:      data,
			}, true
		}
	}
	return nil, false
}

// RustDeskInstallerDownloadPath returns the canonical HTTP download path for the bundled RustDesk MSI.
func RustDeskInstallerDownloadPath() string {
	return "/api/v1/rustdesk/installer/windows/amd64"
}

// GetAgentMSI returns the compiled WiX Windows x64 MSI installer (rmm-agent-windows-amd64.msi)
// if embedded in assets/ or staged on disk.
func GetAgentMSI() (*Binary, bool) {
	spec := targetSpec{
		osName:       "windows",
		arch:         "amd64",
		assetName:    "rmm-agent-windows-amd64.msi",
		downloadName: "rmm-agent-windows-amd64.msi",
		fallbackName: "rmm-agent.msi",
	}
	return loadTarget(spec, defaultSearchDirs())
}

// AgentMSIDownloadPath returns the canonical HTTP download path for the WiX Windows agent MSI.
func AgentMSIDownloadPath() string {
	return "/api/v1/agent-installer/windows/amd64"
}
