package rustdesk

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/config"
)

// Installation describes a detected RustDesk client on the endpoint.
type Installation struct {
	ExePath     string
	ServiceName string
	Sidecar     bool
}

// InstallResult summarizes the outcome of EnsureInstalledAndConfigured.
type InstallResult struct {
	Installed      bool
	AlreadyPresent bool
	Configured     bool
	ServiceStarted bool
	Sidecar        bool
	ExePath        string
	ServiceName    string
	PeerID         string
	Warning        string
}

// InstallerMeta captures server headers describing the bundled RustDesk MSI.
type InstallerMeta struct {
	Sidecar bool
	SHA256  string
}

// ResolveInstallerURL builds the full HTTPS URL to the server's bundled RustDesk MSI.
func ResolveInstallerURL(st *config.State) string {
	if st == nil {
		return ""
	}
	raw := strings.TrimSpace(st.RustDeskInstallerURL)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	base := strings.TrimRight(strings.TrimSpace(st.ServerURL), "/")
	if base == "" && strings.TrimSpace(st.AgentWSURL) != "" {
		if u, err := url.Parse(strings.TrimSpace(st.AgentWSURL)); err == nil && u.Host != "" {
			scheme := "https"
			if u.Scheme == "ws" {
				scheme = "http"
			}
			base = scheme + "://" + u.Host
		}
	}
	if base == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return base + raw
}

func buildHTTPClient(caPath string, timeout time.Duration) (*http.Client, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if strings.TrimSpace(caPath) != "" {
		caPEM, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("read CA certificate %s: %w", caPath, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("parse pinned CA certificate failed")
		}
		tlsCfg.RootCAs = pool
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
		},
	}, nil
}

// ProbeInstaller sends a HEAD request to discover whether the server bundles a sidecar fork MSI.
func ProbeInstaller(ctx context.Context, installerURL, caPath string) (InstallerMeta, error) {
	client, err := buildHTTPClient(caPath, 15*time.Second)
	if err != nil {
		return InstallerMeta{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, installerURL, nil)
	if err != nil {
		return InstallerMeta{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return InstallerMeta{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return InstallerMeta{}, fmt.Errorf("installer probe returned HTTP %d", resp.StatusCode)
	}
	sidecar, _ := strconv.ParseBool(strings.TrimSpace(resp.Header.Get("X-RustDesk-Sidecar")))
	return InstallerMeta{
		Sidecar: sidecar,
		SHA256:  strings.ToLower(strings.TrimSpace(resp.Header.Get("X-RustDesk-SHA256"))),
	}, nil
}

// DownloadInstaller streams the bundled RustDesk MSI to destPath and verifies X-RustDesk-SHA256.
func DownloadInstaller(ctx context.Context, installerURL, caPath, destPath string) (InstallerMeta, error) {
	client, err := buildHTTPClient(caPath, 5*time.Minute)
	if err != nil {
		return InstallerMeta{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, installerURL, nil)
	if err != nil {
		return InstallerMeta{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return InstallerMeta{}, fmt.Errorf("download RustDesk MSI: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return InstallerMeta{}, fmt.Errorf("download RustDesk MSI returned HTTP %d", resp.StatusCode)
	}

	tmpPath := destPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return InstallerMeta{}, fmt.Errorf("create temp MSI file: %w", err)
	}

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return InstallerMeta{}, fmt.Errorf("stream RustDesk MSI: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return InstallerMeta{}, err
	}

	gotHash := hex.EncodeToString(h.Sum(nil))
	wantHash := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-RustDesk-SHA256")))
	if wantHash != "" && gotHash != wantHash {
		_ = os.Remove(tmpPath)
		return InstallerMeta{}, fmt.Errorf("RustDesk MSI SHA-256 mismatch: got %s, expected %s", gotHash, wantHash)
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return InstallerMeta{}, fmt.Errorf("finalize RustDesk MSI file: %w", err)
	}

	sidecar, _ := strconv.ParseBool(strings.TrimSpace(resp.Header.Get("X-RustDesk-Sidecar")))
	return InstallerMeta{
		Sidecar: sidecar,
		SHA256:  gotHash,
	}, nil
}
