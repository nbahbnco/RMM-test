package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/server/localusers"
	"github.com/jackc/pgx/v5"
)

// LocalUserSnapshot stores the latest enumerated Windows local users & local groups for an endpoint.
type LocalUserSnapshot struct {
	AgentID       string                        `json:"agent_id"`
	OrgID         string                        `json:"org_id"`
	Hostname      string                        `json:"hostname,omitempty"`
	OrgName       string                        `json:"org_name,omitempty"`
	Online        bool                          `json:"online,omitempty"`
	ComputerName  string                        `json:"computer_name"`
	DomainJoined  bool                          `json:"domain_joined"`
	Users         []localusers.LocalUserRecord  `json:"users"`
	Groups        []localusers.LocalGroupRecord `json:"groups"`
	UserCount     int                           `json:"user_count"`
	AdminCount    int                           `json:"admin_count"`
	LastScanJobID string                        `json:"last_scan_job_id,omitempty"`
	ScanStatus    string                        `json:"scan_status"`
	LastError     string                        `json:"last_error,omitempty"`
	ScannedAt     *time.Time                    `json:"scanned_at,omitempty"`
	UpdatedAt     time.Time                     `json:"updated_at"`
}

// LocalLAPSPolicy defines per-organization settings for RMM-managed Local LAPS (separate from AD).
type LocalLAPSPolicy struct {
	OrgID           string    `json:"org_id"`
	OrgName         string    `json:"org_name,omitempty"`
	Enabled         bool      `json:"enabled"`
	ManagedUsername string    `json:"managed_username"`
	CreateIfMissing bool      `json:"create_if_missing"`
	PasswordLength  int       `json:"password_length"`
	RotationDays    int       `json:"rotation_days"`
	AutoRotate      bool      `json:"auto_rotate"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// AgentLocalLAPSState tracks Local LAPS credential lifecycle for a single endpoint (password stays encrypted at rest).
type AgentLocalLAPSState struct {
	AgentID         string     `json:"agent_id"`
	OrgID           string     `json:"org_id"`
	Hostname        string     `json:"hostname,omitempty"`
	OrgName         string     `json:"org_name,omitempty"`
	Online          bool       `json:"online,omitempty"`
	ManagedUsername string     `json:"managed_username"`
	AccountSID      string     `json:"account_sid,omitempty"`
	Status          string     `json:"status"`
	HasPassword     bool       `json:"has_password"`
	LastJobID       string     `json:"last_job_id,omitempty"`
	LastRotatedBy   string     `json:"last_rotated_by,omitempty"`
	LastRotatedAt   *time.Time `json:"last_rotated_at,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	RevealCount     int        `json:"reveal_count"`
	LastRevealedBy  string     `json:"last_revealed_by,omitempty"`
	LastRevealedAt  *time.Time `json:"last_revealed_at,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
	// Internal encrypted values — never serialized to JSON!
	PasswordEnc        string `json:"-"`
	PendingPasswordEnc string `json:"-"`
	PendingUsername    string `json:"-"`
}

// LocalUsersOverviewRow summarizes local user & LAPS posture per endpoint.
type LocalUsersOverviewRow struct {
	AgentID             string     `json:"agent_id"`
	OrgID               string     `json:"org_id"`
	OrgName             string     `json:"org_name"`
	Hostname            string     `json:"hostname"`
	OS                  string     `json:"os"`
	Online              bool       `json:"online"`
	DomainJoined        bool       `json:"domain_joined"`
	UserCount           int        `json:"user_count"`
	AdminCount          int        `json:"admin_count"`
	ScanStatus          string     `json:"scan_status"`
	ScannedAt           *time.Time `json:"scanned_at,omitempty"`
	LAPSStatus          string     `json:"laps_status"`
	LAPSManagedUsername string     `json:"laps_managed_username"`
	LAPSHasPassword     bool       `json:"laps_has_password"`
	LAPSLastRotatedAt   *time.Time `json:"laps_last_rotated_at,omitempty"`
	LAPSExpiresAt       *time.Time `json:"laps_expires_at,omitempty"`
	LAPSRevealCount     int        `json:"laps_reveal_count"`
	LAPSLastError       string     `json:"laps_last_error,omitempty"`
}

func (s *Store) SetLocalUserScanJob(ctx context.Context, agentID, orgID, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_local_user_snapshots (agent_id, org_id, last_scan_job_id, scan_status, last_error, updated_at)
		VALUES ($1, $2, $3, 'scanning', '', NOW())
		ON CONFLICT (agent_id) DO UPDATE SET
			org_id = EXCLUDED.org_id,
			last_scan_job_id = EXCLUDED.last_scan_job_id,
			scan_status = 'scanning',
			last_error = '',
			updated_at = NOW()
	`, agentID, orgID, jobID)
	return err
}

