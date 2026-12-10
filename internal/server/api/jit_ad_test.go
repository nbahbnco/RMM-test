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
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

func TestPhase5BJITADLifecycle(t *testing.T) {
	pgDSN := os.Getenv("RMM_TEST_PG_DSN")
	if pgDSN == "" {
		pgDSN = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}
	vkAddr := os.Getenv("RMM_TEST_VALKEY_ADDR")
	if vkAddr == "" {
		vkAddr = "127.0.0.1:16379"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	store, err := db.New(ctx, pgDSN)
	if err != nil {
		t.Skipf("skipping JIT AD API test (PostgreSQL unreachable): %v", err)
	}
	defer store.Close()

	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("skipping JIT AD API test (Valkey unreachable): %v", err)
	}
	defer func() { _ = vk.Close() }()

	pkiBundle, err := store.LoadOrCreatePKI(ctx, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("LoadOrCreatePKI: %v", err)
	}
	defOrg, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	// Create isolated test tenant org with a simulated Domain Controller agent
	org, err := store.CreateOrganization(ctx, "JIT-AD-API-"+uuid.NewString()[:6], "", "test", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	defer func() {
		if conn, err := pgx.Connect(context.Background(), pgDSN); err == nil {
			_, _ = conn.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID)
			_ = conn.Close(context.Background())
		}
	}()

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "jit-ad-dc", 2, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}
	dcID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, dcID, protocol.EnrollRequest{
		Hostname: "DC01-LAB", OS: "windows", Arch: "amd64", OSVersion: "Windows Server 2022",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register DC: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := hub.New(store, vk, nil, pkiBundle, logger)
	apiSrv := New(store, vk, nil, h, pkiBundle, defOrg.ID, "wss://127.0.0.1:8443/agent/ws", logger)
	ts := httptest.NewServer(apiSrv.AdminMux())
	defer ts.Close()

	doReq := func(method, path string, body any, actor string) (*http.Response, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if actor != "" {
			req.Header.Set("X-RMM-Actor", actor)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		return resp, out
	}

	// 1. Before DC reports inventory, AD request is rejected cleanly (409 Conflict)
	resp, body := doReq("POST", "/api/v1/jit-ad/sessions", map[string]any{
		"org_id":      org.ID,
		"role_preset": "server_admin_rdp_rpc",
		"reason":      "INC-100: Check DNS",
	}, "op1@msp.local")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 when no AD DC is available, got %d %+v", resp.StatusCode, body)
	}

	// 2. DC reports inventory -> auto-detects AD
	if err := store.UpsertAgentInventory(ctx, dcID, protocol.InventoryReportPayload{
		CollectedAt: time.Now().UTC(),
		Hardware: protocol.HardwareInfo{
			DomainOrWorkgroup:  "lab.acme.local",
			DomainJoined:       true,
			DomainRole:         "primary_dc",
			IsDomainController: true,
			ADForestName:       "lab.acme.local",
			ADDomainDN:         "DC=lab,DC=acme,DC=local",
		},
	}); err != nil {
		t.Fatalf("UpsertAgentInventory: %v", err)
	}

	// 3. Provision non-Tier-0 Server Role Admin (RDP + RPC) -> 201 Created, Valkey password revealable, PostgreSQL job payload REDACTED!
	resp, created := doReq("POST", "/api/v1/jit-ad/sessions", map[string]any{
		"org_id":      org.ID,
		"role_preset": "server_admin_rdp_rpc",
		"ttl_minutes": 45,
		"reason":      "INC-200: Manage DNS & Server roles via RDP/RPC",
	}, "op1@msp.local")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for Server Role Admin JIT AD session, got %d %+v", resp.StatusCode, created)
	}
	sessMap := created["session"].(map[string]any)
	sessID := sessMap["id"].(string)
	provJobID := sessMap["provision_job_id"].(string)

	// Reveal password from Valkey -> 200
	resp, rev := doReq("POST", "/api/v1/jit-ad/sessions/"+sessID+"/reveal", nil, "op1@msp.local")
	if resp.StatusCode != http.StatusOK || len(rev["password"].(string)) < 16 {
		t.Fatalf("expected revealed complex password, got %d %+v", resp.StatusCode, rev)
	}
	pw := rev["password"].(string)

	// Verify plaintext password is NOT stored in PostgreSQL jobs.payload!
	storedJob, err := store.GetJob(ctx, provJobID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if strings.Contains(string(storedJob.Payload), pw) {
		t.Fatalf("SECURITY VIOLATION: ephemeral JIT password leaked into PostgreSQL jobs.payload!")
	}

	// Burn password -> subsequent reveal returns 410 Gone
	resp, _ = doReq("POST", "/api/v1/jit-ad/sessions/"+sessID+"/burn", nil, "op1@msp.local")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("burn failed: %d", resp.StatusCode)
	}
	resp, _ = doReq("POST", "/api/v1/jit-ad/sessions/"+sessID+"/reveal", nil, "op1@msp.local")
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone after burn, got %d", resp.StatusCode)
	}

	// 4. Tier-0 Domain Admin request -> 202 pending_approval; self-approve blocked (403); peer approves (200)!
	resp, t0 := doReq("POST", "/api/v1/jit-ad/sessions", map[string]any{
		"org_id":      org.ID,
		"role_preset": "domain_admin_tier0",
		"ttl_minutes": 30,
		"reason":      "CHG-99: Emergency GPO & AD DS Schema task",
	}, "op1@msp.local")
	if resp.StatusCode != http.StatusAccepted || t0["approval_required"] != true {
		t.Fatalf("expected 202 Tier-0 approval required, got %d %+v", resp.StatusCode, t0)
	}
	t0ID := t0["session"].(map[string]any)["id"].(string)

	// Self-approval blocked (403)
	resp, _ = doReq("POST", "/api/v1/jit-ad/sessions/"+t0ID+"/approve", nil, "op1@msp.local")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on Tier-0 self-approval, got %d", resp.StatusCode)
	}

	// Peer approval succeeds (200) -> transitions to provisioning
	resp, t0Approved := doReq("POST", "/api/v1/jit-ad/sessions/"+t0ID+"/approve", nil, "lead-admin@msp.local")
	if resp.StatusCode != http.StatusOK || t0Approved["session"].(map[string]any)["status"] != "provisioning" {
		t.Fatalf("expected 200 provisioning after peer approval, got %d %+v", resp.StatusCode, t0Approved)
	}

	// Revoke session -> 200 revoking
	resp, revOut := doReq("POST", "/api/v1/jit-ad/sessions/"+t0ID+"/revoke", nil, "lead-admin@msp.local")
	if resp.StatusCode != http.StatusOK || revOut["session"].(map[string]any)["status"] != "revoking" {
		t.Fatalf("expected 200 revoking, got %d %+v", resp.StatusCode, revOut)
	}
}
