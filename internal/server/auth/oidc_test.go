package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type mockIdP struct {
	server *httptest.Server

	mu              sync.Mutex
	rsaKey          *rsa.PrivateKey
	rsaKid          string
	ecKey           *ecdsa.PrivateKey
	ecKid           string
	signAlg         string // "RS256" | "ES256" | "none"
	expectedCode    string
	expectedPKCE    string
	idTokenClaims   map[string]any
	userinfoClaims  map[string]any
	tamperSignature bool
	publishKeys     bool
}

func newMockIdP(t *testing.T) *mockIdP {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa.GenerateKey: %v", err)
	}

	m := &mockIdP{
		rsaKey:       rsaKey,
		rsaKid:       "rsa-key-1",
		ecKey:        ecKey,
		ecKid:        "ec-key-1",
		signAlg:      "RS256",
		expectedCode: "auth-code-123",
		publishKeys:  true,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		base := m.server.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                base,
			"authorization_endpoint":                base + "/authorize",
			"token_endpoint":                        base + "/token",
			"userinfo_endpoint":                     base + "/userinfo",
			"jwks_uri":                              base + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256", "ES256"},
			"scopes_supported":                      []string{"openid", "profile", "email", "groups"},
		})
	})

	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		var keys []jwkKey
		if m.publishKeys {
			eBytes := big.NewInt(int64(m.rsaKey.E)).Bytes()
			keys = append(keys, jwkKey{
				Kty: "RSA",
				Use: "sig",
				Kid: m.rsaKid,
				Alg: "RS256",
				N:   base64.RawURLEncoding.EncodeToString(m.rsaKey.N.Bytes()),
				E:   base64.RawURLEncoding.EncodeToString(eBytes),
			})
			ecRaw, _ := m.ecKey.PublicKey.Bytes()
			keys = append(keys, jwkKey{
				Kty: "EC",
				Use: "sig",
				Kid: m.ecKid,
				Alg: "ES256",
				Crv: "P-256",
				X:   base64.RawURLEncoding.EncodeToString(ecRaw[1:33]),
				Y:   base64.RawURLEncoding.EncodeToString(ecRaw[33:65]),
			})
		}
		_ = json.NewEncoder(w).Encode(jwksResponse{Keys: keys})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if r.FormValue("code") != m.expectedCode {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		if m.expectedPKCE != "" {
			gotChallenge := PKCEChallenge(r.FormValue("code_verifier"))
			if gotChallenge != m.expectedPKCE {
				http.Error(w, `{"error":"invalid_grant","error_description":"PKCE mismatch"}`, http.StatusBadRequest)
				return
			}
		}

		claims := make(map[string]any, len(m.idTokenClaims)+1)
		for k, v := range m.idTokenClaims {
			claims[k] = v
		}
		if _, hasIss := claims["iss"]; !hasIss {
			claims["iss"] = m.server.URL
		}

		idTok, err := m.signJWT(claims)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "mock-access-token",
			"token_type":   "Bearer",
			"id_token":     idTok,
		})
	})

	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mock-access-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.userinfoClaims == nil {
			_ = json.NewEncoder(w).Encode(map[string]any{})
			return
		}
		_ = json.NewEncoder(w).Encode(m.userinfoClaims)
	})

	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func padBytes(b []byte, size int) []byte {
	if len(b) >= size {
		return b
	}
	out := make([]byte, size)
	copy(out[size-len(b):], b)
	return out
}