func (s *Store) CompleteLocalUserScanJob(ctx context.Context, jobID string, succeeded bool, scan *localusers.ScanOutput, errMsg string) (agentID string, orgID string, matched bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT agent_id::text, org_id::text FROM agent_local_user_snapshots WHERE last_scan_job_id = $1
	`, jobID).Scan(&agentID, &orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", false, nil
		}
		return "", "", false, err
	}

	if !succeeded || scan == nil {
		_, err = s.pool.Exec(ctx, `
			UPDATE agent_local_user_snapshots
			SET scan_status = 'failed', last_error = $2, updated_at = NOW()
			WHERE agent_id = $1
		`, agentID, strings.TrimSpace(errMsg))
		return agentID, orgID, true, err
	}

	adminCount := 0
	for _, u := range scan.Users {
		if u.IsAdmin {
			adminCount++
		}
	}
	usersRaw := localusers.MarshalJSONRaw(scan.Users, "[]")
	groupsRaw := localusers.MarshalJSONRaw(scan.Groups, "[]")
	_, err = s.pool.Exec(ctx, `
		UPDATE agent_local_user_snapshots
		SET computer_name = $2,
			domain_joined = $3,
			users_json = $4::jsonb,
			groups_json = $5::jsonb,
			user_count = $6,
			admin_count = $7,
			scan_status = 'ready',
			last_error = '',
			scanned_at = NOW(),
			updated_at = NOW()
		WHERE agent_id = $1
	`, agentID, scan.ComputerName, scan.DomainJoined, string(usersRaw), string(groupsRaw), len(scan.Users), adminCount)
	return agentID, orgID, true, err
}

func (s *Store) GetLocalUserSnapshot(ctx context.Context, agentID string) (*LocalUserSnapshot, error) {
	var snap LocalUserSnapshot
	var usersRaw, groupsRaw []byte
	var scanJobID *string
	err := s.pool.QueryRow(ctx, `
		SELECT a.id::text, a.org_id::text, a.hostname, COALESCE(o.name, ''),
		       COALESCE(s.computer_name, a.hostname), COALESCE(s.domain_joined, COALESCE(i.domain_joined, FALSE)),
		       COALESCE(s.users_json, '[]'::jsonb), COALESCE(s.groups_json, '[]'::jsonb),
		       COALESCE(s.user_count, 0), COALESCE(s.admin_count, 0),
		       s.last_scan_job_id::text, COALESCE(s.scan_status, 'idle'), COALESCE(s.last_error, ''),
		       s.scanned_at, COALESCE(s.updated_at, a.enrolled_at)
		FROM agents a
		JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_local_user_snapshots s ON s.agent_id = a.id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		WHERE a.id = $1
	`, agentID).Scan(
		&snap.AgentID, &snap.OrgID, &snap.Hostname, &snap.OrgName,
		&snap.ComputerName, &snap.DomainJoined,
		&usersRaw, &groupsRaw,
		&snap.UserCount, &snap.AdminCount,
		&scanJobID, &snap.ScanStatus, &snap.LastError,
		&snap.ScannedAt, &snap.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if scanJobID != nil {
		snap.LastScanJobID = *scanJobID
	}
	_ = json.Unmarshal(usersRaw, &snap.Users)
	_ = json.Unmarshal(groupsRaw, &snap.Groups)
	if snap.Users == nil {
		snap.Users = []localusers.LocalUserRecord{}
	}
	if snap.Groups == nil {
		snap.Groups = []localusers.LocalGroupRecord{}
	}
	return &snap, nil
}

func (s *Store) ListLocalUsersOverview(ctx context.Context, orgID string) ([]LocalUsersOverviewRow, error) {
	q := `
		SELECT a.id::text, a.org_id::text, o.name, a.hostname, a.os,
		       COALESCE(s.domain_joined, COALESCE(i.domain_joined, FALSE)),
		       COALESCE(s.user_count, 0), COALESCE(s.admin_count, COALESCE(i.local_admin_count, 0)),
		       COALESCE(s.scan_status, 'idle'), s.scanned_at,
		       COALESCE(l.status, 'never_rotated'),
		       COALESCE(NULLIF(l.managed_username, ''), COALESCE(p.managed_username, 'rmm-laps-admin')),
		       COALESCE(l.password_enc, '') <> '',
		       l.last_rotated_at, l.expires_at,
		       COALESCE(l.reveal_count, 0), COALESCE(l.last_error, '')
		FROM agents a
		JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_local_user_snapshots s ON s.agent_id = a.id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		LEFT JOIN agent_local_laps l ON l.agent_id = a.id
		LEFT JOIN local_laps_policies p ON p.org_id = a.org_id
		WHERE ($1 = '' OR a.org_id::text = $1)
		ORDER BY o.name ASC, a.hostname ASC
	`
	rows, err := s.pool.Query(ctx, q, strings.TrimSpace(orgID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LocalUsersOverviewRow
	for rows.Next() {
		var r LocalUsersOverviewRow
		if err := rows.Scan(
			&r.AgentID, &r.OrgID, &r.OrgName, &r.Hostname, &r.OS,
			&r.DomainJoined,
			&r.UserCount, &r.AdminCount,
			&r.ScanStatus, &r.ScannedAt,
			&r.LAPSStatus, &r.LAPSManagedUsername, &r.LAPSHasPassword,
			&r.LAPSLastRotatedAt, &r.LAPSExpiresAt,
			&r.LAPSRevealCount, &r.LAPSLastError,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if out == nil {
		out = []LocalUsersOverviewRow{}
	}
	return out, rows.Err()
}

func (s *Store) GetLocalLAPSPolicy(ctx context.Context, orgID string) (*LocalLAPSPolicy, error) {
	var p LocalLAPSPolicy
	err := s.pool.QueryRow(ctx, `
		SELECT o.id::text, o.name,
		       COALESCE(p.enabled, FALSE),
		       COALESCE(p.managed_username, 'rmm-laps-admin'),
		       COALESCE(p.create_if_missing, TRUE),
		       COALESCE(p.password_length, 20),
		       COALESCE(p.rotation_days, 30),
		       COALESCE(p.auto_rotate, FALSE),
		       COALESCE(p.updated_at, o.created_at)
		FROM organizations o
		LEFT JOIN local_laps_policies p ON p.org_id = o.id
		WHERE o.id = $1
	`, orgID).Scan(
		&p.OrgID, &p.OrgName,
		&p.Enabled, &p.ManagedUsername, &p.CreateIfMissing,
		&p.PasswordLength, &p.RotationDays, &p.AutoRotate, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) ListLocalLAPSPolicies(ctx context.Context) ([]LocalLAPSPolicy, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT o.id::text, o.name,
		       COALESCE(p.enabled, FALSE),
		       COALESCE(p.managed_username, 'rmm-laps-admin'),
		       COALESCE(p.create_if_missing, TRUE),
		       COALESCE(p.password_length, 20),
		       COALESCE(p.rotation_days, 30),
		       COALESCE(p.auto_rotate, FALSE),
		       COALESCE(p.updated_at, o.created_at)
		FROM organizations o
		LEFT JOIN local_laps_policies p ON p.org_id = o.id
		ORDER BY o.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LocalLAPSPolicy
	for rows.Next() {
		var p LocalLAPSPolicy
		if err := rows.Scan(
			&p.OrgID, &p.OrgName,
			&p.Enabled, &p.ManagedUsername, &p.CreateIfMissing,
			&p.PasswordLength, &p.RotationDays, &p.AutoRotate, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if out == nil {
		out = []LocalLAPSPolicy{}
	}
	return out, rows.Err()
}

func (s *Store) UpsertLocalLAPSPolicy(ctx context.Context, p LocalLAPSPolicy) (*LocalLAPSPolicy, error) {
	p.ManagedUsername = strings.TrimSpace(p.ManagedUsername)
	if p.ManagedUsername == "" {
		p.ManagedUsername = "rmm-laps-admin"
	}
	if err := localusers.ValidateLocalUsername(p.ManagedUsername); err != nil {
		return nil, err
	}
	if p.PasswordLength < 14 {
		p.PasswordLength = 20
	}
	if p.PasswordLength > 64 {
		p.PasswordLength = 64
	}
	if p.RotationDays < 1 {
		p.RotationDays = 30
	}
	if p.RotationDays > 365 {
		p.RotationDays = 365
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO local_laps_policies (org_id, enabled, managed_username, create_if_missing, password_length, rotation_days, auto_rotate, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (org_id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			managed_username = EXCLUDED.managed_username,
			create_if_missing = EXCLUDED.create_if_missing,
			password_length = EXCLUDED.password_length,
			rotation_days = EXCLUDED.rotation_days,
			auto_rotate = EXCLUDED.auto_rotate,
			updated_at = NOW()
	`, p.OrgID, p.Enabled, p.ManagedUsername, p.CreateIfMissing, p.PasswordLength, p.RotationDays, p.AutoRotate)
	if err != nil {
		return nil, err
	}
	return s.GetLocalLAPSPolicy(ctx, p.OrgID)
}

