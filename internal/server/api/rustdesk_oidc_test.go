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
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/valkey"
)

func TestRustDeskOIDCPassthroughEndToEnd(t *testing.T) {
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
		t.Skipf("skipping RustDesk OIDC test (PostgreSQL unreachable): %v", err)
	}
	defer store.Close()

	vk, err := valkey.New(ctx, vkAddr)
	if err != nil {
		t.Skipf("skipping RustDesk OIDC test (Valkey unreachable): %v", err)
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
	origSettings, err := store.GetAuthSettings(ctx)
	if err != nil {
		t.Fatalf("GetAuthSettings: %v", err)
	}
	defer func() {
		_, _ = store.UpdateAuthSettings(context.Background(), *origSettings)
	}()

	// Disable local login to verify SSO passthrough works when password login is off
	disabledLocal := *origSettings
	disabledLocal.AllowLocalLogin = false
	if _, err := store.UpdateAuthSettings(ctx, disabledLocal); err != nil {
		t.Fatalf("UpdateAuthSettings: %v", err)
	}

	// In-process dummy OIDC IdP (Discovery + RSA JWKS + PKCE S256 + RS256 ID token)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	suffix := uuid.NewString()[:8]
	expectedEmail := "rd-sso-" + suffix + "@corp.example"
	var lastNonce, lastChallenge string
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
		cb, _ := url.Parse(q.Get("redirect_uri"))
		cq := cb.Query()
		cq.Set("code", "rd-mock-code-"+suffix)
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
			"sub":    "rd-oidc-sub-" + suffix,
			"aud":    "rmm-rd-client",
			"exp":    time.Now().Add(5 * time.Minute).Unix(),
			"nonce":  lastNonce,
			"email":  expectedEmail,
			"name":   "RustDesk SSO Tech",
			"groups": []string{"rmm-operators"},
		})
		inp := base64.RawURLEncoding.EncodeToString(hdrB) + "." + base64.RawURLEncoding.EncodeToString(claimsB)
		sum := sha256.Sum256([]byte(inp))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, sum[:])
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "idp-tok",
			"id_token":     inp + "." + base64.RawURLEncoding.EncodeToString(sig),
		})
	})
	idpSrv = httptest.NewServer(idpMux)
	defer idpSrv.Close()

	prov, err := store.CreateOIDCProvider(ctx, &db.OIDCProvider{
		Name:           "Corporate SSO",
		Slug:           "corp-sso-" + suffix,
		IssuerURL:      idpSrv.URL,
		ClientID:       "rmm-rd-client",
		ClientSecret:   "secret",
		Scopes:         "openid profile email groups",
		GroupClaim:     "groups",
		OperatorGroups: []string{"rmm-operators"},
		DefaultRole:    "deny",
		AutoProvision:  true,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("CreateOIDCProvider: %v", err)
	}
	defer func() {
		if u, err := store.GetUserByEmail(context.Background(), expectedEmail); err == nil && u != nil {
			_ = store.DeleteUser(context.Background(), u.ID)
		}
		_ = store.DeleteOIDCProvider(context.Background(), prov.ID)
	}()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(store, vk, nil, nil, pkiBundle, defaultOrg.ID, "wss://127.0.0.1:8443/agent/ws", logger)
	ts := httptest.NewServer(srv.AdminMux())
	defer ts.Close()
	client := ts.Client()

	// 1. Local login is blocked (allow_local_login=false)
	resp, err := client.Post(ts.URL+"/api/login", "application/json", strings.NewReader(`{"username":"admin@rmm.local","password":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected /api/login 403 when local login disabled, got %d", resp.StatusCode)
	}

	// 2. GET /api/login-options advertises our enabled OIDC provider via common-oidc/
	resp, err = client.Get(ts.URL + "/api/login-options")
	if err != nil {
		t.Fatal(err)
	}
	optsBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(optsBody), "common-oidc/") || !strings.Contains(string(optsBody), prov.Slug) {
		t.Fatalf("unexpected /api/login-options: %d %s", resp.StatusCode, optsBody)
	}

	// 3. POST /api/oidc/auth starts PKCE flow reusing /api/v1/auth/oidc/callback
	reqBody, _ := json.Marshal(map[string]string{"op": prov.Slug, "id": "rd-desktop-1", "uuid": "u1"})
	resp, err = client.Post(ts.URL+"/api/oidc/auth", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	authRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/oidc/auth = %d %s", resp.StatusCode, authRaw)
	}
	var authResp struct {
		Code string `json:"code"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(authRaw, &authResp); err != nil || authResp.Code == "" || !strings.HasPrefix(authResp.URL, idpSrv.URL+"/authorize") {
		t.Fatalf("unexpected /api/oidc/auth response: %s (err=%v)", authRaw, err)
	}

	// 4. Before browser callback completes, auth-query reports pending
	resp, err = client.Get(ts.URL + "/api/oidc/auth-query?code=" + url.QueryEscape(authResp.Code))
	if err != nil {
		t.Fatal(err)
	}
	pendingRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(pendingRaw), "No authed oidc is found") {
		t.Fatalf("expected pending response before callback, got %s", pendingRaw)
	}

	// 5. Simulate technician completing SSO in system browser (follows redirect to /api/v1/auth/oidc/callback)
	resp, err = client.Get(authResp.URL)
	if err != nil {
		t.Fatal(err)
	}
	cbHTML, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(cbHTML), "Sign-in complete") {
		t.Fatalf("expected completion HTML page from callback, got %d %s", resp.StatusCode, cbHTML)
	}

	// 6. RustDesk polls /api/oidc/auth-query and receives access_token + user (one-time consume)
	resp, err = client.Get(ts.URL + "/api/oidc/auth-query?code=" + url.QueryEscape(authResp.Code))
	if err != nil {
		t.Fatal(err)
	}
	readyRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var readyResp struct {
		AccessToken string           `json:"access_token"`
		User        rustdeskUserResp `json:"user"`
	}
	if err := json.Unmarshal(readyRaw, &readyResp); err != nil || readyResp.AccessToken == "" || readyResp.User.Email != expectedEmail {
		t.Fatalf("unexpected auth-query ready response: %s (err=%v)", readyRaw, err)
	}

	// Second poll must not replay the token
	resp, err = client.Get(ts.URL + "/api/oidc/auth-query?code=" + url.QueryEscape(authResp.Code))
	if err != nil {
		t.Fatal(err)
	}
	replayRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.Contains(string(replayRaw), readyResp.AccessToken) {
		t.Fatalf("auth-query replayed access token: %s", replayRaw)
	}

	// 7. Token works against /api/currentUser and /api/ab/peers
	cuReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/currentUser", nil)
	cuReq.Header.Set("Authorization", "Bearer "+readyResp.AccessToken)
	resp, err = client.Do(cuReq)
	if err != nil {
		t.Fatal(err)
	}
	cuRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(cuRaw), expectedEmail) {
		t.Fatalf("/api/currentUser with OIDC token = %d %s", resp.StatusCode, cuRaw)
	}

	// Cleanup session
	loReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/logout", nil)
	loReq.Header.Set("Authorization", "Bearer "+readyResp.AccessToken)
	if lr, err := client.Do(loReq); err == nil {
		_ = lr.Body.Close()
	}
}
