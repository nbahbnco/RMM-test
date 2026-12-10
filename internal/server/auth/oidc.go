package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type OIDCProviderConfig struct {
	ID             string
	Name           string
	Slug           string
	IssuerURL      string
	ClientID       string
	ClientSecret   string
	RedirectURL    string
	Scopes         string
	GroupClaim     string
	AdminGroups    []string
	OperatorGroups []string
	ViewerGroups   []string
	DefaultRole    string // admin | operator | viewer | deny
	AutoProvision  bool
}

type DiscoveryDocument struct {
	Issuer                           string   `json:"issuer"`
	AuthorizationEndpoint            string   `json:"authorization_endpoint"`
	TokenEndpoint                    string   `json:"token_endpoint"`
	UserinfoEndpoint                 string   `json:"userinfo_endpoint,omitempty"`
	JWKSURI                          string   `json:"jwks_uri"`
	EndSessionEndpoint               string   `json:"end_session_endpoint,omitempty"`
	IDTokenSigningAlgValuesSupported []string `json:"id_token_signing_alg_values_supported,omitempty"`
	ScopesSupported                  []string `json:"scopes_supported,omitempty"`
}

type VerifiedIdentity struct {
	Subject     string
	Email       string
	DisplayName string
	Groups      []string
	Role        string
	RawClaims   map[string]any
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type jwksResponse struct {
	Keys []jwkKey `json:"keys"`
}

type cachedDiscovery struct {
	doc       *DiscoveryDocument
	fetchedAt time.Time
}

type cachedJWKS struct {
	keys      []jwkKey
	fetchedAt time.Time
}

// OIDCClient performs standards-compliant OIDC Discovery, PKCE S256 Authorization Code exchange,
// JWKS RS*/ES* signature verification, UserInfo enrichment, and group-to-role mapping in pure Go.
type OIDCClient struct {
	httpClient *http.Client

	mu        sync.RWMutex
	discCache map[string]cachedDiscovery
	jwksCache map[string]cachedJWKS
}

func NewOIDCClient(httpClient *http.Client) *OIDCClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &OIDCClient{
		httpClient: httpClient,
		discCache:  make(map[string]cachedDiscovery),
		jwksCache:  make(map[string]cachedJWKS),
	}
}

func (c *OIDCClient) Discover(ctx context.Context, issuerURL string, forceRefresh bool) (*DiscoveryDocument, error) {
	issuer := strings.TrimRight(strings.TrimSpace(issuerURL), "/")
	if issuer == "" {
		return nil, errors.New("issuer_url is required")
	}
	if !forceRefresh {
		c.mu.RLock()
		if entry, ok := c.discCache[issuer]; ok && time.Since(entry.fetchedAt) < 10*time.Minute {
			c.mu.RUnlock()
			return entry.doc, nil
		}
		c.mu.RUnlock()
	}

	wellKnown := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch OIDC discovery %s: %w", wellKnown, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("OIDC discovery HTTP %d from %s: %s", resp.StatusCode, wellKnown, strings.TrimSpace(string(body)))
	}

	var doc DiscoveryDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode OIDC discovery JSON: %w", err)
	}
	if doc.Issuer == "" || doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return nil, errors.New("OIDC discovery document missing required endpoints (issuer, authorization_endpoint, token_endpoint, jwks_uri)")
	}

	c.mu.Lock()
	c.discCache[issuer] = cachedDiscovery{doc: &doc, fetchedAt: time.Now()}
	c.mu.Unlock()
	return &doc, nil
}