func (m *mockIdP) signJWT(claims map[string]any) (string, error) {
	hdr := map[string]string{"typ": "JWT", "alg": m.signAlg}
	switch m.signAlg {
	case "RS256":
		hdr["kid"] = m.rsaKid
	case "ES256":
		hdr["kid"] = m.ecKid
	}
	hb, _ := json.Marshal(hdr)
	pb, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)

	var sig []byte
	switch m.signAlg {
	case "RS256":
		sum := sha256.Sum256([]byte(input))
		var err error
		sig, err = rsa.SignPKCS1v15(rand.Reader, m.rsaKey, crypto.SHA256, sum[:])
		if err != nil {
			return "", err
		}
	case "ES256":
		sum := sha256.Sum256([]byte(input))
		rVal, sVal, err := ecdsa.Sign(rand.Reader, m.ecKey, sum[:])
		if err != nil {
			return "", err
		}
		sig = append(padBytes(rVal.Bytes(), 32), padBytes(sVal.Bytes(), 32)...)
	case "none":
		sig = nil
	}
	if m.tamperSignature && len(sig) > 0 {
		sig[0] ^= 0xff
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func TestOIDCEndToEndRS256AndES256WithKeyRotation(t *testing.T) {
	idp := newMockIdP(t)
	client := NewOIDCClient(idp.server.Client())
	ctx := context.Background()

	// 1. Live Discovery + JWKS probe
	probe, err := client.ProbeProvider(ctx, idp.server.URL)
	if err != nil {
		t.Fatalf("ProbeProvider: %v", err)
	}
	if probe.JWKSKeyCount != 2 {
		t.Fatalf("expected 2 JWKS keys, got %d", probe.JWKSKeyCount)
	}

	cfg := OIDCProviderConfig{
		ID:             "prov-1",
		Name:           "Corporate Keycloak",
		Slug:           "keycloak",
		IssuerURL:      idp.server.URL,
		ClientID:       "rmm-console",
		ClientSecret:   "secret-xyz",
		Scopes:         "openid profile email groups",
		GroupClaim:     "realm_access.roles",
		AdminGroups:    []string{"rmm-admins"},
		OperatorGroups: []string{"rmm-ops"},
		ViewerGroups:   []string{"rmm-viewers"},
		DefaultRole:    "deny",
		AutoProvision:  true,
	}

	// 2. Build Authorization URL with PKCE S256
	verifier, err := RandomToken(32)
	if err != nil {
		t.Fatalf("RandomToken: %v", err)
	}
	doc, err := client.Discover(ctx, cfg.IssuerURL, false)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	authURLStr, err := client.BuildAuthURL(doc, cfg, "http://localhost:8090/api/v1/auth/oidc/callback", "state-1", "nonce-1", verifier)
	if err != nil {
		t.Fatalf("BuildAuthURL: %v", err)
	}
	u, err := url.Parse(authURLStr)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	if u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("code_challenge") != PKCEChallenge(verifier) {
		t.Fatalf("unexpected PKCE challenge query: %s", u.RawQuery)
	}

	// 3. RS256 exchange with nested Keycloak realm_access.roles + UserInfo enrichment
	idp.mu.Lock()
	idp.signAlg = "RS256"
	idp.expectedPKCE = PKCEChallenge(verifier)
	idp.idTokenClaims = map[string]any{
		"sub":   "user-uuid-1",
		"aud":   "rmm-console",
		"exp":   time.Now().Add(5 * time.Minute).Unix(),
		"nonce": "nonce-1",
		"email": "Alice@Corp.Example",
		"name":  "Alice Ops",
		"realm_access": map[string]any{
			"roles": []string{"rmm-admins", "offline_access"},
		},
	}
	idp.userinfoClaims = map[string]any{
		"groups": []string{"extra-group"},
	}
	idp.mu.Unlock()

	ident, err := client.ExchangeAndVerify(ctx, cfg, "http://localhost:8090/api/v1/auth/oidc/callback", "auth-code-123", verifier, "nonce-1")
	if err != nil {
		t.Fatalf("ExchangeAndVerify RS256: %v", err)
	}
	if ident.Email != "alice@corp.example" || ident.Role != "admin" || ident.Subject != "user-uuid-1" {
		t.Fatalf("unexpected verified identity: %+v", ident)
	}

	// 4. ES256 exchange + key rotation (rotate EC key and kid, client must automatically refresh JWKS)
	newECKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa.GenerateKey: %v", err)
	}
	idp.mu.Lock()
	idp.ecKey = newECKey
	idp.ecKid = "ec-key-rotated-2"
	idp.signAlg = "ES256"
	idp.idTokenClaims = map[string]any{
		"sub":   "user-uuid-2",
		"aud":   []string{"other-app", "rmm-console"},
		"exp":   time.Now().Add(5 * time.Minute).Unix(),
		"nonce": "nonce-2",
		"email": "bob@corp.example",
	}
	// Groups returned only via UserInfo endpoint
	idp.userinfoClaims = map[string]any{
		"name":   "Bob Operator",
		"groups": []string{"rmm-ops"},
	}
	idp.mu.Unlock()

	ident2, err := client.ExchangeAndVerify(ctx, cfg, "http://localhost:8090/api/v1/auth/oidc/callback", "auth-code-123", verifier, "nonce-2")
	if err != nil {
		t.Fatalf("ExchangeAndVerify ES256 rotated: %v", err)
	}
	if ident2.Role != "operator" || ident2.DisplayName != "Bob Operator" {
		t.Fatalf("unexpected ES256 identity: %+v", ident2)
	}
}

