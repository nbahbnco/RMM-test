package rustdesk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ivan/rmm/internal/agent/config"
)

func TestResolveInstallerURL(t *testing.T) {
	st := &config.State{
		ServerURL:            "https://192.168.100.187:8443/",
		RustDeskInstallerURL: "/api/v1/rustdesk/installer/windows/amd64",
	}
	if got := ResolveInstallerURL(st); got != "https://192.168.100.187:8443/api/v1/rustdesk/installer/windows/amd64" {
		t.Fatalf("ResolveInstallerURL with ServerURL = %q", got)
	}

	stWS := &config.State{
		AgentWSURL:           "wss://rmm.example.com:8443/agent/ws",
		RustDeskInstallerURL: "/api/v1/rustdesk/installer/windows/amd64",
	}
	if got := ResolveInstallerURL(stWS); got != "https://rmm.example.com:8443/api/v1/rustdesk/installer/windows/amd64" {
		t.Fatalf("ResolveInstallerURL fallback from AgentWSURL = %q", got)
	}

	stAbs := &config.State{
		RustDeskInstallerURL: "https://cdn.example.com/rmm-rustdesk.msi",
	}
	if got := ResolveInstallerURL(stAbs); got != "https://cdn.example.com/rmm-rustdesk.msi" {
		t.Fatalf("ResolveInstallerURL absolute = %q", got)
	}
}

func TestProbeAndDownloadInstaller(t *testing.T) {
	payload := []byte("fake-msi-payload-for-sha256-verification")
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RustDesk-SHA256", wantSHA)
		w.Header().Set("X-RustDesk-Sidecar", "true")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	meta, err := ProbeInstaller(context.Background(), srv.URL, "")
	if err != nil {
		t.Fatalf("ProbeInstaller failed: %v", err)
	}
	if !meta.Sidecar || meta.SHA256 != wantSHA {
		t.Fatalf("unexpected probe meta: %+v", meta)
	}

	dest := filepath.Join(t.TempDir(), "bundle.msi")
	dlMeta, err := DownloadInstaller(context.Background(), srv.URL, "", dest)
	if err != nil {
		t.Fatalf("DownloadInstaller failed: %v", err)
	}
	if !dlMeta.Sidecar || dlMeta.SHA256 != wantSHA {
		t.Fatalf("unexpected download meta: %+v", dlMeta)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded payload mismatch: err=%v len=%d", err, len(got))
	}
}

func TestDownloadInstallerRejectsHashMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RustDesk-SHA256", "0000000000000000000000000000000000000000000000000000000000000000")
		_, _ = w.Write([]byte("corrupted-msi"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "bundle.msi")
	if _, err := DownloadInstaller(context.Background(), srv.URL, "", dest); err == nil {
		t.Fatal("expected SHA-256 mismatch error, got nil")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("corrupted MSI should not remain on disk")
	}
}
