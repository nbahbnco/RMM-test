package api

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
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
	"github.com/jackc/pgx/v5"
)

func TestPhase5EndToEndOIDCAndRBACAndTwoPersonApproval(t *testing.T) {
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
		t.Skipf("skipping API Phase 5 test (PostgreSQL unreachable): %v", err)
	}
	defer store.Close()

	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("skipping API Phase 5 test (Valkey unreachable): %v", err)
	}
	defer func() { _ = vk.Close() }()

	pkiBundle, err := store.LoadOrCreatePKI(ctx, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("LoadOrCreatePKI: %v", err)
	}
	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	origSettings, err := store.GetAuthSettings(ctx)
	if err != nil {
		t.Fatalf("GetAuthSettings: %v", err)
	}
	defer func() {
		_, _ = store.UpdateAuthSettings(context.Background(), *origSettings)
	}()

	// Mock OIDC Identity Provider supporting Discovery, JWKS (RS256), PKCE S256 & /authorize redirect
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	var lastNonce, lastChallenge, lastRedirect string
	var idpSrv *httptest.Server
	idpMux := http.NewServeMux()
	idpMux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 idpSrv.URL,
			"authorization_endpoint": idpSrv.URL + "/authorize",
			"token_endpoint":         idpSrv.URL + "/token",
			"jwks_uri":               idpSrv.URL + "/jwks",
		})
	})
	idpMux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		eBytes := big.NewInt(int64(rsaKey.PublicKey.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA", "use": "sig", "kid": "k1", "alg": "RS256",
				"n": base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(eBytes),
			}},
		})
	})
	idpMux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		lastNonce = q.Get("nonce")
		lastChallenge = q.Get("code_challenge")
		lastRedirect = q.Get("redirect_uri")
		cb, _ := url.Parse(lastRedirect)
		cq := cb.Query()
		cq.Set("code", "mock-oidc-code-99")
		cq.Set("state", q.Get("state"))
		cb.RawQuery = cq.Encode()
		http.Redirect(w, r, cb.String(), http.StatusFound)
	})
	idpMux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if auth.PKCEChallenge(r.FormValue("code_verifier")) != lastChallenge {
			http.Error(w, `{"error":"invalid_grant","error_description":"PKCE mismatch"}`, http.StatusBadRequest)
			return
		}
		hdrB, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "RS256", "kid": "k1"})
		claimsB, _ := json.Marshal(map[string]any{
			"iss":    idpSrv.URL,
			"sub":    "oidc-sub-" + uuid.NewString()[:8],
			"aud":    "rmm-test-client",
			"exp":    time.Now().Add(5 * time.Minute).Unix(),
			"nonce":  lastNonce,
			"email":  "sso-admin-" + uuid.NewString()[:6] + "@corp.example",
			"name":   "OIDC Fleet Admin",
			"groups": []string{"rmm-admins"},
		})
		inp := base64.RawURLEncoding.EncodeToString(hdrB) + "." + base64.RawURLEncoding.EncodeToString(claimsB)
		sum := sha256.Sum256([]byte(inp))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, sum[:])
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "tok",
			"id_token":     inp + "." + base64.RawURLEncoding.EncodeToString(sig),
		})
	})
	idpSrv = httptest.NewServer(idpMux)
	defer idpSrv.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := hub.New(store, vk, nil, pkiBundle, logger)
	apiSrv := New(store, vk, nil, h, pkiBundle, org.ID, "wss://127.0.0.1:8443/agent/ws", logger)
	ts := httptest.NewServer(apiSrv.AdminMux())
	defer ts.Close()

	// Create OIDC provider, a local viewer, and a local operator
	prov, err := store.CreateOIDCProvider(ctx, &db.OIDCProvider{
		Name:          "Mock Corporate IdP",
		Slug:          "mock-idp-" + uuid.NewString()[:8],
		IssuerURL:     idpSrv.URL,
		ClientID:      "rmm-test-client",
		ClientSecret:  "top-secret",
		Scopes:        "openid profile email groups",
		GroupClaim:    "groups",
		AdminGroups:   []string{"rmm-admins"},
		DefaultRole:   "deny",
		AutoProvision: true,
		Enabled:       true,
	})
	if err != nil {
		t.Fatalf("CreateOIDCProvider: %v", err)
	}
	defer func() { _ = store.DeleteOIDCProvider(context.Background(), prov.ID) }()

	viewerHash, _ := auth.HashPassword("ViewerPass123!")
	viewerUser, err := store.CreateLocalUser(ctx, "viewer-"+uuid.NewString()[:6]+"@rmm.test", "ReadOnly Viewer", "viewer", viewerHash, nil)
	if err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	defer func() { _ = store.DeleteUser(context.Background(), viewerUser.ID) }()

	opHash, _ := auth.HashPassword("OperatorPass123!")
	opUser, err := store.CreateLocalUser(ctx, "operator-"+uuid.NewString()[:6]+"@rmm.test", "Field Operator", "operator", opHash, nil)
	if err != nil {
		t.Fatalf("create operator: %v", err)
	}
	defer func() { _ = store.DeleteUser(context.Background(), opUser.ID) }()

	// Register a test agent for Two-Person script approval testing
	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "phase5-api-test", 2, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}
	testAgentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, testAgentID, protocol.EnrollRequest{
		Hostname: "TEST-PHASE5-WIN", OS: "windows", Arch: "amd64",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register test agent: %v", err)
	}
	defer func() {
		if conn, err := pgx.Connect(context.Background(), pgDSN); err == nil {
			_, _ = conn.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, testAgentID)
			_, _ = conn.Exec(context.Background(), `DELETE FROM enrollment_tokens WHERE id = $1`, tok.ID)
			_, _ = conn.Exec(context.Background(), `DELETE FROM script_approval_requests WHERE script_name = 'Phase5 Approval Test'`)
			_ = conn.Close(context.Background())
		}
	}()

	// Enable strict auth enforcement + two-person script approval (min 1 target)
	if _, err := store.UpdateAuthSettings(ctx, db.AuthSettings{
		EnforceAuth:              true,
		AllowLocalLogin:          true,
		RequireScriptApproval:    true,
		ScriptApprovalMinTargets: 1,
		SessionTTLHours:          4,
	}); err != nil {
		t.Fatalf("UpdateAuthSettings: %v", err)
	}

	// 1. Unauthenticated call to protected route -> 401
	resp, err := http.Get(ts.URL + "/api/v1/agents")
	if err != nil {
		t.Fatalf("GET /api/v1/agents: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when enforce_auth=true, got %d", resp.StatusCode)
	}

	// 2. Full browser-style OIDC Authorization Code + PKCE flow!
	oidcJar, _ := cookiejar.New(nil)
	oidcHTTP := &http.Client{Jar: oidcJar}
	resp, err = oidcHTTP.Get(ts.URL + "/api/v1/auth/oidc/" + prov.ID + "/login")
	if err != nil {
		t.Fatalf("OIDC login flow: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.Contains(resp.Request.URL.RawQuery, "auth_error") {
		t.Fatalf("OIDC callback failed: status=%d final_url=%s", resp.StatusCode, resp.Request.URL.String())
	}

	// Verify OIDC admin session is active and mapped to role=admin
	resp, err = oidcHTTP.Get(ts.URL + "/api/v1/auth/status")
	if err != nil {
		t.Fatalf("GET /api/v1/auth/status: %v", err)
	}
	var statusBody struct {
		Authenticated bool `json:"authenticated"`
		User          struct {
			UserID     string `json:"user_id"`
			Email      string `json:"email"`
			Role       string `json:"role"`
			AuthSource string `json:"auth_source"`
		} `json:"user"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&statusBody)
	_ = resp.Body.Close()
	if !statusBody.Authenticated || statusBody.User.Role != "admin" || statusBody.User.AuthSource != "oidc" {
		t.Fatalf("expected authenticated OIDC admin session, got %+v", statusBody)
	}
	defer func() { _ = store.DeleteUser(context.Background(), statusBody.User.UserID) }()

	// 3. Viewer RBAC check: GET allowed (200), POST script denied (403)
	viewerJar, _ := cookiejar.New(nil)
	viewerHTTP := &http.Client{Jar: viewerJar}
	loginBody, _ := json.Marshal(map[string]string{"email": viewerUser.Email, "password": "ViewerPass123!"})
	resp, err = viewerHTTP.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer login failed: status=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	resp, _ = viewerHTTP.Get(ts.URL + "/api/v1/agents")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected viewer GET /api/v1/agents = 200, got %d", resp.StatusCode)
	}
	resp, _ = viewerHTTP.Post(ts.URL+"/api/v1/jobs/script", "application/json", strings.NewReader(`{}`))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer POST /api/v1/jobs/script = 403, got %d", resp.StatusCode)
	}

	// 4. Operator RBAC + Two-Person Script Approval separation of duties
	opJar, _ := cookiejar.New(nil)
	opHTTP := &http.Client{Jar: opJar}
	opLoginBody, _ := json.Marshal(map[string]string{"email": opUser.Email, "password": "OperatorPass123!"})
	resp, _ = opHTTP.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(opLoginBody))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("operator login failed: %d", resp.StatusCode)
	}

	// Operator blocked from admin-only OIDC provider mutation
	resp, _ = opHTTP.Post(ts.URL+"/api/v1/auth/providers", "application/json", strings.NewReader(`{}`))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected operator POST /api/v1/auth/providers = 403, got %d", resp.StatusCode)
	}

	// Operator submits script -> intercepted for Two-Person Approval (202 Accepted)
	scriptPayload, _ := json.Marshal(map[string]any{
		"agent_ids": []string{testAgentID},
		"name":      "Phase5 Approval Test",
		"shell":     "powershell",
		"body":      "Write-Output 'approved-ok'",
	})
	resp, err = opHTTP.Post(ts.URL+"/api/v1/jobs/script", "application/json", bytes.NewReader(scriptPayload))
	if err != nil {
		t.Fatalf("operator POST /api/v1/jobs/script: %v", err)
	}
	var apprResp struct {
		ApprovalRequired bool `json:"approval_required"`
		Approval         struct {
			ID string `json:"id"`
		} `json:"approval"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&apprResp)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || !apprResp.ApprovalRequired || apprResp.Approval.ID == "" {
		t.Fatalf("expected 202 approval_required, got status=%d body=%+v", resp.StatusCode, apprResp)
	}

	// Operator CANNOT self-approve (403 Forbidden)
	resp, _ = opHTTP.Post(ts.URL+"/api/v1/approvals/"+apprResp.Approval.ID+"/approve", "application/json", strings.NewReader(`{"note":"self"}`))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when requester tries to self-approve, got %d", resp.StatusCode)
	}

	// OIDC Admin approves -> 200 OK & job dispatched
	resp, err = oidcHTTP.Post(ts.URL+"/api/v1/approvals/"+apprResp.Approval.ID+"/approve", "application/json", strings.NewReader(`{"note":"Approved by OIDC admin"}`))
	if err != nil {
		t.Fatalf("admin approve: %v", err)
	}
	var approvedOut struct {
		Approval db.ScriptApprovalRequest `json:"approval"`
		Jobs     []db.Job                 `json:"jobs"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&approvedOut)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || approvedOut.Approval.Status != "approved" || len(approvedOut.Jobs) != 1 {
		t.Fatalf("expected approved + 1 job, got status=%d out=%+v", resp.StatusCode, approvedOut)
	}
}