// PKCEChallenge computes BASE64URL-NOPAD(SHA256(verifier)) per RFC 7636 S256.
func PKCEChallenge(codeVerifier string) string {
	sum := sha256.Sum256([]byte(codeVerifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *OIDCClient) BuildAuthURL(doc *DiscoveryDocument, cfg OIDCProviderConfig, redirectURI, state, nonce, codeVerifier string) (string, error) {
	u, err := url.Parse(doc.AuthorizationEndpoint)
	if err != nil {
		return "", fmt.Errorf("invalid authorization_endpoint: %w", err)
	}
	scopes := strings.TrimSpace(cfg.Scopes)
	if scopes == "" {
		scopes = "openid profile email"
	}
	if !strings.Contains(" "+scopes+" ", " openid ") {
		scopes = "openid " + scopes
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", scopes)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", PKCEChallenge(codeVerifier))
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *OIDCClient) ExchangeAndVerify(
	ctx context.Context,
	cfg OIDCProviderConfig,
	redirectURI, code, codeVerifier, expectedNonce string,
) (*VerifiedIdentity, error) {
	doc, err := c.Discover(ctx, cfg.IssuerURL, false)
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", cfg.ClientID)
	form.Set("code_verifier", codeVerifier)
	if strings.TrimSpace(cfg.ClientSecret) != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}

	tokReq, err := http.NewRequestWithContext(ctx, http.MethodPost, doc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq.Header.Set("Accept", "application/json")

	tokResp, err := c.httpClient.Do(tokReq)
	if err != nil {
		return nil, fmt.Errorf("OIDC token exchange request failed: %w", err)
	}
	defer func() { _ = tokResp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(tokResp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	if tokResp.StatusCode < 200 || tokResp.StatusCode >= 300 {
		return nil, fmt.Errorf("OIDC token endpoint returned HTTP %d: %s", tokResp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tokenSet struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		TokenType   string `json:"token_type"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &tokenSet); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}
	if tokenSet.Error != "" {
		return nil, fmt.Errorf("OIDC error %s: %s", tokenSet.Error, tokenSet.ErrorDesc)
	}
	if tokenSet.IDToken == "" {
		return nil, errors.New("OIDC provider did not return an id_token (ensure 'openid' scope is enabled)")
	}

	claims, err := c.verifyIDToken(ctx, doc, cfg, tokenSet.IDToken, expectedNonce)
	if err != nil {
		return nil, err
	}

	// Best-effort UserInfo enrichment (some IdPs such as Authentik/Keycloak/Okta return groups or email here).
	if doc.UserinfoEndpoint != "" && tokenSet.AccessToken != "" {
		if uiClaims, err := c.fetchUserInfo(ctx, doc.UserinfoEndpoint, tokenSet.AccessToken); err == nil {
			for k, v := range uiClaims {
				if k == "sub" {
					continue // never overwrite verified ID token subject
				}
				if _, exists := claims[k]; !exists {
					claims[k] = v
				}
			}
			// If group claim wasn't present in ID token, take from UserInfo.
			if gc := strings.TrimSpace(cfg.GroupClaim); gc != "" {
				if _, ok := claims[gc]; !ok {
					if v, ok2 := uiClaims[gc]; ok2 {
						claims[gc] = v
					}
				}
			}
		}
	}

	sub := stringClaim(claims, "sub")
	if sub == "" {
		return nil, errors.New("OIDC id_token missing 'sub' claim")
	}
	email := stringClaim(claims, "email")
	if email == "" {
		email = stringClaim(claims, "preferred_username")
	}
	if email == "" {
		email = stringClaim(claims, "upn")
	}
	if email == "" {
		email = sub + "@" + cfg.Slug
	}
	displayName := stringClaim(claims, "name")
	if displayName == "" {
		displayName = stringClaim(claims, "preferred_username")
	}
	if displayName == "" {
		displayName = email
	}

	groups := extractGroups(claims, cfg.GroupClaim)
	role, err := MapGroupsToRole(groups, cfg.AdminGroups, cfg.OperatorGroups, cfg.ViewerGroups, cfg.DefaultRole)
	if err != nil {
		return nil, err
	}

	return &VerifiedIdentity{
		Subject:     sub,
		Email:       strings.ToLower(strings.TrimSpace(email)),
		DisplayName: displayName,
		Groups:      groups,
		Role:        role,
		RawClaims:   claims,
	}, nil
}

func (c *OIDCClient) verifyIDToken(
	ctx context.Context,
	doc *DiscoveryDocument,
	cfg OIDCProviderConfig,
	idToken, expectedNonce string,
) (map[string]any, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed JWT id_token")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("decode JWT header: %w", err)
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, fmt.Errorf("parse JWT header: %w", err)
	}
	if hdr.Alg == "" || strings.EqualFold(hdr.Alg, "none") {
		return nil, errors.New("rejected unsigned JWT id_token (alg=none)")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode JWT payload: %w", err)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("decode JWT signature: %w", err)
	}
	signingInput := []byte(parts[0] + "." + parts[1])

	keys, err := c.getJWKS(ctx, doc.JWKSURI, false)
	if err != nil {
		return nil, err
	}
	if err := verifyWithJWKS(keys, hdr.Alg, hdr.Kid, signingInput, sigBytes); err != nil {
		// Key rotation fallback: refresh JWKS once and retry.
		if refreshed, rErr := c.getJWKS(ctx, doc.JWKSURI, true); rErr == nil {
			err = verifyWithJWKS(refreshed, hdr.Alg, hdr.Kid, signingInput, sigBytes)
		}
		if err != nil {
			return nil, fmt.Errorf("JWT signature verification failed: %w", err)
		}
	}

	var claims map[string]any
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, fmt.Errorf("parse JWT claims: %w", err)
	}

	// Verify issuer (iss)
	iss := strings.TrimRight(stringClaim(claims, "iss"), "/")
	expectedIss := strings.TrimRight(doc.Issuer, "/")
	if iss == "" || iss != expectedIss {
		return nil, fmt.Errorf("JWT issuer mismatch: got %q expected %q", iss, expectedIss)
	}

	// Verify audience (aud)
	if !audienceContains(claims["aud"], cfg.ClientID) {
		return nil, fmt.Errorf("JWT audience does not include client_id %q", cfg.ClientID)
	}

	// Verify exp & nbf with 30s clock skew tolerance
	now := float64(time.Now().Unix())
	exp, ok := floatClaim(claims, "exp")
	if !ok || now > exp+30 {
		return nil, errors.New("JWT id_token has expired")
	}
	if nbf, ok := floatClaim(claims, "nbf"); ok && now+30 < nbf {
		return nil, errors.New("JWT id_token is not valid yet (nbf)")
	}

	// Verify nonce
	if expectedNonce != "" {
		if gotNonce := stringClaim(claims, "nonce"); gotNonce != expectedNonce {
			return nil, errors.New("JWT nonce mismatch (possible replay attack)")
		}
	}

	return claims, nil
}

func (c *OIDCClient) getJWKS(ctx context.Context, jwksURI string, forceRefresh bool) ([]jwkKey, error) {
	if !forceRefresh {
		c.mu.RLock()
		if entry, ok := c.jwksCache[jwksURI]; ok && time.Since(entry.fetchedAt) < 10*time.Minute {
			c.mu.RUnlock()
			return entry.keys, nil
		}
		c.mu.RUnlock()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS %s: %w", jwksURI, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("JWKS endpoint returned HTTP %d", resp.StatusCode)
	}
	var out jwksResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode JWKS: %w", err)
	}
	if len(out.Keys) == 0 {
		return nil, errors.New("JWKS endpoint returned zero keys")
	}

	c.mu.Lock()
	c.jwksCache[jwksURI] = cachedJWKS{keys: out.Keys, fetchedAt: time.Now()}
	c.mu.Unlock()
	return out.Keys, nil
}

func (c *OIDCClient) fetchUserInfo(ctx context.Context, endpoint, accessToken string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("userinfo HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func verifyWithJWKS(keys []jwkKey, alg, kid string, signingInput, sig []byte) error {
	var candidates []jwkKey
	for _, k := range keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		candidates = append(candidates, k)
	}
	if len(candidates) == 0 {
		return fmt.Errorf("no matching JWK found for kid=%q alg=%q", kid, alg)
	}
	var lastErr error
	for _, k := range candidates {
		if err := verifyJWTWithJWK(k, alg, signingInput, sig); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

func verifyJWTWithJWK(k jwkKey, alg string, signingInput, sig []byte) error {
	switch alg {
	case "RS256", "RS384", "RS512":
		if k.Kty != "RSA" {
			return errors.New("key type mismatch (expected RSA)")
		}
		pub, err := parseRSAPublicKey(k)
		if err != nil {
			return err
		}
		hAlg, digest := hashByAlg(alg, signingInput)
		return rsa.VerifyPKCS1v15(pub, hAlg, digest, sig)

	case "ES256", "ES384", "ES512":
		if k.Kty != "EC" {
			return errors.New("key type mismatch (expected EC)")
		}
		pub, keySize, err := parseECPublicKey(k)
		if err != nil {
			return err
		}
		if len(sig) != 2*keySize {
			return errors.New("invalid ECDSA signature length")
		}
		r := new(big.Int).SetBytes(sig[:keySize])
		s := new(big.Int).SetBytes(sig[keySize:])
		_, digest := hashByAlg(alg, signingInput)
		if !ecdsa.Verify(pub, digest, r, s) {
			return errors.New("ECDSA signature invalid")
		}
		return nil

	default:
		return fmt.Errorf("unsupported JWT signing algorithm %q", alg)
	}
}

func hashByAlg(alg string, data []byte) (crypto.Hash, []byte) {
	var h hash.Hash
	var ch crypto.Hash
	switch alg {
	case "RS384", "ES384":
		ch = crypto.SHA384
		h = sha512.New384()
	case "RS512", "ES512":
		ch = crypto.SHA512
		h = sha512.New()
	default:
		ch = crypto.SHA256
		h = sha256.New()
	}
	_, _ = h.Write(data)
	return ch, h.Sum(nil)
}

func parseRSAPublicKey(k jwkKey) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("invalid RSA modulus n")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil || len(eBytes) == 0 {
		return nil, errors.New("invalid RSA exponent e")
	}
	eInt := new(big.Int).SetBytes(eBytes)
	if !eInt.IsInt64() || eInt.Int64() <= 0 {
		return nil, errors.New("invalid RSA exponent value")
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(eInt.Int64()),
	}, nil
}

func parseECPublicKey(k jwkKey) (*ecdsa.PublicKey, int, error) {
	var curve elliptic.Curve
	var keySize int
	switch k.Crv {
	case "P-256":
		curve = elliptic.P256()
		keySize = 32
	case "P-384":
		curve = elliptic.P384()
		keySize = 48
	case "P-521":
		curve = elliptic.P521()
		keySize = 66
	default:
		return nil, 0, fmt.Errorf("unsupported EC curve %q", k.Crv)
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil || len(xBytes) == 0 || len(xBytes) > keySize {
		return nil, 0, errors.New("invalid EC x coordinate")
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
	if err != nil || len(yBytes) == 0 || len(yBytes) > keySize {
		return nil, 0, errors.New("invalid EC y coordinate")
	}
	uncompressed := make([]byte, 1+2*keySize)
	uncompressed[0] = 0x04
	copy(uncompressed[1+keySize-len(xBytes):1+keySize], xBytes)
	copy(uncompressed[1+2*keySize-len(yBytes):], yBytes)
	pub, err := ecdsa.ParseUncompressedPublicKey(curve, uncompressed)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid EC public key: %w", err)
	}
	return pub, keySize, nil
}

func audienceContains(aud any, clientID string) bool {
	switch v := aud.(type) {
	case string:
		return v == clientID
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == clientID {
				return true
			}
		}
	}
	return false
}

func stringClaim(claims map[string]any, key string) string {
	if v, ok := claims[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func floatClaim(claims map[string]any, key string) (float64, bool) {
	switch v := claims[key].(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func extractGroups(claims map[string]any, configuredClaim string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		key := strings.ToLower(val)
		if !seen[key] {
			seen[key] = true
			out = append(out, val)
		}
	}
	extractFromVal := func(v any) {
		switch t := v.(type) {
		case []any:
			for _, item := range t {
				if s, ok := item.(string); ok {
					add(s)
				}
			}
		case []string:
			for _, s := range t {
				add(s)
			}
		case string:
			for _, part := range strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
				add(part)
			}
		}
	}
	lookupPath := func(path string) any {
		cur := any(claims)
		for _, seg := range strings.Split(path, ".") {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil
			}
			cur = m[seg]
		}
		return cur
	}

	paths := []string{}
	if strings.TrimSpace(configuredClaim) != "" {
		paths = append(paths, strings.TrimSpace(configuredClaim))
	}
	paths = append(paths, "groups", "roles", "realm_access.roles")
	for _, p := range paths {
		if v := lookupPath(p); v != nil {
			extractFromVal(v)
		}
	}
	return out
}

// MapGroupsToRole resolves the highest-privilege RMM role matched by the user's OIDC group claims.
func MapGroupsToRole(userGroups, adminGroups, operatorGroups, viewerGroups []string, defaultRole string) (string, error) {
	hasAny := func(targets []string) bool {
		if len(targets) == 0 || len(userGroups) == 0 {
			return false
		}
		set := make(map[string]bool, len(userGroups))
		for _, g := range userGroups {
			set[strings.ToLower(strings.TrimSpace(g))] = true
		}
		for _, t := range targets {
			if set[strings.ToLower(strings.TrimSpace(t))] {
				return true
			}
		}
		return false
	}

	if hasAny(adminGroups) {
		return "admin", nil
	}
	if hasAny(operatorGroups) {
		return "operator", nil
	}
	if hasAny(viewerGroups) {
		return "viewer", nil
	}

	def := strings.ToLower(strings.TrimSpace(defaultRole))
	switch def {
	case "admin", "operator", "viewer":
		return def, nil
	case "deny":
		return "", errors.New("access denied: your OIDC account is not a member of any authorized RMM group")
	default:
		return "viewer", nil
	}
}