func TestOIDCSecurityRejections(t *testing.T) {
	idp := newMockIdP(t)
	client := NewOIDCClient(idp.server.Client())
	ctx := context.Background()

	cfg := OIDCProviderConfig{
		ID:          "prov-sec",
		Slug:        "sec",
		IssuerURL:   idp.server.URL,
		ClientID:    "rmm-console",
		DefaultRole: "viewer",
	}

	run := func(name string, mutate func(), expectedErrSubstr string) {
		t.Run(name, func(t *testing.T) {
			idp.mu.Lock()
			idp.signAlg = "RS256"
			idp.tamperSignature = false
			idp.expectedPKCE = ""
			idp.userinfoClaims = nil
			idp.idTokenClaims = map[string]any{
				"sub":   "u1",
				"aud":   "rmm-console",
				"exp":   time.Now().Add(5 * time.Minute).Unix(),
				"nonce": "good-nonce",
				"email": "u1@example.com",
			}
			mutate()
			idp.mu.Unlock()

			_, err := client.ExchangeAndVerify(ctx, cfg, "http://localhost/cb", "auth-code-123", "verifier", "good-nonce")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", expectedErrSubstr)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(expectedErrSubstr)) {
				t.Fatalf("expected error containing %q, got %v", expectedErrSubstr, err)
			}
		})
	}

	run("alg=none rejected", func() { idp.signAlg = "none" }, "unsigned")
	run("tampered signature rejected", func() { idp.tamperSignature = true }, "signature verification failed")
	run("wrong nonce rejected", func() { idp.idTokenClaims["nonce"] = "evil-nonce" }, "nonce mismatch")
	run("expired token rejected", func() { idp.idTokenClaims["exp"] = time.Now().Add(-5 * time.Minute).Unix() }, "expired")
	run("wrong audience rejected", func() { idp.idTokenClaims["aud"] = "wrong-client" }, "audience")
	run("wrong issuer rejected", func() { idp.idTokenClaims["iss"] = "https://evil.idp.local" }, "issuer mismatch")
}

func TestMapGroupsToRoleAndPasswords(t *testing.T) {
	role, err := MapGroupsToRole([]string{"RMM-Admins", "rmm-viewers"}, []string{"rmm-admins"}, []string{"rmm-ops"}, []string{"rmm-viewers"}, "deny")
	if err != nil || role != "admin" {
		t.Fatalf("expected admin precedence, got role=%q err=%v", role, err)
	}
	if _, err := MapGroupsToRole([]string{"unrelated"}, []string{"rmm-admins"}, nil, nil, "deny"); err == nil {
		t.Fatalf("expected deny error for unmapped user")
	}

	hash, err := HashPassword("Sup3rS3cret!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("Sup3rS3cret!", hash) {
		t.Fatalf("VerifyPassword returned false for valid password")
	}
	if VerifyPassword("WrongPassword", hash) {
		t.Fatalf("VerifyPassword returned true for invalid password")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatalf("expected error for short password")
	}
}
