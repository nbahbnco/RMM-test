package hub

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ivan/rmm/internal/server/valkey"
)

func TestInterceptADBitLockerSecretRedactsAndVaults(t *testing.T) {
	vkAddr := os.Getenv("RMM_TEST_VALKEY_ADDR")
	if vkAddr == "" {
		vkAddr = "127.0.0.1:16379"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("valkey unreachable: %v", err)
	}
	defer func() { _ = vk.Close() }()

	h := &Hub{vk: vk, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	jobID := "11111111-2222-3333-4444-555555555555"
	h.secretJobs.Store(jobID, struct{}{})
	if !h.isSecretJob(jobID) {
		t.Fatal("job should be flagged secret")
	}
	stdout := "noise\nRMM_AD_BITLOCKER_SECRET_JSON={\"computer_name\":\"PC1\",\"recovery_key_id\":\"{K}\",\"recovery_password\":\"123456-654321\"}\ntrailer\n"
	clean := h.interceptADBitLockerSecret(ctx, jobID, stdout)
	if strings.Contains(clean, "123456-654321") {
		t.Fatalf("secret leaked into persisted stdout: %q", clean)
	}
	if !strings.Contains(clean, "noise") || !strings.Contains(clean, "trailer") {
		t.Fatalf("non-secret output must survive: %q", clean)
	}
	if h.isSecretJob(jobID) {
		t.Fatal("secret flag must be cleared after interception")
	}
	got, err := vk.GetEphemeralSecret(ctx, ADBitLockerVaultNS, jobID)
	if err != nil || !strings.Contains(got, "123456-654321") {
		t.Fatalf("secret should be parked in vault: %q err=%v", got, err)
	}
	_ = vk.BurnEphemeralSecret(ctx, ADBitLockerVaultNS, jobID)
}
