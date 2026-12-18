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
	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestRustDeskAPIHelpers(t *testing.T) {
	// RBAC scoping rules
	if agentAllowedForSession(nil, "org-1") {
		t.Fatal("nil session must not access address book")
	}
	admin := &valkey.SessionRecord{Role: "admin", AllowedOrgIDs: []string{"org-1"}}
	if !agentAllowedForSession(admin, "org-2") {
		t.Fatal("admin should see all orgs regardless of allowed_org_ids")
	}
	unrestricted := &valkey.SessionRecord{Role: "operator"}
	if !agentAllowedForSession(unrestricted, "org-2") {
		t.Fatal("operator with empty allowed_org_ids should see all orgs")
	}
	scoped := &valkey.SessionRecord{Role: "viewer", AllowedOrgIDs: []string{"org-1"}}
	if !agentAllowedForSession(scoped, "org-1") {
		t.Fatal("scoped viewer should see org-1")
	}
	if agentAllowedForSession(scoped, "org-2") {
		t.Fatal("scoped viewer must not see org-2")
	}

	// Platform, color, scalar and peer tuple helpers
	if got := rustdeskPlatform("windows"); got != "Windows" {
		t.Fatalf("rustdeskPlatform(windows) = %q", got)
	}
	if got := rustdeskPlatform("darwin"); got != "Mac OS" {
		t.Fatalf("rustdeskPlatform(darwin) = %q", got)
	}
	if got := parseHexARGB("#0f62fe"); got != 0xFF0F62FE {
		t.Fatalf("parseHexARGB(#0f62fe) = %#x, want 0xff0f62fe", got)
	}
	if got := extractRawScalar(json.RawMessage(`12345`)); got != "12345" {
		t.Fatalf("extractRawScalar(12345) = %q", got)
	}
	if got := extractPeerIDFromTuple(json.RawMessage(`["987654321","HOST"]`)); got != "987654321" {
		t.Fatalf("extractPeerIDFromTuple = %q", got)
	}
	if got := rustdeskConnTypeLabel(1, false); got != "file_transfer" {
		t.Fatalf("rustdeskConnTypeLabel(1, false) = %q", got)
	}

	// Read-only POST query allowlist for viewer role
	for _, p := range []string{"/api/ab/settings", "/api/ab/shared/profiles", "/api/ab/get", "/api/ab/tags/rmm-fleet"} {
		req := httptest.NewRequest(http.MethodPost, p, nil)
		if !isRustDeskReadOnlyQuery(req) {
			t.Fatalf("expected %s POST to be allowed as read-only query", p)
		}
	}
	mutReq := httptest.NewRequest(http.MethodPost, "/api/ab/peer/add/rmm-fleet", nil)
	if isRustDeskReadOnlyQuery(mutReq) {
		t.Fatal("peer/add must not be treated as a read-only query")
	}

	// Unauthenticated requests to /api/currentUser and /api/ab return 401
	srv := &Server{}
	for _, path := range []string{"/api/currentUser", "/api/ab", "/api/ab/peers", "/api/ab/personal"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		switch path {
		case "/api/currentUser":
			srv.handleRustDeskCurrentUser(rec, req)
		case "/api/ab":
			srv.handleRustDeskABLegacyGet(rec, req)
		case "/api/ab/peers":
			srv.handleRustDeskABPeers(rec, req)
		case "/api/ab/personal":
			srv.handleRustDeskABPersonal(rec, req)
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s without session = %d, want 401", path, rec.Code)
		}
	}

	// Invalid audit JSON returns 400
	badAudit := httptest.NewRecorder()
	srv.handleRustDeskAuditConn(badAudit, httptest.NewRequest(http.MethodPost, "/api/audit/conn", strings.NewReader("{bad")))
	if badAudit.Code != http.StatusBadRequest {
		t.Fatalf("invalid audit JSON status = %d, want 400", badAudit.Code)
	}
}

