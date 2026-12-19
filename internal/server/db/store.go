package db

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/ivan/rmm/pkg/versionutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schemaSQL string

type Store struct {
	pool *pgxpool.Pool
}

type Organization struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Slug          string    `json:"slug"`
	Description   string    `json:"description"`
	ContactEmail  string    `json:"contact_email"`
	AgentCount    int       `json:"agent_count"`
	OrgGroupCount int       `json:"org_group_count"`
	TokenCount    int       `json:"token_count"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type GroupBadge struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Color string `json:"color"`
}

type OrgGroupBadge struct {
	ID    string `json:"id"`
	OrgID string `json:"org_id"`
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Color string `json:"color"`
}

type EnrollmentToken struct {
	ID                 string     `json:"id"`
	OrgID              string     `json:"org_id"`
	OrgName            string     `json:"org_name,omitempty"`
	Label              string     `json:"label"`
	Token              string     `json:"token"`
	MaxUses            int        `json:"max_uses"`
	UsedCount          int        `json:"used_count"`
	DefaultGroupIDs    []string   `json:"default_group_ids"`
	DefaultOrgGroupIDs []string   `json:"default_org_group_ids"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	Revoked            bool       `json:"revoked"`
	CreatedAt          time.Time  `json:"created_at"`
}

type Agent struct {
	ID              string          `json:"id"`
	OrgID           string          `json:"org_id"`
	OrgName         string          `json:"org_name"`
	Groups          []GroupBadge    `json:"groups"`
	OrgGroups       []OrgGroupBadge `json:"org_groups"`
	Hostname        string          `json:"hostname"`
	OS              string          `json:"os"`
	Arch            string          `json:"arch"`
	OSVersion       string          `json:"os_version"`
	AgentVersion    string          `json:"agent_version"`
	CPUCount        int             `json:"cpu_count"`
	TotalRAMMB      uint64          `json:"total_ram_mb"`
	ActiveUser      string          `json:"active_user"`
	RustDeskID      string          `json:"rustdesk_id"`
	CertFingerprint string          `json:"cert_fingerprint"`
	Online          bool            `json:"online"`
	EnrolledAt      time.Time       `json:"enrolled_at"`
	LastSeenAt      time.Time       `json:"last_seen_at"`
}

func (a *Agent) GroupSlugsCSV() string {
	if a == nil || len(a.Groups) == 0 {
		return ""
	}
	parts := make([]string, 0, len(a.Groups))
	for _, g := range a.Groups {
		if g.Slug != "" {
			parts = append(parts, g.Slug)
		}
	}
	return strings.Join(parts, ",")
}

func (a *Agent) OrgGroupSlugsCSV() string {
	if a == nil || len(a.OrgGroups) == 0 {
		return ""
	}
	parts := make([]string, 0, len(a.OrgGroups))
	for _, g := range a.OrgGroups {
		if g.Slug != "" {
			parts = append(parts, g.Slug)
		}
	}
	return strings.Join(parts, ",")
}

