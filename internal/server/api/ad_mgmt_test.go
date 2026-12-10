package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

func TestPhase6BitLockerAndADMgmtAPI(t *testing.T) {
	pgDSN := os.Getenv("RMM_TEST_PG_DSN")
	if pgDSN == "" {
		pgDSN = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}
	vkAddr := os.Getenv("RMM_TEST_VALKEY_ADDR")
	if vkAddr == "" {
		vkAddr = "127.0.0.1:16379"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, err := db.New(ctx, pgDSN)
	if err != nil {
		t.Skipf("postgres unreachable: %v", err)
	}
	defer store.Close()
	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("valkey unreachable: %v", err)
	}
	defer func() { _ = vk.Close() }()

	pkiBundle, err := store.LoadOrCreatePKI(ctx, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defOrg, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	org, err := store.CreateOrganization(ctx, "P6-API-"+uuid.NewString()[:6], "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if c, err := pgx.Connect(context.Background(), pgDSN); err == nil {
			_, _ = c.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID)
			_ = c.Close(context.Background())
		}
	}()
	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "p6-api-tok", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	agentID := uuid.NewString()
	if _, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname: "WKSTN-P6-01", OS: "windows", Arch: "amd64", OSVersion: "Windows 11 Pro",
	}, "fp-"+uuid.NewString()); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := hub.New(store, vk, nil, pkiBundle, logger)
	srv := New(store, vk, nil, h, pkiBundle, defOrg.ID, "wss://localhost:8443/agent/ws", logger)
	ts := httptest.NewServer(srv.AdminMux())
	defer ts.Close()

	post := func(path, body string) (*http.Response, map[string]any) {
		t.Helper()
		resp, err := http.Post(ts.URL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return resp, m
	}
	get := func(path string) (*http.Response, map[string]any) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return resp, m
	}

	// 1. BitLocker scan creates a running state
	if resp, _ := post("/api/v1/agents/"+agentID+"/bitlocker/scan", ""); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("bitlocker scan: expected 202, got %d", resp.StatusCode)
	}
	resp, st := get("/api/v1/agents/" + agentID + "/bitlocker")
	if resp.StatusCode != http.StatusOK || st["scan_status"] != "running" {
		t.Fatalf("bitlocker state: status=%d body=%v", resp.StatusCode, st)
	}

	// 2. Invalid mount point is rejected before dispatch
	if resp, _ := post("/api/v1/agents/"+agentID+"/bitlocker/setup", `{"mount_point":"C:\\; calc"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bitlocker setup injection: expected 400, got %d", resp.StatusCode)
	}
	if resp, _ := post("/api/v1/agents/"+agentID+"/bitlocker/setup", `{"mount_point":"C:"}`); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("bitlocker setup: expected 202, got %d", resp.StatusCode)
	}

	// 3. Overview lists the endpoint
	resp, ov := get("/api/v1/bitlocker/overview?org_id=" + org.ID)
	if resp.StatusCode != http.StatusOK || ov["total_hosts"].(float64) != 1 {
		t.Fatalf("overview: status=%d body=%v", resp.StatusCode, ov)
	}

	// 4. AD operations without AD config / connector fail cleanly
	if resp, _ := post("/api/v1/ad/directory/sync", `{"org_id":"`+org.ID+`"}`); resp.StatusCode != http.StatusConflict {
		t.Fatalf("directory sync w/o connector: expected 409, got %d", resp.StatusCode)
	}
	if resp, snap := get("/api/v1/ad/directory?org_id=" + org.ID); resp.StatusCode != http.StatusOK || snap["synced_at"] != nil {
		t.Fatalf("directory snapshot w/o sync: expected empty 200, got %d %v", resp.StatusCode, snap)
	}

	// 5. Recovery key reveal requires a justification and an existing escrow row
	if resp, _ := post("/api/v1/ad/bitlocker/escrow/"+uuid.NewString()+"/reveal", `{}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("reveal w/o reason: expected 400, got %d", resp.StatusCode)
	}
	if resp, _ := post("/api/v1/ad/bitlocker/escrow/"+uuid.NewString()+"/reveal", `{"reason":"user locked out"}`); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("reveal unknown escrow: expected 404, got %d", resp.StatusCode)
	}

	// 6. Vault result endpoint: returns the secret exactly once
	jobID := uuid.NewString()
	j := db.Job{ID: jobID, OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "adbl", Payload: []byte(`{}`)}
	if err := store.CreateJob(ctx, &j); err != nil {
		t.Fatal(err)
	}
	secret, _ := json.Marshal(map[string]string{
		"computer_name": "WKSTN-P6-01", "recovery_key_id": "{AAAA}", "recovery_password": "111111-222222-333333-444444-555555-666666-777777-888888",
	})
	if err := vk.SaveEphemeralSecret(ctx, hub.ADBitLockerVaultNS, jobID, string(secret), time.Minute); err != nil {
		t.Fatal(err)
	}
	resp, rev := post("/api/v1/ad/bitlocker/reveal/"+jobID, "")
	if resp.StatusCode != http.StatusOK || rev["recovery_password"] != "111111-222222-333333-444444-555555-666666-777777-888888" {
		t.Fatalf("reveal result: status=%d body=%v", resp.StatusCode, rev)
	}
	if resp, again := post("/api/v1/ad/bitlocker/reveal/"+jobID, ""); resp.StatusCode != http.StatusAccepted || again["recovery_password"] != nil {
		t.Fatalf("secret must be burned after first read: status=%d body=%v", resp.StatusCode, again)
	}

	// 7. Privileged baseline
	put := func(body string) int {
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/ad/directory/privileged-baseline", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		pr, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = pr.Body.Close()
		return pr.StatusCode
	}
	if c := put(`{"org_id":"` + org.ID + `","use_current":true}`); c != http.StatusNotFound {
		t.Fatalf("baseline use_current w/o snapshot: expected 404, got %d", c)
	}
	if c := put(`{"org_id":"` + org.ID + `","baseline":{"Domain Admins":["Administrator"]}}`); c != http.StatusOK {
		t.Fatalf("PUT baseline: expected 200, got %d", c)
	}
}
