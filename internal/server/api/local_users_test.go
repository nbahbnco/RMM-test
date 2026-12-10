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
	"github.com/ivan/rmm/internal/server/localusers"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

func TestPhase5CLocalUsersAndLAPSAPI(t *testing.T) {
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

	org, err := store.CreateOrganization(ctx, "LocalLAPS-API-"+uuid.NewString()[:6], "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if c, err := pgx.Connect(context.Background(), pgDSN); err == nil {
			_, _ = c.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID)
			_ = c.Close(context.Background())
		}
	}()

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "laps-api-tok", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname: "WKSTN-API-01", OS: "windows", Arch: "amd64", OSVersion: "Windows 11 Pro",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := hub.New(store, vk, nil, pkiBundle, logger)
	srv := New(store, vk, nil, h, pkiBundle, defOrg.ID, "wss://localhost:8443/agent/ws", logger)
	ts := httptest.NewServer(srv.AdminMux())
	defer ts.Close()

	// 1. Update org Local LAPS policy
	polBody := `{"enabled":true,"managed_username":"rmm-laps-admin","create_if_missing":true,"password_length":20,"rotation_days":14,"auto_rotate":false}`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/organizations/"+org.ID+"/local-laps-policy", bytes.NewBufferString(polBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT local-laps-policy failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 2. Dispatch local users scan
	resp, err = http.Post(ts.URL+"/api/v1/agents/"+agentID+"/local-users/scan", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST scan failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 3. Overview endpoint returns host
	resp, err = http.Get(ts.URL + "/api/v1/local-users/overview?org_id=" + org.ID)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET overview failed: status=%d err=%v", resp.StatusCode, err)
	}
	var ov map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&ov)
	_ = resp.Body.Close()
	if ov["total_hosts"].(float64) != 1 {
		t.Fatalf("expected 1 host in overview, got %+v", ov)
	}

	// 4. Deleting protected built-in Administrator must return 400
	resp, err = http.Post(ts.URL+"/api/v1/agents/"+agentID+"/local-users/action", "application/json",
		bytes.NewBufferString(`{"username":"Administrator","action":"delete"}`))
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting Administrator, got %d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 5. Simulate completed LAPS rotation and test audited Reveal endpoint
	aesKey := localusers.DeriveLAPSKey(pkiBundle.ScriptPrivKey)
	enc, _ := localusers.SealSecret(aesKey, "RmmLapsSecret!9988Aa")
	rotJob := db.Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "laps", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &rotJob)
	_ = store.BeginLocalLAPSRotation(ctx, agentID, org.ID, "rmm-laps-admin", enc, rotJob.ID, "tester")
	_, _, _ = store.CompleteLocalLAPSRotationJob(ctx, rotJob.ID, true, &localusers.LAPSOutput{
		ComputerName: "WKSTN-API-01", Username: "rmm-laps-admin", SID: "S-1-5-21-1-1002", Created: true,
	}, "")

	resp, err = http.Post(ts.URL+"/api/v1/agents/"+agentID+"/local-laps/reveal", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST reveal failed: status=%d err=%v", resp.StatusCode, err)
	}
	var rev map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&rev)
	_ = resp.Body.Close()
	if rev["password"] != "RmmLapsSecret!9988Aa" || rev["username"] != "rmm-laps-admin" {
		t.Fatalf("unexpected reveal response: %+v", rev)
	}
}