type Script struct {
	ID             string    `json:"id"`
	OrgID          string    `json:"org_id,omitempty"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Shell          string    `json:"shell"`
	RunAs          string    `json:"run_as"`
	Body           string    `json:"body"`
	TimeoutSeconds int       `json:"timeout_seconds"`
	Version        int       `json:"version"`
	SignatureHex   string    `json:"signature_hex"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type CustomTemplate struct {
	Slug      string    `json:"slug"`
	OrgID     string    `json:"org_id,omitempty"`
	YAML      string    `json:"yaml"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Package struct {
	ID                    string                  `json:"id"`
	OrgID                 string                  `json:"org_id,omitempty"`
	TemplateSlug          string                  `json:"template_slug,omitempty"`
	Name                  string                  `json:"name"`
	Version               string                  `json:"version"`
	VersionMode           string                  `json:"version_mode"` // "latest" | "pinned"
	PinnedVersion         string                  `json:"pinned_version,omitempty"`
	SourceURL             string                  `json:"source_url,omitempty"`
	UpstreamLatestVersion string                  `json:"upstream_latest_version,omitempty"`
	UpstreamCheckedAt     *time.Time              `json:"upstream_checked_at,omitempty"`
	UpdateAvailable       bool                    `json:"update_available"`
	InstallerType         string                  `json:"installer_type"`
	S3Key                 string                  `json:"s3_key"`
	Filename              string                  `json:"filename"`
	SizeBytes             int64                   `json:"size_bytes"`
	SHA256                string                  `json:"sha256"`
	SilentArgs            []string                `json:"silent_args"`
	Parameters            []protocol.PackageParam `json:"parameters"`
	WingetID              string                  `json:"winget_id"`
	SuccessExitCodes      []int                   `json:"success_exit_codes"`
	DetectionRule         *protocol.DetectionRule `json:"detection_rule,omitempty"`
	TimeoutSeconds        int                     `json:"timeout_seconds"`
	CreatedAt             time.Time               `json:"created_at"`
	UpdatedAt             time.Time               `json:"updated_at"`
}

func computePackageUpdateAvailable(p *Package) {
	if p == nil {
		return
	}
	if p.VersionMode != "pinned" {
		p.VersionMode = "latest"
	}
	latest := strings.TrimSpace(p.UpstreamLatestVersion)
	cur := strings.TrimSpace(p.Version)
	if latest == "" || strings.EqualFold(latest, "latest") {
		p.UpdateAvailable = false
		return
	}
	if cur == "" || strings.EqualFold(cur, "latest") {
		p.UpdateAvailable = true
		return
	}
	p.UpdateAvailable = versionutil.Compare(latest, cur) > 0
}

type Job struct {
	ID               string          `json:"id"`
	OrgID            string          `json:"org_id"`
	AgentID          string          `json:"agent_id"`
	DeploymentID     string          `json:"deployment_id,omitempty"`
	WUDeploymentID   string          `json:"wu_deployment_id,omitempty"`
	RegDeploymentID  string          `json:"reg_deployment_id,omitempty"`
	AgentHostname    string          `json:"agent_hostname,omitempty"`
	Kind             string          `json:"kind"`
	Summary          string          `json:"summary"`
	Status           string          `json:"status"`
	Payload          json.RawMessage `json:"payload"`
	ExitCode         *int            `json:"exit_code,omitempty"`
	RebootRequired   bool            `json:"reboot_required"`
	AlreadyInstalled bool            `json:"already_installed"`
	Stdout           string          `json:"stdout"`
	Stderr           string          `json:"stderr"`
	ErrorMessage     string          `json:"error_message,omitempty"`
	FailureLogS3Key  string          `json:"failure_log_s3_key,omitempty"`
	DurationMs       int64           `json:"duration_ms"`
	CreatedAt        time.Time       `json:"created_at"`
	StartedAt        *time.Time      `json:"started_at,omitempty"`
	CompletedAt      *time.Time      `json:"completed_at,omitempty"`
	ExpiresAt        *time.Time      `json:"expires_at,omitempty"`
}

func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		return nil, fmt.Errorf("migrate schema: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

// resolveOptionalOrgID returns nil for empty/non-existent org IDs so shared MSP catalog
// entities and audit logs degrade cleanly to NULL (MSP-global) when no valid org applies.
func (s *Store) resolveOptionalOrgID(ctx context.Context, orgID string) *string {
	trimmed := strings.TrimSpace(orgID)
	if trimmed == "" {
		return nil
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id = $1)`, trimmed).Scan(&exists); err != nil || !exists {
		return nil
	}
	return &trimmed
}