func TestRustDeskAPIEndToEnd(t *testing.T) {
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
		t.Skipf("skipping RustDesk API integration test (PostgreSQL unreachable): %v", err)
	}
	defer store.Close()

	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("skipping RustDesk API integration test (Valkey unreachable): %v", err)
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
	orgA, err := store.CreateOrganization(ctx, "RD Test Org A "+suffix, "rd-test-a-"+suffix, "", "")
	if err != nil {
		t.Fatalf("CreateOrganization A: %v", err)
	}
	orgB, err := store.CreateOrganization(ctx, "RD Test Org B "+suffix, "rd-test-b-"+suffix, "", "")
	if err != nil {
		t.Fatalf("CreateOrganization B: %v", err)
	}
	defer func() {
		_ = store.DeleteOrganization(context.Background(), orgA.ID)
		_ = store.DeleteOrganization(context.Background(), orgB.ID)
	}()

	tokA, err := store.CreateEnrollmentToken(ctx, orgA.ID, "rd-tok-a-"+suffix, 0, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken A: %v", err)
	}
	tokB, err := store.CreateEnrollmentToken(ctx, orgB.ID, "rd-tok-b-"+suffix, 0, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken B: %v", err)
	}

	rdPeerA := "9001" + suffix[:4]
	rdPeerB := "9002" + suffix[:4]
	agAID := uuid.NewString()
	agBID := uuid.NewString()
	if _, err := store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tokA.Token, agAID, protocol.EnrollRequest{
		Hostname:   "host-a-" + suffix,
		OS:         "windows",
		Arch:       "amd64",
		OSVersion:  "Windows 11",
		AgentVer:   "0.5.0",
		RustDeskID: rdPeerA,
	}, "fp-rd-a-"+suffix); err != nil {
		t.Fatalf("ConsumeEnrollmentTokenAndRegisterAgent A: %v", err)
	}
	if _, err := store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tokB.Token, agBID, protocol.EnrollRequest{
		Hostname:   "host-b-" + suffix,
		OS:         "linux",
		Arch:       "amd64",
		OSVersion:  "Ubuntu 24.04",
		AgentVer:   "0.5.0",
		RustDeskID: rdPeerB,
	}, "fp-rd-b-"+suffix); err != nil {
		t.Fatalf("ConsumeEnrollmentTokenAndRegisterAgent B: %v", err)
	}
	agA, err := store.GetAgent(ctx, agAID)
	if err != nil {
		t.Fatalf("GetAgent A: %v", err)
	}

	pwHash, err := auth.HashPassword("TestPass!234")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	adminUser, err := store.CreateLocalUser(ctx, "rd-admin-"+suffix+"@rmm.local", "RD Admin", "admin", pwHash, nil)
	if err != nil {
		t.Fatalf("CreateLocalUser admin: %v", err)
	}
	viewerUser, err := store.CreateLocalUser(ctx, "rd-viewer-"+suffix+"@rmm.local", "RD Viewer", "viewer", pwHash, []string{orgA.ID})
	if err != nil {
		t.Fatalf("CreateLocalUser viewer: %v", err)
	}
	defer func() {
		_ = store.DeleteUser(context.Background(), adminUser.ID)
		_ = store.DeleteUser(context.Background(), viewerUser.ID)
	}()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	agentHub := hub.New(store, vk, nil, pkiBundle, logger)
	srv := New(store, vk, nil, agentHub, pkiBundle, defaultOrg.ID, "wss://127.0.0.1:8443/agent/ws", logger)
	defer srv.StopBackgroundTimers()

	ts := httptest.NewServer(srv.AdminMux())
	defer ts.Close()
	client := ts.Client()

	doReq := func(method, path, token string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	// 1. Login as scoped viewer + invalid login rejected
	if code, _ := doReq(http.MethodPost, "/api/login", "", map[string]string{
		"username": viewerUser.Email,
		"password": "wrong-password",
	}); code != http.StatusUnauthorized {
		t.Fatalf("bad login = %d, want 401", code)
	}

	code, body := doReq(http.MethodPost, "/api/login", "", map[string]string{
		"username": viewerUser.Email,
		"password": "TestPass!234",
		"id":       "tech-client-1",
	})
	if code != http.StatusOK {
		t.Fatalf("viewer login = %d (%s), want 200", code, body)
	}
	var loginResp struct {
		AccessToken string           `json:"access_token"`
		User        rustdeskUserResp `json:"user"`
	}
	if err := json.Unmarshal(body, &loginResp); err != nil || loginResp.AccessToken == "" || loginResp.User.Email != viewerUser.Email {
		t.Fatalf("unexpected login response: %s (err=%v)", body, err)
	}
	viewerTok := loginResp.AccessToken

	// 2. GET /api/currentUser
	if code, b := doReq(http.MethodGet, "/api/currentUser", viewerTok, nil); code != http.StatusOK || !strings.Contains(string(b), viewerUser.Email) {
		t.Fatalf("currentUser = %d %s", code, b)
	}

	// 3. Viewer can query read-only POST address book endpoints & sees ONLY orgA peer
	if code, b := doReq(http.MethodPost, "/api/ab/shared/profiles", viewerTok, map[string]any{}); code != http.StatusOK || !strings.Contains(string(b), rustdeskABGuid) {
		t.Fatalf("shared/profiles = %d %s", code, b)
	}
	if code, b := doReq(http.MethodPost, "/api/ab/tags/"+rustdeskABGuid, viewerTok, map[string]any{}); code != http.StatusOK || !strings.Contains(string(b), orgA.Name) || strings.Contains(string(b), orgB.Name) {
		t.Fatalf("tags RBAC mismatch = %d %s", code, b)
	}
	code, b := doReq(http.MethodGet, "/api/ab/peers", viewerTok, nil)
	if code != http.StatusOK || !strings.Contains(string(b), rdPeerA) || strings.Contains(string(b), rdPeerB) {
		t.Fatalf("viewer /api/ab/peers RBAC mismatch = %d %s", code, b)
	}
	code, b = doReq(http.MethodGet, "/api/ab", viewerTok, nil)
	if code != http.StatusOK || !strings.Contains(string(b), rdPeerA) || strings.Contains(string(b), rdPeerB) {
		t.Fatalf("viewer legacy /api/ab RBAC mismatch = %d %s", code, b)
	}

	// 3b. Core /api/v1/* endpoints also enforce allowed_org_ids RBAC
	if code, b := doReq(http.MethodGet, "/api/v1/organizations", viewerTok, nil); code != http.StatusOK || !strings.Contains(string(b), orgA.ID) || strings.Contains(string(b), orgB.ID) {
		t.Fatalf("viewer /api/v1/organizations RBAC mismatch = %d %s", code, b)
	}
	if code, _ := doReq(http.MethodGet, "/api/v1/organizations/"+orgB.ID, viewerTok, nil); code != http.StatusForbidden {
		t.Fatalf("viewer GET orgB = %d, want 403", code)
	}
	if code, b := doReq(http.MethodGet, "/api/v1/agents", viewerTok, nil); code != http.StatusOK || !strings.Contains(string(b), agAID) || strings.Contains(string(b), agBID) {
		t.Fatalf("viewer /api/v1/agents RBAC mismatch = %d %s", code, b)
	}
	if code, _ := doReq(http.MethodGet, "/api/v1/agents/"+agBID, viewerTok, nil); code != http.StatusForbidden {
		t.Fatalf("viewer GET agentB = %d, want 403", code)
	}

	// 4. Admin sees BOTH orgA and orgB peers; write attempts return 403
	code, body = doReq(http.MethodPost, "/api/login", "", map[string]string{
		"username": adminUser.Email,
		"password": "TestPass!234",
	})
	if code != http.StatusOK {
		t.Fatalf("admin login = %d %s", code, body)
	}
	var adminLogin struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(body, &adminLogin)
	adminTok := adminLogin.AccessToken
	defer func() { _, _ = doReq(http.MethodPost, "/api/logout", adminTok, nil) }()

	code, b = doReq(http.MethodGet, "/api/ab/peers", adminTok, nil)
	if code != http.StatusOK || !strings.Contains(string(b), rdPeerA) || !strings.Contains(string(b), rdPeerB) {
		t.Fatalf("admin /api/ab/peers missing peers = %d %s", code, b)
	}
	if code, _ := doReq(http.MethodPost, "/api/ab", adminTok, map[string]any{"data": "{}"}); code != http.StatusForbidden {
		t.Fatalf("POST /api/ab = %d, want 403", code)
	}
	if code, _ := doReq(http.MethodPost, "/api/ab/peer/add/"+rustdeskABGuid, adminTok, map[string]any{"id": "1"}); code != http.StatusForbidden {
		t.Fatalf("POST /api/ab/peer/add = %d, want 403", code)
	}

	// 5. Audit webhooks: conn new, conn close (cancels active JIT timer ONCE), file transfer
	srv.rdScrub.Schedule(agA.ID, 10*time.Minute, func() {})
	if srv.rdScrub.Pending() != 1 {
		t.Fatalf("expected 1 armed scrub timer, got %d", srv.rdScrub.Pending())
	}
	if code, _ := doReq(http.MethodPost, "/api/audit/conn", "", map[string]any{
		"id": rdPeerA, "action": "new", "ip": "10.0.0.5", "session_id": 42, "type": 0,
	}); code != http.StatusOK {
		t.Fatalf("audit/conn new = %d", code)
	}
	if code, _ := doReq(http.MethodPost, "/api/audit/file", "", map[string]any{
		"id": rdPeerA, "ip": "10.0.0.5", "type": 0, "path": "C:\\temp\\test.txt", "is_file": true,
	}); code != http.StatusOK {
		t.Fatalf("audit/file = %d", code)
	}
	if code, _ := doReq(http.MethodPost, "/api/audit/conn", "", map[string]any{
		"id": rdPeerA, "action": "close", "ip": "10.0.0.5", "session_id": 42, "type": 0,
	}); code != http.StatusOK {
		t.Fatalf("audit/conn close = %d", code)
	}
	if srv.rdScrub.Pending() != 0 {
		t.Fatalf("expected close webhook to cancel active scrub timer, pending=%d", srv.rdScrub.Pending())
	}
	// Duplicate close should be accepted and NOT trigger scrub again
	if code, _ := doReq(http.MethodPost, "/api/audit/conn", "", map[string]any{
		"id": rdPeerA, "action": "close", "ip": "10.0.0.5", "session_id": 42, "type": 0,
	}); code != http.StatusOK {
		t.Fatalf("duplicate audit/conn close = %d", code)
	}

	audits, err := store.ListAuditLogs(ctx, db.AuditLogFilter{OrgID: orgA.ID, Limit: 20})
	if err != nil {
		t.Fatalf("ListAuditLogs: %v", err)
	}
	var sawNew, sawFile, sawCloseScrub, sawCloseNoScrub bool
	for _, entry := range audits {
		switch entry.Action {
		case "rustdesk.conn_new":
			sawNew = true
		case "rustdesk.file_transfer":
			sawFile = true
		case "rustdesk.conn_close":
			var d map[string]any
			_ = json.Unmarshal(entry.Details, &d)
			if d["scrub_triggered"] == true {
				sawCloseScrub = true
			} else {
				sawCloseNoScrub = true
			}
		}
	}
	if !sawNew || !sawFile || !sawCloseScrub || !sawCloseNoScrub {
		t.Fatalf("audit log mismatch: new=%v file=%v closeScrub=%v closeNoScrub=%v", sawNew, sawFile, sawCloseScrub, sawCloseNoScrub)
	}

	// 6. Logout invalidates token
	if code, _ := doReq(http.MethodPost, "/api/logout", viewerTok, nil); code != http.StatusOK {
		t.Fatalf("logout = %d, want 200", code)
	}
	if code, _ := doReq(http.MethodGet, "/api/currentUser", viewerTok, nil); code != http.StatusUnauthorized {
		t.Fatalf("currentUser after logout = %d, want 401", code)
	}
}
