package rustdesk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncodeDecodeConfigString(t *testing.T) {
	cfgStr := EncodeConfigString("192.168.100.187", "192.168.100.187", "AbCdEf1234567890+=")
	if cfgStr == "" {
		t.Fatalf("expected non-empty config string")
	}
	if strings.Contains(cfgStr, "=") {
		t.Fatalf("config string must not contain base64 padding '=': %q", cfgStr)
	}
	raw, err := DecodeConfigString(cfgStr)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal decoded JSON: %v", err)
	}
	if got["host"] != "192.168.100.187" || got["relay"] != "192.168.100.187" || got["key"] != "AbCdEf1234567890+=" {
		t.Fatalf("unexpected decoded payload: %+v", got)
	}
}

func TestBuildDirectLaunchURI(t *testing.T) {
	uri := BuildDirectLaunchURI("13234336", "192.168.100.187", "PubKey+/==", "deadbeef0123")
	if !strings.HasPrefix(uri, "rustdesk://13234336@192.168.100.187?") {
		t.Fatalf("unexpected URI prefix: %s", uri)
	}
	if !strings.Contains(uri, "key=PubKey%2B%2F%3D%3D") {
		t.Fatalf("expected URL-encoded key in URI: %s", uri)
	}
	if !strings.Contains(uri, "password=deadbeef0123") {
		t.Fatalf("expected password in URI: %s", uri)
	}

	pubURI := BuildDirectLaunchURI("13234336", "", "", "secret")
	if pubURI != "rustdesk://13234336?password=secret" {
		t.Fatalf("unexpected public fallback URI: %s", pubURI)
	}
}

func TestManagerLoadsKeyFromFileDynamically(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519.pub")
	mgr := NewManager("192.168.100.187", "", "", keyPath)
	mgr.SetAPIURL("http://192.168.100.187:8090/")

	if cfg := mgr.Config(); cfg.Enabled {
		t.Fatalf("expected disabled before key file exists")
	}
	if err := os.WriteFile(keyPath, []byte("TestEd25519PublicKey=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := mgr.Config()
	if !cfg.Enabled || cfg.Key != "TestEd25519PublicKey=" || cfg.ConfigString == "" {
		t.Fatalf("expected enabled config after key file appears: %+v", cfg)
	}
	if cfg.API != "http://192.168.100.187:8090" {
		t.Fatalf("expected trimmed API URL, got %q", cfg.API)
	}
	raw, err := DecodeConfigString(cfg.ConfigString)
	if err != nil {
		t.Fatalf("decode config string: %v", err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal config string: %v", err)
	}
	if decoded["api"] != "http://192.168.100.187:8090" {
		t.Fatalf("expected embedded api URL in --config string, got %+v", decoded)
	}
	if !strings.HasPrefix(cfg.ConfigURI, "rustdesk://config/") {
		t.Fatalf("unexpected ConfigURI: %s", cfg.ConfigURI)
	}
}