// BeginLocalLAPSRotation records an in-flight Local LAPS rotation job with a pending encrypted password.
// Existing password_enc is preserved untouched until the agent confirms rotation succeeded!
func (s *Store) BeginLocalLAPSRotation(ctx context.Context, agentID, orgID, username, pendingPasswordEnc, jobID, actor string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_local_laps (
			agent_id, org_id, managed_username, status, pending_password_enc, pending_username,
			last_job_id, last_rotated_by, last_error, updated_at
		) VALUES ($1, $2, $3, 'rotating', $4, $3, $5, $6, '', NOW())
		ON CONFLICT (agent_id) DO UPDATE SET
			org_id = EXCLUDED.org_id,
			status = 'rotating',
			pending_password_enc = EXCLUDED.pending_password_enc,
			pending_username = EXCLUDED.pending_username,
			last_job_id = EXCLUDED.last_job_id,
			last_rotated_by = EXCLUDED.last_rotated_by,
			last_error = '',
			updated_at = NOW()
	`, agentID, orgID, username, pendingPasswordEnc, jobID, actor)
	return err
}

// CompleteLocalLAPSRotationJob promotes pending_password_enc to password_enc on success, or marks failed while preserving prior password_enc.
func (s *Store) CompleteLocalLAPSRotationJob(ctx context.Context, jobID string, succeeded bool, out *localusers.LAPSOutput, errMsg string) (*AgentLocalLAPSState, bool, error) {
	var agentID, orgID, pendingEnc, pendingUser string
	err := s.pool.QueryRow(ctx, `
		SELECT agent_id::text, org_id::text, pending_password_enc, pending_username
		FROM agent_local_laps
		WHERE last_job_id = $1
	`, jobID).Scan(&agentID, &orgID, &pendingEnc, &pendingUser)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}

	if !succeeded || out == nil || pendingEnc == "" {
		_, err = s.pool.Exec(ctx, `
			UPDATE agent_local_laps
			SET status = CASE WHEN password_enc <> '' THEN 'active' ELSE 'failed' END,
			    pending_password_enc = '',
			    pending_username = '',
			    last_error = $2,
			    updated_at = NOW()
			WHERE agent_id = $1
		`, agentID, strings.TrimSpace(errMsg))
		if err != nil {
			return nil, true, err
		}
		st, err := s.GetAgentLocalLAPS(ctx, agentID)
		return st, true, err
	}

	pol, _ := s.GetLocalLAPSPolicy(ctx, orgID)
	rotDays := 30
	if pol != nil && pol.RotationDays > 0 {
		rotDays = pol.RotationDays
	}
	expiresAt := time.Now().UTC().Add(time.Duration(rotDays) * 24 * time.Hour)
	actualUser := strings.TrimSpace(out.Username)
	if actualUser == "" {
		actualUser = pendingUser
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE agent_local_laps
		SET managed_username = $2,
		    account_sid = $3,
		    status = 'active',
		    password_enc = pending_password_enc,
		    pending_password_enc = '',
		    pending_username = '',
		    last_rotated_at = NOW(),
		    expires_at = $4,
		    last_error = '',
		    updated_at = NOW()
		WHERE agent_id = $1
	`, agentID, actualUser, out.SID, expiresAt)
	if err != nil {
		return nil, true, err
	}
	st, err := s.GetAgentLocalLAPS(ctx, agentID)
	return st, true, err
}

