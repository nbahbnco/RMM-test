package agentbin

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFromFilesystemFallback(t *testing.T) {
	// Embedded assets take precedence over the filesystem; the fallback path is only
	// exercisable on a clean checkout where no agent binaries have been staged.
	for _, name := range []string{"rmm-agent-windows-amd64.exe", "rmm-agent-linux-amd64"} {
		if _, err := embeddedAssets.ReadFile("assets/" + name); err == nil {
			t.Skipf("embedded asset %s is staged in assets/; skipping filesystem fallback test", name)
		}
	}

	dir := t.TempDir()
	winPayload := []byte("MZ-fake-windows-agent-binary-payload")
	if err := os.WriteFile(filepath.Join(dir, "rmm-agent.exe"), winPayload, 0o644); err != nil {
		t.Fatalf("write fake windows binary: %v", err)
	}

	bins := listFromDirs([]string{dir})
	if len(bins) != 1 {
		t.Fatalf("expected 1 binary, got %d", len(bins))
	}
	b := bins[0]
	if b.Version != Version {
		t.Fatalf("expected version %q, got %q", Version, b.Version)
	}
	if b.OS != "windows" || b.Arch != "amd64" || b.Filename != "rmm-agent.exe" {
		t.Fatalf("unexpected target metadata: %+v", b)
	}
	if b.Source != "filesystem" {
		t.Fatalf("expected filesystem source, got %q", b.Source)
	}
	sum := sha256.Sum256(winPayload)
	wantHash := hex.EncodeToString(sum[:])
	if b.SHA256 != wantHash {
		t.Fatalf("sha256 mismatch: want %s got %s", wantHash, b.SHA256)
	}
	if b.SizeBytes != int64(len(winPayload)) {
		t.Fatalf("size mismatch: want %d got %d", len(winPayload), b.SizeBytes)
	}

	got, ok := getFromDirs("WINDOWS", "AMD64", []string{dir})
	if !ok || got.SHA256 != wantHash {
		t.Fatalf("expected case-insensitive Get to succeed, ok=%v", ok)
	}
	if _, ok := getFromDirs("darwin", "arm64", []string{dir}); ok {
		t.Fatalf("expected unsupported target to return false")
	}
}

func TestDownloadPath(t *testing.T) {
	got := DownloadPath("Windows", "AMD64")
	want := "/api/v1/agent-binary/windows/amd64"
	if got != want {
		t.Fatalf("DownloadPath mismatch: want %q got %q", want, got)
	}
}
