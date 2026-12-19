package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type AuthSettings struct {
	EnforceAuth              bool      `json:"enforce_auth"`
	AllowLocalLogin          bool      `json:"allow_local_login"`
	RequireScriptApproval    bool      `json:"require_script_approval"`
	ScriptApprovalMinTargets int       `json:"script_approval_min_targets"`
	SessionTTLHours          int       `json:"session_ttl_hours"`
	UpdatedAt                time.Time `json:"updated_at"`
}

type OIDCProvider struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Slug            string    `json:"slug"`
	IssuerURL       string    `json:"issuer_url"`
	ClientID        string    `json:"client_id"`
	ClientSecret    string    `json:"-"`
	HasClientSecret bool      `json:"has_client_secret"`
	RedirectURL     string    `json:"redirect_url"`
	Scopes          string    `json:"scopes"`
	GroupClaim      string    `json:"group_claim"`
	AdminGroups     []string  `json:"admin_groups"`
	OperatorGroups  []string  `json:"operator_groups"`
	ViewerGroups    []string  `json:"viewer_groups"`
	DefaultRole     string    `json:"default_role"`
	AutoProvision   bool      `json:"auto_provision"`
	Enabled         bool      `json:"enabled"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type User struct {
	ID               string     `json:"id"`
	Email            string     `json:"email"`
	DisplayName      string     `json:"display_name"`
	Role             string     `json:"role"`
	AuthSource       string     `json:"auth_source"`
	OIDCProviderID   string     `json:"oidc_provider_id,omitempty"`
	OIDCProviderName string     `json:"oidc_provider_name,omitempty"`
	OIDCSubject      string     `json:"oidc_subject,omitempty"`
	PasswordHash     string     `json:"-"`
	AllowedOrgIDs    []string   `json:"allowed_org_ids"`
	Enabled          bool       `json:"enabled"`
	Locale           string     `json:"locale,omitempty"`
	LastLoginAt      *time.Time `json:"last_login_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type ScriptApprovalRequest struct {
	ID               string            `json:"id"`
	OrgID            string            `json:"org_id"`
	OrgName          string            `json:"org_name,omitempty"`
	RequesterID      string            `json:"requester_id,omitempty"`
	RequesterActor   string            `json:"requester_actor"`
	ReviewerID       string            `json:"reviewer_id,omitempty"`
	ReviewerActor    string            `json:"reviewer_actor,omitempty"`
	Status           string            `json:"status"`
	DecisionNote     string            `json:"decision_note,omitempty"`
	ScriptName       string            `json:"script_name"`
	Shell            string            `json:"shell"`
	RunAs            string            `json:"run_as"`
	ScriptBody       string            `json:"script_body"`
	ScriptSHA256     string            `json:"script_sha256"`
	Args             []string          `json:"args"`
	Env              map[string]string `json:"env"`
	TimeoutSeconds   int               `json:"timeout_seconds"`
	TTLMinutes       int               `json:"ttl_minutes"`
	TargetSelector   TargetSelector    `json:"target_selector"`
	TargetAgentIDs   []string          `json:"target_agent_ids"`
	TargetSummary    string            `json:"target_summary"`
	DispatchedJobIDs []string          `json:"dispatched_job_ids"`
	CreatedAt        time.Time         `json:"created_at"`
	ReviewedAt       *time.Time        `json:"reviewed_at,omitempty"`
}

