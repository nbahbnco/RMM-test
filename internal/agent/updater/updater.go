package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/config"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

const healthyFileName = "healthy.json"

type HealthyMarker struct {
	Version   string    `json:"version"`
	PID       int       `json:"pid"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RecordHealthy writes an atomic health marker proving the agent successfully connected over mTLS.
// The A/B self-updater polls this file after swapping binaries to verify the new build is healthy.
func RecordHealthy(stateDir, version string) error {
	if stateDir == "" {
		return nil
	}
	_ = os.MkdirAll(stateDir, 0o700)
	m := HealthyMarker{
		Version:   version,
		PID:       os.Getpid(),
		UpdatedAt: time.Now().UTC(),
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	target := filepath.Join(stateDir, healthyFileName)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(target)
		return os.Rename(tmp, target)
	}
	return nil
}

func ReadHealthy(stateDir string) (*HealthyMarker, error) {
	b, err := os.ReadFile(filepath.Join(stateDir, healthyFileName))
	if err != nil {
		return nil, err
	}
	var m HealthyMarker
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// StageAndTriggerUpdate verifies the Ed25519 signature, downloads the signed binary from SeaweedFS,
// validates SHA-256, and spawns a detached A/B updater process that swaps & health-checks the service.
func StageAndTriggerUpdate(
	ctx context.Context,
	pubKeyHex string,
	stateDir string,
	req *protocol.AgentUpdateJobPayload,
	emit func(string),
) (alreadyInstalled bool, err error) {
	if req == nil {
		return false, fmt.Errorf("missing agent_update payload")
	}
	if emit == nil {
		emit = func(string) {}
	}
	if !strings.EqualFold(req.OS, runtime.GOOS) || !strings.EqualFold(req.Arch, runtime.GOARCH) {
		return false, fmt.Errorf("release platform %s/%s does not match host %s/%s", req.OS, req.Arch, runtime.GOOS, runtime.GOARCH)
	}
	if !req.Force && strings.EqualFold(strings.TrimSpace(req.Version), config.AgentVersion) {
		emit(fmt.Sprintf("[self-update] agent is already running v%s — skipping update.", config.AgentVersion))
		return true, nil
	}

	emit(fmt.Sprintf("[self-update] verifying Ed25519 signature for agent v%s (%s/%s)...", req.Version, req.OS, req.Arch))
	if err := pki.VerifyAgentRelease(pubKeyHex, req.Version, req.OS, req.Arch, req.SHA256, req.SignatureHex); err != nil {
		return false, fmt.Errorf("signature verification failed: %w", err)
	}
	emit("[self-update] Ed25519 signature verified against pinned control-plane key.")

	curExe, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("resolve current executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(curExe); err == nil {
		curExe = resolved
	}
	exeDir := filepath.Dir(curExe)
	slotB := filepath.Join(exeDir, "rmm-agent.exe.slot_b")
	slotA := filepath.Join(exeDir, "rmm-agent.exe.slot_a")

	emit(fmt.Sprintf("[self-update] downloading v%s from SeaweedFS S3...", req.Version))
	actualSHA, written, err := downloadWithVerify(ctx, req.DownloadURL, slotB)
	if err != nil {
		_ = os.Remove(slotB)
		return false, fmt.Errorf("download agent binary: %w", err)
	}
	if !strings.EqualFold(actualSHA, strings.TrimSpace(req.SHA256)) {
		_ = os.Remove(slotB)
		return false, fmt.Errorf("SHA-256 mismatch: expected %s got %s", req.SHA256, actualSHA)
	}
	emit(fmt.Sprintf("[self-update] verified %d bytes (SHA-256 %s).", written, actualSHA[:16]))

	if err := triggerPlatformSwap(curExe, slotB, slotA, stateDir, req.Version, emit); err != nil {
		_ = os.Remove(slotB)
		return false, err
	}
	return false, nil
}

func downloadWithVerify(ctx context.Context, url, destPath string) (shaHex string, size int64, err error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, fmt.Errorf("HTTP %d from SeaweedFS", resp.StatusCode)
	}

	tmp := destPath + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return "", 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return "", 0, closeErr
	}
	if err := os.Rename(tmp, destPath); err != nil {
		_ = os.Remove(destPath)
		if err2 := os.Rename(tmp, destPath); err2 != nil {
			_ = os.Remove(tmp)
			return "", 0, err2
		}
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
