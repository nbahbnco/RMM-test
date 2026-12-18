package api

import (
	"bytes"
	"compress/zlib"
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
	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestExternalInventoryIngestGLPIAndOCSEndToEnd(t *testing.T) {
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
		t.Skipf("skipping external inventory test (PostgreSQL unreachable): %v", err)
	}
	defer store.Close()

	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("skipping external inventory test (Valkey unreachable): %v", err)
	}
	defer func() { _ = vk.Close() }()

	pkiBundle, err := store.LoadOrCreatePKI(ctx, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("LoadOrCreatePKI: %v", err)
	}
	defaultOrg, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	suffix := uuid.NewString()[:8]
	orgA, err := store.CreateOrganization(ctx, "ExtInv Org A "+suffix, "extinv-a-"+suffix, "", "")
	if err != nil {
		t.Fatalf("CreateOrganization A: %v", err)
	}
	orgB, err := store.CreateOrganization(ctx, "ExtInv Org B "+suffix, "extinv-b-"+suffix, "", "")
	if err != nil {
		t.Fatalf("CreateOrganization B: %v", err)
	}
	defer func() {
		_ = store.DeleteOrganization(context.Background(), orgA.ID)
		_ = store.DeleteOrganization(context.Background(), orgB.ID)
	}()

	tokA, err := store.CreateEnrollmentToken(ctx, orgA.ID, "extinv-tok-a-"+suffix, 0, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken A: %v", err)
	}
	tokB, err := store.CreateEnrollmentToken(ctx, orgB.ID, "extinv-tok-b-"+suffix, 0, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken B: %v", err)
	}

	// Enroll one rmm-agent in Org A to verify hostname correlation
	agAID := uuid.NewString()
	hostA := "GLPI-LINK-" + strings.ToUpper(suffix)
	if _, err := store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tokA.Token, agAID, protocol.EnrollRequest{
		Hostname:  hostA,
		OS:        "windows",
		Arch:      "amd64",
		OSVersion: "Windows 11",
		AgentVer:  "0.5.0",
	}, "fp-extinv-"+suffix); err != nil {
		t.Fatalf("ConsumeEnrollmentTokenAndRegisterAgent: %v", err)
	}

	pwHash, _ := auth.HashPassword("Pass!23456")
	viewerB, err := store.CreateLocalUser(ctx, "extinv-vb-"+suffix+"@rmm.local", "Viewer B", "viewer", pwHash, []string{orgB.ID})
	if err != nil {
		t.Fatalf("CreateLocalUser viewerB: %v", err)
	}
	defer func() { _ = store.DeleteUser(context.Background(), viewerB.ID) }()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(store, vk, nil, hub.New(store, vk, nil, pkiBundle, logger), pkiBundle, defaultOrg.ID, "wss://127.0.0.1:8443/agent/ws", logger)
	ts := httptest.NewServer(srv.AdminMux())
	defer ts.Close()
	client := ts.Client()

	// 1. Missing token rejected with 401
	resp, err := client.Post(ts.URL+"/api/v1/inventory/ingest/glpi", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token = %d, want 401", resp.StatusCode)
	}

	// 2. GLPI contact handshake + full inventory ingest correlated with enrolled agent
	resp, err = client.Post(ts.URL+"/api/v1/inventory/ingest/glpi/"+tokA.Token, "application/json", strings.NewReader(`{"action":"contact","deviceid":"dev-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	contactBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(contactBody), `"status":"ok"`) {
		t.Fatalf("GLPI contact = %d %s", resp.StatusCode, contactBody)
	}

	glpiPayload := `{
		"action": "inventory",
		"deviceid": "glpi-dev-` + suffix + `",
		"content": {
			"versionclient": "GLPI-Agent_v1.11",
			"hardware": {"name": "` + hostA + `", "memory": 16384, "ipaddr": "10.1.2.3"},
			"bios": {"smanufacturer": "Dell Inc.", "smodel": "OptiPlex 7010", "ssn": "DL` + strings.ToUpper(suffix) + `"},
			"operatingsystem": {"full_name": "Windows 11 Pro", "version": "24H2"},
			"monitors": [{"caption": "DELL P2422H", "serial": "MON123"}],
			"memories": [{"numslots": "DIMM1", "capacity": 16384, "type": "DDR4"}],
			"storages": [{"name": "NVMe0", "model": "PM9A1", "disksize": 512000}],
			"softwares": [{"name": "7-Zip", "version": "26.06"}]
		}
	}`
	resp, err = client.Post(ts.URL+"/api/v1/inventory/ingest/glpi/"+tokA.Token, "application/json", strings.NewReader(glpiPayload))
	if err != nil {
		t.Fatal(err)
	}
	glpiOut, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GLPI ingest = %d %s", resp.StatusCode, glpiOut)
	}
	var glpiRes struct {
		ID           string `json:"id"`
		AgentID      string `json:"agent_id"`
		MonitorCount int    `json:"monitor_count"`
	}
	if err := json.Unmarshal(glpiOut, &glpiRes); err != nil || glpiRes.AgentID != agAID || glpiRes.MonitorCount != 1 {
		t.Fatalf("unexpected GLPI ingest result (want linked agent %s): %s (err=%v)", agAID, glpiOut, err)
	}

	// 3. OCS PROLOG + zlib-compressed INVENTORY on /ocsinventory/{token}
	prolog := `<REQUEST><DEVICEID>ocs-dev-` + suffix + `</DEVICEID><QUERY>PROLOG</QUERY></REQUEST>`
	resp, err = client.Post(ts.URL+"/ocsinventory/"+tokB.Token, "application/xml", strings.NewReader(prolog))
	if err != nil {
		t.Fatal(err)
	}
	pOut, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(pOut), "<RESPONSE>SEND</RESPONSE>") {
		t.Fatalf("OCS PROLOG = %d %s", resp.StatusCode, pOut)
	}

	ocsInv := `<REQUEST><DEVICEID>ocs-dev-` + suffix + `</DEVICEID><QUERY>INVENTORY</QUERY><CONTENT>` +
		`<HARDWARE><NAME>LNX-OCS-` + suffix + `</NAME><OSNAME>Debian 13</OSNAME><MEMORY>8192</MEMORY></HARDWARE>` +
		`<BIOS><SMANUFACTURER>HP</SMANUFACTURER><SMODEL>ProDesk</SMODEL><SSN>HP` + strings.ToUpper(suffix) + `</SSN></BIOS>` +
		`<PRINTERS><NAME>Zebra ZD421</NAME><PORT>USB001</PORT></PRINTERS>` +
		`<SOFTWARES><NAME>vim</NAME><VERSION>9.1</VERSION></SOFTWARES>` +
		`</CONTENT></REQUEST>`
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write([]byte(ocsInv))
	_ = zw.Close()

	resp, err = client.Post(ts.URL+"/ocsinventory/"+tokB.Token, "application/x-compress-zlib", bytes.NewReader(zbuf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	ocsOut, _ := io.ReadAll(resp.Body)
	ocsID := resp.Header.Get("X-RMM-Asset-ID")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(ocsOut), "ACCOUNT_UPDATE") || ocsID == "" {
		t.Fatalf("OCS INVENTORY = %d id=%q body=%s", resp.StatusCode, ocsID, ocsOut)
	}

	// 4. RBAC: viewer scoped to Org B sees ONLY OCS asset (not Org A GLPI asset)
	loginResp, err := client.Post(ts.URL+"/api/v1/auth/login", "application/json", strings.NewReader(`{"email":"`+viewerB.Email+`","password":"Pass!23456"}`))
	if err != nil {
		t.Fatal(err)
	}
	var lr struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&lr)
	_ = loginResp.Body.Close()

	listReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/inventory/external", nil)
	listReq.Header.Set("Authorization", "Bearer "+lr.Token)
	resp, err = client.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	listOut, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(listOut), ocsID) || strings.Contains(string(listOut), glpiRes.ID) {
		t.Fatalf("external inventory RBAC mismatch = %d %s", resp.StatusCode, listOut)
	}

	// Viewer B gets 403 on Org A asset detail
	getReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/inventory/external/"+glpiRes.ID, nil)
	getReq.Header.Set("Authorization", "Bearer "+lr.Token)
	resp, err = client.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewerB GET orgA external asset = %d, want 403", resp.StatusCode)
	}

	// Verify detail payload preserves full printer & monitor data
	det, err := store.GetExternalInventoryAsset(ctx, glpiRes.ID)
	if err != nil || !strings.Contains(string(det.Details), "DELL P2422H") {
		t.Fatalf("expected monitor details in DB, got %v %s", err, det.Details)
	}
}