type AuditLogEntry struct {
	ID         string          `json:"id"`
	OrgID      string          `json:"org_id,omitempty"`
	OrgName    string          `json:"org_name,omitempty"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Details    json.RawMessage `json:"details"`
	CreatedAt  time.Time       `json:"created_at"`
}

type AuditLogFilter struct {
	OrgID         string
	Actor         string
	Action        string
	TargetType    string
	Query         string
	SubjectUserID string
	SubjectEmail  string
	From          *time.Time
	To            *time.Time
	Limit         int
	Ascending     bool
}

var slugSanitizer = regexp.MustCompile(`[^a-z0-9-]+`)

func normalizeSlug(raw, fallbackName string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(fallbackName))
	}
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "_", "-")
	s = slugSanitizer.ReplaceAllString(s, "")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "oidc-" + uuid.NewString()[:8]
	}
	return s
}

func cleanStringSlice(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool)
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		k := strings.ToLower(s)
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

// --- Auth Settings ---

func (s *Store) GetAuthSettings(ctx context.Context) (*AuthSettings, error) {
	var cfg AuthSettings
	err := s.pool.QueryRow(ctx, `
		SELECT enforce_auth, allow_local_login, require_script_approval,
		       script_approval_min_targets, session_ttl_hours, updated_at
		FROM auth_settings WHERE id = 1
	`).Scan(
		&cfg.EnforceAuth, &cfg.AllowLocalLogin, &cfg.RequireScriptApproval,
		&cfg.ScriptApprovalMinTargets, &cfg.SessionTTLHours, &cfg.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = s.pool.Exec(ctx, `INSERT INTO auth_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING`)
		return &AuthSettings{
			EnforceAuth:              false,
			AllowLocalLogin:          true,
			RequireScriptApproval:    false,
			ScriptApprovalMinTargets: 2,
			SessionTTLHours:          12,
			UpdatedAt:                time.Now().UTC(),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *Store) UpdateAuthSettings(ctx context.Context, cfg AuthSettings) (*AuthSettings, error) {
	if cfg.ScriptApprovalMinTargets < 1 {
		cfg.ScriptApprovalMinTargets = 1
	}
	if cfg.SessionTTLHours < 1 {
		cfg.SessionTTLHours = 12
	}
	if cfg.SessionTTLHours > 720 {
		cfg.SessionTTLHours = 720
	}
	var out AuthSettings
	err := s.pool.QueryRow(ctx, `
		INSERT INTO auth_settings (id, enforce_auth, allow_local_login, require_script_approval, script_approval_min_targets, session_ttl_hours, updated_at)
		VALUES (1, $1, $2, $3, $4, $5, NOW())
		ON CONFLICT (id) DO UPDATE SET
			enforce_auth = EXCLUDED.enforce_auth,
			allow_local_login = EXCLUDED.allow_local_login,
			require_script_approval = EXCLUDED.require_script_approval,
			script_approval_min_targets = EXCLUDED.script_approval_min_targets,
			session_ttl_hours = EXCLUDED.session_ttl_hours,
			updated_at = NOW()
		RETURNING enforce_auth, allow_local_login, require_script_approval, script_approval_min_targets, session_ttl_hours, updated_at
	`, cfg.EnforceAuth, cfg.AllowLocalLogin, cfg.RequireScriptApproval, cfg.ScriptApprovalMinTargets, cfg.SessionTTLHours).Scan(
		&out.EnforceAuth, &out.AllowLocalLogin, &out.RequireScriptApproval,
		&out.ScriptApprovalMinTargets, &out.SessionTTLHours, &out.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// --- OIDC Providers ---

func scanOIDCProvider(row pgx.Row) (*OIDCProvider, error) {
	var p OIDCProvider
	var adminJSON, opJSON, viewerJSON []byte
	err := row.Scan(
		&p.ID, &p.Name, &p.Slug, &p.IssuerURL, &p.ClientID, &p.ClientSecret, &p.RedirectURL,
		&p.Scopes, &p.GroupClaim, &adminJSON, &opJSON, &viewerJSON,
		&p.DefaultRole, &p.AutoProvision, &p.Enabled, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.HasClientSecret = p.ClientSecret != ""
	_ = json.Unmarshal(adminJSON, &p.AdminGroups)
	_ = json.Unmarshal(opJSON, &p.OperatorGroups)
	_ = json.Unmarshal(viewerJSON, &p.ViewerGroups)
	if p.AdminGroups == nil {
		p.AdminGroups = []string{}
	}
	if p.OperatorGroups == nil {
		p.OperatorGroups = []string{}
	}
	if p.ViewerGroups == nil {
		p.ViewerGroups = []string{}
	}
	return &p, nil
}

const oidcProviderCols = `
	id, name, slug, issuer_url, client_id, client_secret, redirect_url,
	scopes, group_claim, admin_groups, operator_groups, viewer_groups,
	default_role, auto_provision, enabled, created_at, updated_at
`

func (s *Store) ListOIDCProviders(ctx context.Context, enabledOnly bool) ([]OIDCProvider, error) {
	q := `SELECT ` + oidcProviderCols + ` FROM oidc_providers`
	if enabledOnly {
		q += ` WHERE enabled = TRUE`
	}
	q += ` ORDER BY created_at ASC`
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []OIDCProvider{}
	for rows.Next() {
		p, err := scanOIDCProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetOIDCProvider(ctx context.Context, id string) (*OIDCProvider, error) {
	return scanOIDCProvider(s.pool.QueryRow(ctx, `SELECT `+oidcProviderCols+` FROM oidc_providers WHERE id = $1`, id))
}

func (s *Store) GetOIDCProviderBySlug(ctx context.Context, slug string) (*OIDCProvider, error) {
	return scanOIDCProvider(s.pool.QueryRow(ctx, `SELECT `+oidcProviderCols+` FROM oidc_providers WHERE slug = $1`, strings.ToLower(strings.TrimSpace(slug))))
}

func normalizeOIDCProviderDefaults(p *OIDCProvider) error {
	p.Name = strings.TrimSpace(p.Name)
	p.IssuerURL = strings.TrimRight(strings.TrimSpace(p.IssuerURL), "/")
	p.ClientID = strings.TrimSpace(p.ClientID)
	p.RedirectURL = strings.TrimSpace(p.RedirectURL)
	p.Scopes = strings.TrimSpace(p.Scopes)
	p.GroupClaim = strings.TrimSpace(p.GroupClaim)
	if p.Name == "" || p.IssuerURL == "" || p.ClientID == "" {
		return errors.New("name, issuer_url, and client_id are required")
	}
	p.Slug = normalizeSlug(p.Slug, p.Name)
	if p.Scopes == "" {
		p.Scopes = "openid profile email groups"
	}
	if p.GroupClaim == "" {
		p.GroupClaim = "groups"
	}
	p.DefaultRole = strings.ToLower(strings.TrimSpace(p.DefaultRole))
	switch p.DefaultRole {
	case "admin", "operator", "viewer", "deny":
	default:
		p.DefaultRole = "viewer"
	}
	p.AdminGroups = cleanStringSlice(p.AdminGroups)
	p.OperatorGroups = cleanStringSlice(p.OperatorGroups)
	p.ViewerGroups = cleanStringSlice(p.ViewerGroups)
	return nil
}

func (s *Store) CreateOIDCProvider(ctx context.Context, p *OIDCProvider) (*OIDCProvider, error) {
	if err := normalizeOIDCProviderDefaults(p); err != nil {
		return nil, err
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	adminB, _ := json.Marshal(p.AdminGroups)
	opB, _ := json.Marshal(p.OperatorGroups)
	viewerB, _ := json.Marshal(p.ViewerGroups)

	return scanOIDCProvider(s.pool.QueryRow(ctx, `
		INSERT INTO oidc_providers (
			id, name, slug, issuer_url, client_id, client_secret, redirect_url,
			scopes, group_claim, admin_groups, operator_groups, viewer_groups,
			default_role, auto_provision, enabled
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING `+oidcProviderCols,
		p.ID, p.Name, p.Slug, p.IssuerURL, p.ClientID, p.ClientSecret, p.RedirectURL,
		p.Scopes, p.GroupClaim, adminB, opB, viewerB,
		p.DefaultRole, p.AutoProvision, p.Enabled,
	))
}

func (s *Store) UpdateOIDCProvider(ctx context.Context, p *OIDCProvider, replaceSecret bool) (*OIDCProvider, error) {
	if err := normalizeOIDCProviderDefaults(p); err != nil {
		return nil, err
	}
	existing, err := s.GetOIDCProvider(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	secret := existing.ClientSecret
	if replaceSecret {
		secret = p.ClientSecret
	}
	adminB, _ := json.Marshal(p.AdminGroups)
	opB, _ := json.Marshal(p.OperatorGroups)
	viewerB, _ := json.Marshal(p.ViewerGroups)

	return scanOIDCProvider(s.pool.QueryRow(ctx, `
		UPDATE oidc_providers SET
			name = $2,
			slug = $3,
			issuer_url = $4,
			client_id = $5,
			client_secret = $6,
			redirect_url = $7,
			scopes = $8,
			group_claim = $9,
			admin_groups = $10,
			operator_groups = $11,
			viewer_groups = $12,
			default_role = $13,
			auto_provision = $14,
			enabled = $15,
			updated_at = NOW()
		WHERE id = $1
		RETURNING `+oidcProviderCols,
		p.ID, p.Name, p.Slug, p.IssuerURL, p.ClientID, secret, p.RedirectURL,
		p.Scopes, p.GroupClaim, adminB, opB, viewerB,
		p.DefaultRole, p.AutoProvision, p.Enabled,
	))
}

func (s *Store) UpsertOIDCProviderBySlug(ctx context.Context, p *OIDCProvider) (*OIDCProvider, error) {
	if err := normalizeOIDCProviderDefaults(p); err != nil {
		return nil, err
	}
	existing, err := s.GetOIDCProviderBySlug(ctx, p.Slug)
	if err == nil && existing != nil {
		p.ID = existing.ID
		return s.UpdateOIDCProvider(ctx, p, p.ClientSecret != "")
	}
	return s.CreateOIDCProvider(ctx, p)
}

func (s *Store) DeleteOIDCProvider(ctx context.Context, id string) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM oidc_providers WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// --- Users ---

func scanUser(row pgx.Row) (*User, error) {
	var u User
	var provID, provName *string
	var allowedOrgsJSON []byte
	err := row.Scan(
		&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.AuthSource,
		&provID, &provName, &u.OIDCSubject, &u.PasswordHash,
		&allowedOrgsJSON, &u.Enabled, &u.Locale, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if provID != nil {
		u.OIDCProviderID = *provID
	}
	if provName != nil {
		u.OIDCProviderName = *provName
	}
	_ = json.Unmarshal(allowedOrgsJSON, &u.AllowedOrgIDs)
	if u.AllowedOrgIDs == nil {
		u.AllowedOrgIDs = []string{}
	}
	return &u, nil
}

const userSelectQuery = `
	SELECT u.id, u.email, u.display_name, u.role, u.auth_source,
	       u.oidc_provider_id::text, p.name, u.oidc_subject, u.password_hash,
	       u.allowed_org_ids, u.enabled, u.locale, u.last_login_at, u.created_at, u.updated_at
	FROM users u
	LEFT JOIN oidc_providers p ON p.id = u.oidc_provider_id
`

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, userSelectQuery+` ORDER BY u.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(s.pool.QueryRow(ctx, userSelectQuery+` WHERE u.id = $1`, id))
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.pool.QueryRow(ctx, userSelectQuery+` WHERE LOWER(u.email) = LOWER($1)`, strings.TrimSpace(email)))
}