func (s *Store) LoadOrCreatePKI(ctx context.Context, sanHosts []string) (*pki.Bundle, error) {
	var caCert, caKey, srvCert, srvKey, privHex, pubHex string
	err := s.pool.QueryRow(ctx, `
		SELECT ca_cert_pem, ca_key_pem, server_cert_pem, server_key_pem, script_priv_hex, script_pub_hex
		FROM system_pki WHERE id = 1
	`).Scan(&caCert, &caKey, &srvCert, &srvKey, &privHex, &pubHex)

	if err == nil {
		b, parseErr := pki.ParseBundle([]byte(caCert), []byte(caKey), []byte(srvCert), []byte(srvKey), privHex, sanHosts)
		if parseErr != nil {
			return nil, parseErr
		}
		if string(b.ServerCertPEM) != srvCert {
			_, _ = s.pool.Exec(ctx, `
				UPDATE system_pki SET server_cert_pem = $1, server_key_pem = $2, updated_at = NOW() WHERE id = 1
			`, string(b.ServerCertPEM), string(b.ServerKeyPEM))
		}
		return b, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	b, err := pki.GenerateBundle(sanHosts)
	if err != nil {
		return nil, err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO system_pki (id, ca_cert_pem, ca_key_pem, server_cert_pem, server_key_pem, script_priv_hex, script_pub_hex)
		VALUES (1, $1, $2, $3, $4, $5, $6)
	`, string(b.CACertPEM), string(b.CAKeyPEM), string(b.ServerCertPEM), string(b.ServerKeyPEM), b.ScriptPrivKeyHex(), b.ScriptPubKeyHex)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (s *Store) EnsureDefaultOrgAndToken(ctx context.Context) (*Organization, *EnrollmentToken, error) {
	var org Organization
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, name, slug, description, contact_email, created_at, updated_at
		FROM organizations ORDER BY created_at ASC LIMIT 1
	`).Scan(&org.ID, &org.Name, &org.Slug, &org.Description, &org.ContactEmail, &org.CreatedAt, &org.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		org.ID = uuid.NewString()
		org.Name = "Default MSP Org"
		org.Slug = "default-msp-org"
		org.Description = "Primary default business organization"
		err = s.pool.QueryRow(ctx, `
			INSERT INTO organizations (id, name, slug, description)
			VALUES ($1, $2, $3, $4)
			RETURNING created_at, updated_at
		`, org.ID, org.Name, org.Slug, org.Description).Scan(&org.CreatedAt, &org.UpdatedAt)
		if err != nil {
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	}

	var tok EnrollmentToken
	err = s.pool.QueryRow(ctx, `
		SELECT id::text, org_id::text, label, token, max_uses, used_count, expires_at, revoked, created_at
		FROM enrollment_tokens WHERE org_id = $1 AND NOT revoked ORDER BY created_at ASC LIMIT 1
	`, org.ID).Scan(&tok.ID, &tok.OrgID, &tok.Label, &tok.Token, &tok.MaxUses, &tok.UsedCount,
		&tok.ExpiresAt, &tok.Revoked, &tok.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		created, err := s.CreateEnrollmentToken(ctx, org.ID, "Default Bootstrap Token", 0, nil)
		return &org, created, err
	} else if err != nil {
		return nil, nil, err
	}
	tok.OrgName = org.Name
	list := []EnrollmentToken{tok}
	if err := s.hydrateTokenMemberships(ctx, list); err != nil {
		return nil, nil, err
	}
	return &org, &list[0], nil
}

func (s *Store) hydrateTokenMemberships(ctx context.Context, tokens []EnrollmentToken) error {
	if len(tokens) == 0 {
		return nil
	}
	idxByID := make(map[string]int, len(tokens))
	ids := make([]string, len(tokens))
	for i := range tokens {
		tokens[i].DefaultGroupIDs = []string{}
		tokens[i].DefaultOrgGroupIDs = []string{}
		idxByID[tokens[i].ID] = i
		ids[i] = tokens[i].ID
	}

	gRows, err := s.pool.Query(ctx, `
		SELECT etg.token_id::text, etg.group_id::text
		FROM enrollment_token_groups etg
		JOIN computer_groups g ON g.id = etg.group_id
		WHERE etg.token_id = ANY($1::uuid[])
		ORDER BY g.name ASC
	`, ids)
	if err != nil {
		return err
	}
	for gRows.Next() {
		var tid, gid string
		if err := gRows.Scan(&tid, &gid); err != nil {
			gRows.Close()
			return err
		}
		if idx, ok := idxByID[tid]; ok {
			tokens[idx].DefaultGroupIDs = append(tokens[idx].DefaultGroupIDs, gid)
		}
	}
	gRows.Close()
	if err := gRows.Err(); err != nil {
		return err
	}

	ogRows, err := s.pool.Query(ctx, `
		SELECT etog.token_id::text, etog.org_group_id::text
		FROM enrollment_token_org_groups etog
		JOIN org_groups og ON og.id = etog.org_group_id AND og.org_id = etog.org_id
		WHERE etog.token_id = ANY($1::uuid[])
		ORDER BY og.name ASC
	`, ids)
	if err != nil {
		return err
	}
	for ogRows.Next() {
		var tid, ogid string
		if err := ogRows.Scan(&tid, &ogid); err != nil {
			ogRows.Close()
			return err
		}
		if idx, ok := idxByID[tid]; ok {
			tokens[idx].DefaultOrgGroupIDs = append(tokens[idx].DefaultOrgGroupIDs, ogid)
		}
	}
	ogRows.Close()
	return ogRows.Err()
}

func (s *Store) CreateEnrollmentToken(ctx context.Context, orgID, label string, maxUses int, expiresAt *time.Time) (*EnrollmentToken, error) {
	return s.CreateEnrollmentTokenWithGroups(ctx, orgID, label, maxUses, expiresAt, nil, nil)
}

func (s *Store) CreateEnrollmentTokenWithGroups(
	ctx context.Context,
	orgID string,
	label string,
	maxUses int,
	expiresAt *time.Time,
	defaultGroupIDs []string,
	defaultOrgGroupIDs []string,
) (*EnrollmentToken, error) {
	org, err := s.GetOrganization(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("organization not found: %w", err)
	}

	cleanGroups := dedupeTrimmedStrings(defaultGroupIDs)
	cleanOrgGroups := dedupeTrimmedStrings(defaultOrgGroupIDs)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if len(cleanGroups) > 0 {
		var matched int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM computer_groups WHERE id = ANY($1::uuid[])`, cleanGroups).Scan(&matched); err != nil || matched != len(cleanGroups) {
			return nil, fmt.Errorf("one or more default_group_ids do not exist")
		}
	}
	if len(cleanOrgGroups) > 0 {
		var matched int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM org_groups WHERE id = ANY($1::uuid[]) AND org_id = $2`, cleanOrgGroups, orgID).Scan(&matched); err != nil || matched != len(cleanOrgGroups) {
			return nil, fmt.Errorf("one or more default_org_group_ids do not belong to organization %q", org.Name)
		}
	}

	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}

	t := &EnrollmentToken{
		ID:                 uuid.NewString(),
		OrgID:              orgID,
		OrgName:            org.Name,
		Label:              label,
		Token:              "rmm_tok_" + hex.EncodeToString(raw),
		MaxUses:            maxUses,
		DefaultGroupIDs:    cleanGroups,
		DefaultOrgGroupIDs: cleanOrgGroups,
		ExpiresAt:          expiresAt,
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO enrollment_tokens (id, org_id, label, token, max_uses, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at
	`, t.ID, t.OrgID, t.Label, t.Token, t.MaxUses, t.ExpiresAt).Scan(&t.CreatedAt)
	if err != nil {
		return nil, err
	}

	for _, gid := range cleanGroups {
		if _, err := tx.Exec(ctx, `
			INSERT INTO enrollment_token_groups (token_id, group_id)
			VALUES ($1, $2) ON CONFLICT DO NOTHING
		`, t.ID, gid); err != nil {
			return nil, err
		}
	}
	for _, ogid := range cleanOrgGroups {
		if _, err := tx.Exec(ctx, `
			INSERT INTO enrollment_token_org_groups (token_id, org_id, org_group_id)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING
		`, t.ID, t.OrgID, ogid); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *Store) RevokeEnrollmentToken(ctx context.Context, tokenID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE enrollment_tokens SET revoked = TRUE WHERE id = $1`, tokenID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) ListEnrollmentTokens(ctx context.Context) ([]EnrollmentToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id::text, t.org_id::text, COALESCE(o.name, ''), t.label, t.token, t.max_uses, t.used_count,
		       t.expires_at, t.revoked, t.created_at
		FROM enrollment_tokens t
		LEFT JOIN organizations o ON o.id = t.org_id
		ORDER BY t.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EnrollmentToken{}
	for rows.Next() {
		var t EnrollmentToken
		if err := rows.Scan(&t.ID, &t.OrgID, &t.OrgName, &t.Label, &t.Token, &t.MaxUses, &t.UsedCount,
			&t.ExpiresAt, &t.Revoked, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.DefaultGroupIDs = []string{}
		t.DefaultOrgGroupIDs = []string{}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.hydrateTokenMemberships(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) ConsumeEnrollmentTokenAndRegisterAgent(
	ctx context.Context,
	tokenStr string,
	agentID string,
	req protocol.EnrollRequest,
	certFingerprint string,
) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tokID, orgID string
	var maxUses, usedCount int
	var expiresAt *time.Time
	var revoked bool
	err = tx.QueryRow(ctx, `
		SELECT id::text, org_id::text, max_uses, used_count, expires_at, revoked
		FROM enrollment_tokens WHERE token = $1 FOR UPDATE
	`, tokenStr).Scan(&tokID, &orgID, &maxUses, &usedCount, &expiresAt, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errors.New("invalid enrollment token")
	}
	if err != nil {
		return "", err
	}
	if revoked {
		return "", errors.New("enrollment token is revoked")
	}
	if expiresAt != nil && time.Now().After(*expiresAt) {
		return "", errors.New("enrollment token expired")
	}
	if maxUses > 0 && usedCount >= maxUses {
		return "", errors.New("enrollment token max uses reached")
	}

	_, err = tx.Exec(ctx, `UPDATE enrollment_tokens SET used_count = used_count + 1 WHERE id = $1`, tokID)
	if err != nil {
		return "", err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO agents (id, org_id, hostname, os, arch, os_version, agent_version, rustdesk_id, cert_fingerprint)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, agentID, orgID, req.Hostname, req.OS, req.Arch, req.OSVersion, req.AgentVer, req.RustDeskID, certFingerprint)
	if err != nil {
		return "", err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO agent_group_memberships (agent_id, group_id)
		SELECT $1, etg.group_id
		FROM enrollment_token_groups etg
		WHERE etg.token_id = $2
		ON CONFLICT DO NOTHING
	`, agentID, tokID)
	if err != nil {
		return "", err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO agent_org_group_memberships (agent_id, org_id, org_group_id)
		SELECT $1, etog.org_id, etog.org_group_id
		FROM enrollment_token_org_groups etog
		WHERE etog.token_id = $2 AND etog.org_id = $3
		ON CONFLICT DO NOTHING
	`, agentID, tokID, orgID)
	if err != nil {
		return "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return orgID, nil
}

func (s *Store) UpdateAgentHello(ctx context.Context, agentID string, h protocol.HelloPayload) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET hostname = $2, os = $3, arch = $4, os_version = $5, agent_version = $6,
		    cpu_count = $7, total_ram_mb = $8, active_user = $9,
		    rustdesk_id = CASE WHEN $10 <> '' THEN $10 ELSE rustdesk_id END,
		    last_seen_at = NOW()
		WHERE id = $1
	`, agentID, h.Hostname, h.OS, h.Arch, h.OSVersion, h.AgentVersion, h.CPUCount, int64(h.TotalRAMMB), h.ActiveUser, h.RustDeskID)
	return err
}

func (s *Store) TouchAgentHeartbeat(ctx context.Context, agentID string, hb protocol.HeartbeatPayload) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET active_user = $2,
		    rustdesk_id = CASE WHEN $3 <> '' THEN $3 ELSE rustdesk_id END,
		    last_seen_at = NOW()
		WHERE id = $1
	`, agentID, hb.ActiveUser, hb.RustDeskID)
	return err
}

func (s *Store) GetAgent(ctx context.Context, agentID string) (*Agent, error) {
	var a Agent
	var ram int64
	err := s.pool.QueryRow(ctx, `
		SELECT a.id::text, a.org_id::text, COALESCE(o.name, ''), a.hostname, a.os, a.arch, a.os_version, a.agent_version,
		       a.cpu_count, a.total_ram_mb, a.active_user, a.rustdesk_id, a.cert_fingerprint, a.enrolled_at, a.last_seen_at
		FROM agents a
		LEFT JOIN organizations o ON o.id = a.org_id
		WHERE a.id = $1
	`, agentID).Scan(&a.ID, &a.OrgID, &a.OrgName, &a.Hostname, &a.OS, &a.Arch, &a.OSVersion, &a.AgentVersion,
		&a.CPUCount, &ram, &a.ActiveUser, &a.RustDeskID, &a.CertFingerprint, &a.EnrolledAt, &a.LastSeenAt)
	if err != nil {
		return nil, err
	}
	a.TotalRAMMB = uint64(ram)
	list := []Agent{a}
	if err := s.hydrateAgentMemberships(ctx, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

// GetAgentByRustDeskID looks up the most recently seen enrolled agent matching a RustDesk Peer ID.
func (s *Store) GetAgentByRustDeskID(ctx context.Context, rustdeskID string) (*Agent, error) {
	rustdeskID = strings.TrimSpace(rustdeskID)
	if rustdeskID == "" {
		return nil, pgx.ErrNoRows
	}
	var a Agent
	var ram int64
	err := s.pool.QueryRow(ctx, `
		SELECT a.id::text, a.org_id::text, COALESCE(o.name, ''), a.hostname, a.os, a.arch, a.os_version, a.agent_version,
		       a.cpu_count, a.total_ram_mb, a.active_user, a.rustdesk_id, a.cert_fingerprint, a.enrolled_at, a.last_seen_at
		FROM agents a
		LEFT JOIN organizations o ON o.id = a.org_id
		WHERE a.rustdesk_id = $1
		ORDER BY a.last_seen_at DESC
		LIMIT 1
	`, rustdeskID).Scan(&a.ID, &a.OrgID, &a.OrgName, &a.Hostname, &a.OS, &a.Arch, &a.OSVersion, &a.AgentVersion,
		&a.CPUCount, &ram, &a.ActiveUser, &a.RustDeskID, &a.CertFingerprint, &a.EnrolledAt, &a.LastSeenAt)
	if err != nil {
		return nil, err
	}
	a.TotalRAMMB = uint64(ram)
	list := []Agent{a}
	if err := s.hydrateAgentMemberships(ctx, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) ListAgents(ctx context.Context) ([]Agent, error) {
	return s.ListAgentsFiltered(ctx, AgentFilter{})
}

func (s *Store) CreateScript(ctx context.Context, sc *Script) error {
	sc.ID = uuid.NewString()
	sc.Version = 1
	orgPtr := s.resolveOptionalOrgID(ctx, sc.OrgID)
	if orgPtr == nil {
		sc.OrgID = ""
	} else {
		sc.OrgID = *orgPtr
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO scripts (id, org_id, name, description, shell, run_as, body, timeout_seconds, version, signature_hex)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING created_at, updated_at
	`, sc.ID, orgPtr, sc.Name, sc.Description, sc.Shell, sc.RunAs, sc.Body, sc.TimeoutSeconds, sc.Version, sc.SignatureHex).
		Scan(&sc.CreatedAt, &sc.UpdatedAt)
}

func (s *Store) GetScript(ctx context.Context, id string) (*Script, error) {
	var sc Script
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, COALESCE(org_id::text, ''), name, description, shell, run_as, body, timeout_seconds, version, signature_hex, created_at, updated_at
		FROM scripts WHERE id = $1
	`, id).Scan(&sc.ID, &sc.OrgID, &sc.Name, &sc.Description, &sc.Shell, &sc.RunAs, &sc.Body, &sc.TimeoutSeconds, &sc.Version, &sc.SignatureHex, &sc.CreatedAt, &sc.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &sc, nil
}

func (s *Store) ListScripts(ctx context.Context, query string) ([]Script, error) {
	sqlStr := `
		SELECT id::text, COALESCE(org_id::text, ''), name, description, shell, run_as, body, timeout_seconds, version, signature_hex, created_at, updated_at
		FROM scripts
		WHERE ($1 = '' OR name ILIKE '%' || $1 || '%' OR body ILIKE '%' || $1 || '%')
		ORDER BY updated_at DESC
	`
	rows, err := s.pool.Query(ctx, sqlStr, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Script
	for rows.Next() {
		var sc Script
		if err := rows.Scan(&sc.ID, &sc.OrgID, &sc.Name, &sc.Description, &sc.Shell, &sc.RunAs, &sc.Body, &sc.TimeoutSeconds, &sc.Version, &sc.SignatureHex, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// Custom YAML Deployment Templates (plain text persisted in PostgreSQL)

func (s *Store) ListCustomTemplates(ctx context.Context) ([]CustomTemplate, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, COALESCE(org_id::text, ''), yaml_source, created_at, updated_at
		FROM deployment_templates
		ORDER BY slug ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustomTemplate
	for rows.Next() {
		var ct CustomTemplate
		if err := rows.Scan(&ct.Slug, &ct.OrgID, &ct.YAML, &ct.CreatedAt, &ct.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, ct)
	}
	return out, rows.Err()
}

func (s *Store) UpsertCustomTemplate(ctx context.Context, orgID, slug, yamlSource string) (*CustomTemplate, error) {
	var ct CustomTemplate
	orgPtr := s.resolveOptionalOrgID(ctx, orgID)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO deployment_templates (slug, org_id, yaml_source)
		VALUES ($1, $2, $3)
		ON CONFLICT (slug) DO UPDATE
		SET yaml_source = EXCLUDED.yaml_source, updated_at = NOW()
		RETURNING slug, COALESCE(org_id::text, ''), yaml_source, created_at, updated_at
	`, slug, orgPtr, yamlSource).Scan(&ct.Slug, &ct.OrgID, &ct.YAML, &ct.CreatedAt, &ct.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &ct, nil
}

func (s *Store) DeleteCustomTemplate(ctx context.Context, slug string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM deployment_templates WHERE slug = $1`, slug)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// Packages (metadata, upstream/pinning state & parameter schema in PostgreSQL, binary in SeaweedFS)

const selectPackageCols = `
	id::text, COALESCE(org_id::text, ''), template_slug, name, version,
	version_mode, pinned_version, source_url, upstream_latest_version, upstream_checked_at,
	installer_type, s3_key, filename, size_bytes, sha256,
	silent_args, parameters, winget_id, success_exit_codes, detection_rule, timeout_seconds,
	created_at, updated_at
`

func scanPackage(row pgx.Row) (*Package, error) {
	var p Package
	var argsJSON, paramsJSON, codesJSON, detJSON []byte
	err := row.Scan(
		&p.ID, &p.OrgID, &p.TemplateSlug, &p.Name, &p.Version,
		&p.VersionMode, &p.PinnedVersion, &p.SourceURL, &p.UpstreamLatestVersion, &p.UpstreamCheckedAt,
		&p.InstallerType, &p.S3Key, &p.Filename, &p.SizeBytes, &p.SHA256,
		&argsJSON, &paramsJSON, &p.WingetID, &codesJSON, &detJSON, &p.TimeoutSeconds,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(argsJSON, &p.SilentArgs)
	_ = json.Unmarshal(paramsJSON, &p.Parameters)
	_ = json.Unmarshal(codesJSON, &p.SuccessExitCodes)
	if len(detJSON) > 0 && string(detJSON) != "null" {
		var dr protocol.DetectionRule
		if json.Unmarshal(detJSON, &dr) == nil {
			p.DetectionRule = &dr
		}
	}
	computePackageUpdateAvailable(&p)
	return &p, nil
}

func (s *Store) CreatePackage(ctx context.Context, p *Package) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.VersionMode != "pinned" {
		p.VersionMode = "latest"
		p.PinnedVersion = ""
	}
	if p.SilentArgs == nil {
		p.SilentArgs = []string{}
	}
	if p.Parameters == nil {
		p.Parameters = []protocol.PackageParam{}
	}
	if p.SuccessExitCodes == nil {
		p.SuccessExitCodes = []int{}
	}
	orgPtr := s.resolveOptionalOrgID(ctx, p.OrgID)
	if orgPtr == nil {
		p.OrgID = ""
	} else {
		p.OrgID = *orgPtr
	}
	argsJSON, _ := json.Marshal(p.SilentArgs)
	paramsJSON, _ := json.Marshal(p.Parameters)
	codesJSON, _ := json.Marshal(p.SuccessExitCodes)
	var detJSON []byte
	if p.DetectionRule != nil {
		detJSON, _ = json.Marshal(p.DetectionRule)
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO packages (
			id, org_id, template_slug, name, version, version_mode, pinned_version, source_url,
			upstream_latest_version, upstream_checked_at, installer_type, s3_key, filename, size_bytes, sha256,
			silent_args, parameters, winget_id, success_exit_codes, detection_rule, timeout_seconds
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
		RETURNING created_at, updated_at
	`, p.ID, orgPtr, p.TemplateSlug, p.Name, p.Version, p.VersionMode, p.PinnedVersion, p.SourceURL,
		p.UpstreamLatestVersion, p.UpstreamCheckedAt, p.InstallerType, p.S3Key, p.Filename, p.SizeBytes, p.SHA256,
		argsJSON, paramsJSON, p.WingetID, codesJSON, detJSON, p.TimeoutSeconds).Scan(&p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return err
	}
	computePackageUpdateAvailable(p)
	return nil
}

func (s *Store) UpdatePackageDefaults(ctx context.Context, id string, defaults map[string]string) (*Package, error) {
	pkg, err := s.GetPackage(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range pkg.Parameters {
		if val, ok := defaults[pkg.Parameters[i].Key]; ok {
			pkg.Parameters[i].Default = val
		}
	}
	paramsJSON, _ := json.Marshal(pkg.Parameters)
	_, err = s.pool.Exec(ctx, `UPDATE packages SET parameters = $2, updated_at = NOW() WHERE id = $1`, id, paramsJSON)
	if err != nil {
		return nil, err
	}
	return s.GetPackage(ctx, id)
}

func (s *Store) UpdatePackageUpstreamStatus(ctx context.Context, id, latestVer string) (*Package, error) {
	_, err := s.pool.Exec(ctx, `
		UPDATE packages
		SET upstream_latest_version = $2,
		    upstream_checked_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1
	`, id, strings.TrimSpace(latestVer))
	if err != nil {
		return nil, err
	}
	return s.GetPackage(ctx, id)
}

func (s *Store) UpdatePackageRelease(ctx context.Context, p *Package) (*Package, error) {
	if p.VersionMode != "pinned" {
		p.VersionMode = "latest"
		p.PinnedVersion = ""
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE packages
		SET version = $2,
		    version_mode = $3,
		    pinned_version = $4,
		    source_url = $5,
		    upstream_latest_version = CASE WHEN $6 <> '' THEN $6 ELSE upstream_latest_version END,
		    upstream_checked_at = COALESCE($7, upstream_checked_at),
		    s3_key = $8,
		    filename = $9,
		    size_bytes = $10,
		    sha256 = $11,
		    updated_at = NOW()
		WHERE id = $1
	`, p.ID, p.Version, p.VersionMode, p.PinnedVersion, p.SourceURL,
		p.UpstreamLatestVersion, p.UpstreamCheckedAt, p.S3Key, p.Filename, p.SizeBytes, p.SHA256)
	if err != nil {
		return nil, err
	}
	return s.GetPackage(ctx, p.ID)
}

func (s *Store) GetPackage(ctx context.Context, id string) (*Package, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+selectPackageCols+` FROM packages WHERE id = $1`, id)
	return scanPackage(row)
}

func (s *Store) ListPackages(ctx context.Context) ([]Package, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+selectPackageCols+` FROM packages ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Package
	for rows.Next() {
		p, err := scanPackage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// Jobs

func (s *Store) CreateJob(ctx context.Context, j *Job) error {
	if j.ID == "" {
		j.ID = uuid.NewString()
	}
	var depPtr, wuDepPtr, regDepPtr *string
	if j.DeploymentID != "" {
		depPtr = &j.DeploymentID
	}
	if j.WUDeploymentID != "" {
		wuDepPtr = &j.WUDeploymentID
	}
	if j.RegDeploymentID != "" {
		regDepPtr = &j.RegDeploymentID
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO jobs (id, org_id, agent_id, deployment_id, wu_deployment_id, reg_deployment_id, kind, summary, status, payload, failure_log_s3_key, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'queued', $9, $10, $11)
		RETURNING created_at
	`, j.ID, j.OrgID, j.AgentID, depPtr, wuDepPtr, regDepPtr, j.Kind, j.Summary, j.Payload, j.FailureLogS3Key, j.ExpiresAt).Scan(&j.CreatedAt)
}

func (s *Store) MarkJobRunning(ctx context.Context, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE jobs SET status = 'running', started_at = COALESCE(started_at, NOW())
		WHERE id = $1 AND status = 'queued'
	`, jobID)
	return err
}

func (s *Store) CompleteJob(ctx context.Context, res protocol.JobResultPayload, stdout, stderr, failureS3Key string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE jobs
		SET status = $2,
		    exit_code = $3,
		    reboot_required = $4,
		    already_installed = $5,
		    stdout = $6,
		    stderr = $7,
		    error_message = $8,
		    failure_log_s3_key = CASE WHEN $9 <> '' THEN $9 ELSE failure_log_s3_key END,
		    duration_ms = $10,
		    completed_at = NOW()
		WHERE id = $1
	`, res.JobID, res.Status, res.ExitCode, res.RebootRequired, res.AlreadyInstalled,
		stdout, stderr, res.ErrorMessage, failureS3Key, res.DurationMs)
	return err
}

func (s *Store) GetJob(ctx context.Context, id string) (*Job, error) {
	var j Job
	err := s.pool.QueryRow(ctx, `
		SELECT j.id::text, j.org_id::text, j.agent_id::text, COALESCE(j.deployment_id::text, ''), COALESCE(j.wu_deployment_id::text, ''), COALESCE(j.reg_deployment_id::text, ''), COALESCE(a.hostname, ''),
		       j.kind, j.summary, j.status, j.payload, j.exit_code, j.reboot_required, j.already_installed,
		       j.stdout, j.stderr, j.error_message, j.failure_log_s3_key, j.duration_ms,
		       j.created_at, j.started_at, j.completed_at, j.expires_at
		FROM jobs j
		LEFT JOIN agents a ON a.id = j.agent_id
		WHERE j.id = $1
	`, id).Scan(&j.ID, &j.OrgID, &j.AgentID, &j.DeploymentID, &j.WUDeploymentID, &j.RegDeploymentID, &j.AgentHostname, &j.Kind, &j.Summary, &j.Status, &j.Payload,
		&j.ExitCode, &j.RebootRequired, &j.AlreadyInstalled, &j.Stdout, &j.Stderr, &j.ErrorMessage,
		&j.FailureLogS3Key, &j.DurationMs, &j.CreatedAt, &j.StartedAt, &j.CompletedAt, &j.ExpiresAt)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (s *Store) ListJobs(ctx context.Context, agentID string, limit int) ([]Job, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		rows pgx.Rows
		err  error
	)
	if strings.TrimSpace(agentID) == "" {
		rows, err = s.pool.Query(ctx, `
			SELECT j.id::text, j.org_id::text, j.agent_id::text, COALESCE(j.deployment_id::text, ''), COALESCE(j.wu_deployment_id::text, ''), COALESCE(j.reg_deployment_id::text, ''), COALESCE(a.hostname, ''),
			       j.kind, j.summary, j.status, j.payload, j.exit_code, j.reboot_required, j.already_installed,
			       j.stdout, j.stderr, j.error_message, j.failure_log_s3_key, j.duration_ms,
			       j.created_at, j.started_at, j.completed_at, j.expires_at
			FROM jobs j
			LEFT JOIN agents a ON a.id = j.agent_id
			ORDER BY j.created_at DESC
			LIMIT $1
		`, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT j.id::text, j.org_id::text, j.agent_id::text, COALESCE(j.deployment_id::text, ''), COALESCE(j.wu_deployment_id::text, ''), COALESCE(j.reg_deployment_id::text, ''), COALESCE(a.hostname, ''),
			       j.kind, j.summary, j.status, j.payload, j.exit_code, j.reboot_required, j.already_installed,
			       j.stdout, j.stderr, j.error_message, j.failure_log_s3_key, j.duration_ms,
			       j.created_at, j.started_at, j.completed_at, j.expires_at
			FROM jobs j
			LEFT JOIN agents a ON a.id = j.agent_id
			WHERE j.agent_id = $1::uuid
			ORDER BY j.created_at DESC
			LIMIT $2
		`, strings.TrimSpace(agentID), limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.OrgID, &j.AgentID, &j.DeploymentID, &j.WUDeploymentID, &j.RegDeploymentID, &j.AgentHostname, &j.Kind, &j.Summary, &j.Status, &j.Payload,
			&j.ExitCode, &j.RebootRequired, &j.AlreadyInstalled, &j.Stdout, &j.Stderr, &j.ErrorMessage,
			&j.FailureLogS3Key, &j.DurationMs, &j.CreatedAt, &j.StartedAt, &j.CompletedAt, &j.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) ListQueuedJobsForAgent(ctx context.Context, agentID string) ([]Job, error) {
	_, _ = s.pool.Exec(ctx, `
		UPDATE jobs SET status = 'failed', error_message = 'job expired while endpoint was offline', completed_at = NOW()
		WHERE agent_id = $1 AND status = 'queued' AND deployment_id IS NULL AND wu_deployment_id IS NULL AND reg_deployment_id IS NULL AND expires_at IS NOT NULL AND expires_at < NOW()
	`, agentID)

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, org_id::text, agent_id::text, '', '', '', '', kind, summary, status, payload, exit_code,
		       reboot_required, already_installed, stdout, stderr, error_message, failure_log_s3_key,
		       duration_ms, created_at, started_at, completed_at, expires_at
		FROM jobs
		WHERE agent_id = $1 AND status = 'queued' AND deployment_id IS NULL AND wu_deployment_id IS NULL AND reg_deployment_id IS NULL
		ORDER BY created_at ASC
	`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.OrgID, &j.AgentID, &j.DeploymentID, &j.WUDeploymentID, &j.RegDeploymentID, &j.AgentHostname, &j.Kind, &j.Summary, &j.Status, &j.Payload,
			&j.ExitCode, &j.RebootRequired, &j.AlreadyInstalled, &j.Stdout, &j.Stderr, &j.ErrorMessage,
			&j.FailureLogS3Key, &j.DurationMs, &j.CreatedAt, &j.StartedAt, &j.CompletedAt, &j.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) WriteAudit(ctx context.Context, orgID, actor, action, targetType, targetID string, details any) {
	b, _ := json.Marshal(details)
	orgPtr := s.resolveOptionalOrgID(ctx, orgID)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (id, org_id, actor, action, target_type, target_id, details)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, uuid.NewString(), orgPtr, actor, action, targetType, targetID, b)
}
