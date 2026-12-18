package valkey

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// OIDCAuthState stores ephemeral PKCE + nonce state in Valkey during an Authorization Code flow.
type OIDCAuthState struct {
	State            string    `json:"state"`
	Nonce            string    `json:"nonce"`
	CodeVerifier     string    `json:"code_verifier"`
	ProviderID       string    `json:"provider_id"`
	RedirectURI      string    `json:"redirect_uri"`
	ReturnTo         string    `json:"return_to"`
	RustDeskCode     string    `json:"rustdesk_code,omitempty"`
	RustDeskClientID string    `json:"rustdesk_client_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// RustDeskOIDCResult tracks the handoff of a browser-based OIDC sign-in back to a
// polling RustDesk desktop/mobile client via GET /api/oidc/auth-query.
type RustDeskOIDCResult struct {
	Status      string         `json:"status"` // pending | ready | error
	AccessToken string         `json:"access_token,omitempty"`
	User        *SessionRecord `json:"user,omitempty"`
	Error       string         `json:"error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}

// SessionRecord stores an authenticated technician session in Valkey.
type SessionRecord struct {
	UserID        string    `json:"user_id"`
	Email         string    `json:"email"`
	DisplayName   string    `json:"display_name"`
	Role          string    `json:"role"`        // admin | operator | viewer
	AuthSource    string    `json:"auth_source"` // oidc | local
	ProviderID    string    `json:"provider_id,omitempty"`
	ProviderName  string    `json:"provider_name,omitempty"`
	AllowedOrgIDs []string  `json:"allowed_org_ids,omitempty"`
	Groups        []string  `json:"groups,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func oidcStateKey(state string) string {
	return "rmm:oidc:state:" + state
}

func sessionKey(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return "rmm:session:" + hex.EncodeToString(sum[:])
}

func rustdeskOIDCKey(code string) string {
	sum := sha256.Sum256([]byte(code))
	return "rmm:rd:oidc:" + hex.EncodeToString(sum[:])
}

func (c *Client) SaveRustDeskOIDCResult(ctx context.Context, code string, res RustDeskOIDCResult, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	b, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, rustdeskOIDCKey(code), b, ttl).Err()
}

func (c *Client) GetRustDeskOIDCResult(ctx context.Context, code string) (*RustDeskOIDCResult, error) {
	raw, err := c.rdb.Get(ctx, rustdeskOIDCKey(code)).Bytes()
	if err != nil {
		return nil, err
	}
	var res RustDeskOIDCResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *Client) DeleteRustDeskOIDCResult(ctx context.Context, code string) error {
	return c.rdb.Del(ctx, rustdeskOIDCKey(code)).Err()
}

func (c *Client) SaveOIDCState(ctx context.Context, st OIDCAuthState, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, oidcStateKey(st.State), b, ttl).Err()
}

// ConsumeOIDCState atomically retrieves and deletes an OIDC state token (one-time use).
func (c *Client) ConsumeOIDCState(ctx context.Context, state string) (*OIDCAuthState, error) {
	raw, err := c.rdb.GetDel(ctx, oidcStateKey(state)).Bytes()
	if err != nil {
		return nil, err
	}
	var st OIDCAuthState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (c *Client) SaveSession(ctx context.Context, rawToken string, sess SessionRecord, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	b, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, sessionKey(rawToken), b, ttl).Err()
}

func (c *Client) GetSession(ctx context.Context, rawToken string) (*SessionRecord, error) {
	raw, err := c.rdb.Get(ctx, sessionKey(rawToken)).Bytes()
	if err != nil {
		return nil, err
	}
	var sess SessionRecord
	if err := json.Unmarshal(raw, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (c *Client) DeleteSession(ctx context.Context, rawToken string) error {
	return c.rdb.Del(ctx, sessionKey(rawToken)).Err()
}