func (s *Store) UpdateUserLocale(ctx context.Context, userID, locale string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET locale = $2, updated_at = NOW() WHERE id = $1`, strings.TrimSpace(userID), strings.TrimSpace(locale))
	return err
}

func normalizeUserRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin":
		return "admin"
	case "operator":
		return "operator"
	default:
		return "viewer"
	}
}

func (s *Store) CreateLocalUser(ctx context.Context, email, displayName, role, passwordHash string, allowedOrgIDs []string) (*User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || passwordHash == "" {
		return nil, errors.New("email and password are required")
	}
	if strings.TrimSpace(displayName) == "" {
		displayName = email
	}
	role = normalizeUserRole(role)
	allowedOrgIDs = cleanStringSlice(allowedOrgIDs)
	orgB, _ := json.Marshal(allowedOrgIDs)
	id := uuid.NewString()

	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (id, email, display_name, role, auth_source, password_hash, allowed_org_ids, enabled)
		VALUES ($1, $2, $3, $4, 'local', $5, $6, TRUE)
	`, id, email, strings.TrimSpace(displayName), role, passwordHash, orgB)
	if err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

// UpsertOIDCUser links or JIT-provisions a user authenticated via an OIDC provider.
func (s *Store) UpsertOIDCUser(
	ctx context.Context,
	providerID, subject, email, displayName, mappedRole string,
	autoProvision bool,
) (*User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	subject = strings.TrimSpace(subject)
	mappedRole = normalizeUserRole(mappedRole)
	if displayName == "" {
		displayName = email
	}

	// 1. Try existing by (oidc_provider_id, oidc_subject)
	var existingID string
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM users WHERE oidc_provider_id = $1 AND oidc_subject = $2
	`, providerID, subject).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		// 2. Try existing by email (links pre-created user to OIDC subject)
		err = s.pool.QueryRow(ctx, `
			SELECT id FROM users WHERE LOWER(email) = LOWER($1)
		`, email).Scan(&existingID)
	}

	if err == nil && existingID != "" {
		_, uErr := s.pool.Exec(ctx, `
			UPDATE users SET
				email = $2,
				display_name = $3,
				role = $4,
				auth_source = 'oidc',
				oidc_provider_id = $5,
				oidc_subject = $6,
				last_login_at = NOW(),
				updated_at = NOW()
			WHERE id = $1
		`, existingID, email, displayName, mappedRole, providerID, subject)
		if uErr != nil {
			return nil, uErr
		}
		u, gErr := s.GetUser(ctx, existingID)
		if gErr != nil {
			return nil, gErr
		}
		if !u.Enabled {
			return nil, errors.New("account is disabled by administrator")
		}
		return u, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if !autoProvision {
		return nil, errors.New("user is not provisioned and auto-provisioning is disabled for this OIDC provider")
	}

	id := uuid.NewString()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO users (id, email, display_name, role, auth_source, oidc_provider_id, oidc_subject, allowed_org_ids, enabled, last_login_at)
		VALUES ($1, $2, $3, $4, 'oidc', $5, $6, '[]'::jsonb, TRUE, NOW())
	`, id, email, displayName, mappedRole, providerID, subject)
	if err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