func (s *Store) GetAgentLocalLAPS(ctx context.Context, agentID string) (*AgentLocalLAPSState, error) {
	var st AgentLocalLAPSState
	var jobID *string
	err := s.pool.QueryRow(ctx, `
		SELECT a.id::text, a.org_id::text, a.hostname, o.name,
		       COALESCE(NULLIF(l.managed_username, ''), COALESCE(p.managed_username, 'rmm-laps-admin')),
		       COALESCE(l.account_sid, ''),
		       COALESCE(l.status, 'never_rotated'),
		       COALESCE(l.password_enc, ''),
		       l.last_job_id::text,
		       COALESCE(l.last_rotated_by, ''),
		       l.last_rotated_at, l.expires_at,
		       COALESCE(l.reveal_count, 0),
		       COALESCE(l.last_revealed_by, ''),
		       l.last_revealed_at,
		       COALESCE(l.last_error, ''),
		       COALESCE(l.updated_at, a.enrolled_at)
		FROM agents a
		JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_local_laps l ON l.agent_id = a.id
		LEFT JOIN local_laps_policies p ON p.org_id = a.org_id
		WHERE a.id = $1
	`, agentID).Scan(
		&st.AgentID, &st.OrgID, &st.Hostname, &st.OrgName,
		&st.ManagedUsername, &st.AccountSID, &st.Status, &st.PasswordEnc,
		&jobID, &st.LastRotatedBy, &st.LastRotatedAt, &st.ExpiresAt,
		&st.RevealCount, &st.LastRevealedBy, &st.LastRevealedAt,
		&st.LastError, &st.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if jobID != nil {
		st.LastJobID = *jobID
	}
	st.HasPassword = st.PasswordEnc != ""
	return &st, nil
}

func (s *Store) RecordLocalLAPSReveal(ctx context.Context, agentID, actor string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_local_laps
		SET reveal_count = reveal_count + 1,
		    last_revealed_by = $2,
		    last_revealed_at = NOW(),
		    updated_at = NOW()
		WHERE agent_id = $1
	`, agentID, actor)
	return err
}

// ListDueLocalLAPSAgents returns Windows endpoints in orgs with enabled auto_rotate LAPS policy
// whose password has never been rotated or has reached expires_at.
func (s *Store) ListDueLocalLAPSAgents(ctx context.Context) ([]struct {
	AgentID         string
	OrgID           string
	Hostname        string
	ManagedUsername string
	CreateIfMissing bool
	PasswordLength  int
}, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.org_id::text, a.hostname,
		       p.managed_username, p.create_if_missing, p.password_length
		FROM agents a
		JOIN local_laps_policies p ON p.org_id = a.org_id
		LEFT JOIN agent_local_laps l ON l.agent_id = a.id
		WHERE a.os = 'windows'
		  AND p.enabled = TRUE
		  AND p.auto_rotate = TRUE
		  AND COALESCE(l.status, 'never_rotated') <> 'rotating'
		  AND (
		      l.agent_id IS NULL
		      OR l.status = 'never_rotated'
		      OR (l.status = 'active' AND l.expires_at IS NOT NULL AND l.expires_at <= NOW())
		  )
		LIMIT 25
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []struct {
		AgentID         string
		OrgID           string
		Hostname        string
		ManagedUsername string
		CreateIfMissing bool
		PasswordLength  int
	}
	for rows.Next() {
		var r struct {
			AgentID         string
			OrgID           string
			Hostname        string
			ManagedUsername string
			CreateIfMissing bool
			PasswordLength  int
		}
		if err := rows.Scan(&r.AgentID, &r.OrgID, &r.Hostname, &r.ManagedUsername, &r.CreateIfMissing, &r.PasswordLength); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