func (s *Store) UpdateUser(ctx context.Context, id, displayName, role string, enabled bool, allowedOrgIDs []string, newPasswordHash string) (*User, error) {
	role = normalizeUserRole(role)
	allowedOrgIDs = cleanStringSlice(allowedOrgIDs)
	orgB, _ := json.Marshal(allowedOrgIDs)

	var err error
	if newPasswordHash != "" {
		_, err = s.pool.Exec(ctx, `
			UPDATE users SET display_name = $2, role = $3, enabled = $4, allowed_org_ids = $5, password_hash = $6, updated_at = NOW()
			WHERE id = $1
		`, id, strings.TrimSpace(displayName), role, enabled, orgB, newPasswordHash)
	} else {
		_, err = s.pool.Exec(ctx, `
			UPDATE users SET display_name = $2, role = $3, enabled = $4, allowed_org_ids = $5, updated_at = NOW()
			WHERE id = $1
		`, id, strings.TrimSpace(displayName), role, enabled, orgB)
	}
	if err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

func (s *Store) TouchUserLogin(ctx context.Context, id string) {
	_, _ = s.pool.Exec(ctx, `UPDATE users SET last_login_at = NOW() WHERE id = $1`, id)
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// --- Two-Person Script Approval Queue ---

func scanScriptApproval(row pgx.Row) (*ScriptApprovalRequest, error) {
	var r ScriptApprovalRequest
	var orgName *string
	var argsB, envB, selB, targetIDsB, jobIDsB []byte
	err := row.Scan(
		&r.ID, &r.OrgID, &orgName, &r.RequesterID, &r.RequesterActor,
		&r.ReviewerID, &r.ReviewerActor, &r.Status, &r.DecisionNote,
		&r.ScriptName, &r.Shell, &r.RunAs, &r.ScriptBody, &r.ScriptSHA256,
		&argsB, &envB, &r.TimeoutSeconds, &r.TTLMinutes,
		&selB, &targetIDsB, &r.TargetSummary, &jobIDsB, &r.CreatedAt, &r.ReviewedAt,
	)
	if err != nil {
		return nil, err
	}
	if orgName != nil {
		r.OrgName = *orgName
	}
	_ = json.Unmarshal(argsB, &r.Args)
	_ = json.Unmarshal(envB, &r.Env)
	_ = json.Unmarshal(selB, &r.TargetSelector)
	_ = json.Unmarshal(targetIDsB, &r.TargetAgentIDs)
	_ = json.Unmarshal(jobIDsB, &r.DispatchedJobIDs)
	if r.Args == nil {
		r.Args = []string{}
	}
	if r.Env == nil {
		r.Env = map[string]string{}
	}
	if r.TargetAgentIDs == nil {
		r.TargetAgentIDs = []string{}
	}
	if r.DispatchedJobIDs == nil {
		r.DispatchedJobIDs = []string{}
	}
	return &r, nil
}

const scriptApprovalSelect = `
	SELECT r.id, r.org_id, o.name, r.requester_id, r.requester_actor,
	       r.reviewer_id, r.reviewer_actor, r.status, r.decision_note,
	       r.script_name, r.shell, r.run_as, r.script_body, r.script_sha256,
	       r.args, r.env_json, r.timeout_seconds, r.ttl_minutes,
	       r.target_selector, r.target_agent_ids, r.target_summary, r.dispatched_job_ids,
	       r.created_at, r.reviewed_at
	FROM script_approval_requests r
	LEFT JOIN organizations o ON o.id = r.org_id
`

func (s *Store) CreateScriptApproval(ctx context.Context, req *ScriptApprovalRequest) (*ScriptApprovalRequest, error) {
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	argsB, _ := json.Marshal(req.Args)
	envB, _ := json.Marshal(req.Env)
	selB, _ := json.Marshal(req.TargetSelector)
	idsB, _ := json.Marshal(req.TargetAgentIDs)

	_, err := s.pool.Exec(ctx, `
		INSERT INTO script_approval_requests (
			id, org_id, requester_id, requester_actor, status,
			script_name, shell, run_as, script_body, script_sha256,
			args, env_json, timeout_seconds, ttl_minutes,
			target_selector, target_agent_ids, target_summary
		) VALUES ($1,$2,$3,$4,'pending',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
	`, req.ID, req.OrgID, req.RequesterID, req.RequesterActor,
		req.ScriptName, req.Shell, req.RunAs, req.ScriptBody, req.ScriptSHA256,
		argsB, envB, req.TimeoutSeconds, req.TTLMinutes,
		selB, idsB, req.TargetSummary,
	)
	if err != nil {
		return nil, err
	}
	return s.GetScriptApproval(ctx, req.ID)
}

func (s *Store) GetScriptApproval(ctx context.Context, id string) (*ScriptApprovalRequest, error) {
	return scanScriptApproval(s.pool.QueryRow(ctx, scriptApprovalSelect+` WHERE r.id = $1`, id))
}

func (s *Store) ListScriptApprovals(ctx context.Context, status string, limit int) ([]ScriptApprovalRequest, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows pgx.Rows
	var err error
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		rows, err = s.pool.Query(ctx, scriptApprovalSelect+` WHERE r.status = $1 ORDER BY r.created_at DESC LIMIT $2`, st, limit)
	} else {
		rows, err = s.pool.Query(ctx, scriptApprovalSelect+` ORDER BY CASE WHEN r.status='pending' THEN 0 ELSE 1 END, r.created_at DESC LIMIT $1`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScriptApprovalRequest{}
	for rows.Next() {
		item, err := scanScriptApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (s *Store) DecideScriptApproval(
	ctx context.Context,
	id, status, reviewerID, reviewerActor, note string,
	dispatchedJobIDs []string,
) (*ScriptApprovalRequest, error) {
	if status != "approved" && status != "rejected" {
		return nil, errors.New("invalid approval decision status")
	}
	if dispatchedJobIDs == nil {
		dispatchedJobIDs = []string{}
	}
	jobIDsB, _ := json.Marshal(dispatchedJobIDs)
	ct, err := s.pool.Exec(ctx, `
		UPDATE script_approval_requests SET
			status = $2,
			reviewer_id = $3,
			reviewer_actor = $4,
			decision_note = $5,
			dispatched_job_ids = $6,
			reviewed_at = NOW()
		WHERE id = $1 AND status = 'pending'
	`, id, status, reviewerID, reviewerActor, strings.TrimSpace(note), jobIDsB)
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		return nil, errors.New("approval request is no longer pending")
	}
	return s.GetScriptApproval(ctx, id)
}

// --- Immutable Audit Logs ---

func buildAuditLogWhere(f AuditLogFilter) (string, []any, int) {
	var conds []string
	var args []any
	idx := 1

	if v := strings.TrimSpace(f.OrgID); v != "" {
		conds = append(conds, fmt.Sprintf("a.org_id = $%d", idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.Actor); v != "" {
		conds = append(conds, fmt.Sprintf("LOWER(a.actor) LIKE $%d", idx))
		args = append(args, "%"+strings.ToLower(v)+"%")
		idx++
	}
	if v := strings.TrimSpace(f.Action); v != "" {
		conds = append(conds, fmt.Sprintf("LOWER(a.action) LIKE $%d", idx))
		args = append(args, "%"+strings.ToLower(v)+"%")
		idx++
	}
	if v := strings.TrimSpace(f.TargetType); v != "" {
		conds = append(conds, fmt.Sprintf("LOWER(a.target_type) = $%d", idx))
		args = append(args, strings.ToLower(v))
		idx++
	}
	if uid, em := strings.TrimSpace(f.SubjectUserID), strings.ToLower(strings.TrimSpace(f.SubjectEmail)); uid != "" || em != "" {
		var subConds []string
		if em != "" {
			subConds = append(subConds, fmt.Sprintf("LOWER(a.actor) = $%d", idx))
			args = append(args, em)
			idx++
			subConds = append(subConds, fmt.Sprintf("(LOWER(a.target_type) = 'user' AND LOWER(a.target_id) = $%d)", idx))
			args = append(args, em)
			idx++
		}
		if uid != "" {
			subConds = append(subConds, fmt.Sprintf("(LOWER(a.target_type) = 'user' AND a.target_id = $%d)", idx))
			args = append(args, uid)
			idx++
		}
		conds = append(conds, "("+strings.Join(subConds, " OR ")+")")
	}
	if v := strings.TrimSpace(f.Query); v != "" {
		conds = append(conds, fmt.Sprintf("(LOWER(a.actor) LIKE $%d OR LOWER(a.action) LIKE $%d OR LOWER(a.target_id) LIKE $%d OR LOWER(a.details::text) LIKE $%d)", idx, idx, idx, idx))
		args = append(args, "%"+strings.ToLower(v)+"%")
		idx++
	}
	if f.From != nil {
		conds = append(conds, fmt.Sprintf("a.created_at >= $%d", idx))
		args = append(args, f.From.UTC())
		idx++
	}
	if f.To != nil {
		conds = append(conds, fmt.Sprintf("a.created_at <= $%d", idx))
		args = append(args, f.To.UTC())
		idx++
	}

	if len(conds) == 0 {
		return "", args, idx
	}
	return " WHERE " + strings.Join(conds, " AND "), args, idx
}

func (s *Store) CountAuditLogs(ctx context.Context, f AuditLogFilter) (int, error) {
	where, args, _ := buildAuditLogWhere(f)
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs a`+where, args...).Scan(&n)
	return n, err
}

func (s *Store) ListAuditLogs(ctx context.Context, f AuditLogFilter) ([]AuditLogEntry, error) {
	if f.Limit <= 0 {
		f.Limit = 100
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	return s.queryAuditLogs(ctx, f)
}

// ListAuditLogsForExport fetches up to 10,000 matching audit records for compliance reports.
func (s *Store) ListAuditLogsForExport(ctx context.Context, f AuditLogFilter) ([]AuditLogEntry, error) {
	if f.Limit <= 0 || f.Limit > 10000 {
		f.Limit = 10000
	}
	return s.queryAuditLogs(ctx, f)
}

func (s *Store) queryAuditLogs(ctx context.Context, f AuditLogFilter) ([]AuditLogEntry, error) {
	where, args, idx := buildAuditLogWhere(f)
	order := "DESC"
	if f.Ascending {
		order = "ASC"
	}
	q := `
		SELECT a.id, a.org_id::text, o.name, a.actor, a.action, a.target_type, a.target_id, a.details, a.created_at
		FROM audit_logs a
		LEFT JOIN organizations o ON o.id = a.org_id
	` + where + fmt.Sprintf(" ORDER BY a.created_at %s, a.id %s LIMIT $%d", order, order, idx)
	args = append(args, f.Limit)

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AuditLogEntry{}
	for rows.Next() {
		var e AuditLogEntry
		var orgID, orgName *string
		var details []byte
		if err := rows.Scan(&e.ID, &orgID, &orgName, &e.Actor, &e.Action, &e.TargetType, &e.TargetID, &details, &e.CreatedAt); err != nil {
			return nil, err
		}
		if orgID != nil {
			e.OrgID = *orgID
		}
		if orgName != nil {
			e.OrgName = *orgName
		}
		if len(details) == 0 {
			e.Details = json.RawMessage(`{}`)
		} else {
			e.Details = json.RawMessage(details)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
