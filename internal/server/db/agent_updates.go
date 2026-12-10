package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type AgentRelease struct {
	ID           string    `json:"id"`
	Version      string    `json:"version"`
	OS           string    `json:"os"`
	Arch         string    `json:"arch"`
	Filename     string    `json:"filename"`
	S3Key        string    `json:"s3_key"`
	SHA256       string    `json:"sha256"`
	SizeBytes    int64     `json:"size_bytes"`
	SignatureHex string    `json:"signature_hex"`
	ReleaseNotes string    `json:"release_notes"`
	CreatedAt    time.Time `json:"created_at"`
}

type AgentUpdateDeployment struct {
	ID              string     `json:"id"`
	OrgID           string     `json:"org_id"`
	OrgName         string     `json:"org_name,omitempty"`
	AgentID         string     `json:"agent_id"`
	AgentHostname   string     `json:"agent_hostname,omitempty"`
	AgentOS         string     `json:"agent_os,omitempty"`
	AgentCurrentVer string     `json:"agent_current_version,omitempty"`
	AgentOnline     bool       `json:"agent_online"`
	ReleaseID       string     `json:"release_id"`
	TargetVersion   string     `json:"target_version"`
	PreviousVersion string     `json:"previous_version"`
	Status          string     `json:"status"`
	Attempts        int        `json:"attempts"`
	MaxAttempts     int        `json:"max_attempts"`
	ActiveJobID     string     `json:"active_job_id,omitempty"`
	LastJobID       string     `json:"last_job_id,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	NextRetryAt     *time.Time `json:"next_retry_at,omitempty"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (s *Store) UpsertAgentRelease(ctx context.Context, r *AgentRelease) (*AgentRelease, error) {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	r.Version = strings.TrimSpace(r.Version)
	r.OS = strings.ToLower(strings.TrimSpace(r.OS))
	if r.OS == "" {
		r.OS = "windows"
	}
	r.Arch = strings.ToLower(strings.TrimSpace(r.Arch))
	if r.Arch == "" {
		r.Arch = "amd64"
	}

	var out AgentRelease
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_releases (id, version, os, arch, filename, s3_key, sha256, size_bytes, signature_hex, release_notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (version, os, arch) DO UPDATE SET
			filename = EXCLUDED.filename,
			s3_key = EXCLUDED.s3_key,
			sha256 = EXCLUDED.sha256,
			size_bytes = EXCLUDED.size_bytes,
			signature_hex = EXCLUDED.signature_hex,
			release_notes = EXCLUDED.release_notes,
			created_at = NOW()
		RETURNING id::text, version, os, arch, filename, s3_key, sha256, size_bytes, signature_hex, release_notes, created_at
	`, r.ID, r.Version, r.OS, r.Arch, r.Filename, r.S3Key, r.SHA256, r.SizeBytes, r.SignatureHex, r.ReleaseNotes).Scan(
		&out.ID, &out.Version, &out.OS, &out.Arch, &out.Filename, &out.S3Key, &out.SHA256, &out.SizeBytes, &out.SignatureHex, &out.ReleaseNotes, &out.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Store) ListAgentReleases(ctx context.Context) ([]AgentRelease, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, version, os, arch, filename, s3_key, sha256, size_bytes, signature_hex, release_notes, created_at
		FROM agent_releases
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AgentRelease, 0)
	for rows.Next() {
		var r AgentRelease
		if err := rows.Scan(&r.ID, &r.Version, &r.OS, &r.Arch, &r.Filename, &r.S3Key, &r.SHA256, &r.SizeBytes, &r.SignatureHex, &r.ReleaseNotes, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetAgentRelease(ctx context.Context, id string) (*AgentRelease, error) {
	var r AgentRelease
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, version, os, arch, filename, s3_key, sha256, size_bytes, signature_hex, release_notes, created_at
		FROM agent_releases WHERE id = $1
	`, id).Scan(&r.ID, &r.Version, &r.OS, &r.Arch, &r.Filename, &r.S3Key, &r.SHA256, &r.SizeBytes, &r.SignatureHex, &r.ReleaseNotes, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) GetAgentReleaseByTarget(ctx context.Context, version, osName, arch string) (*AgentRelease, error) {
	var r AgentRelease
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, version, os, arch, filename, s3_key, sha256, size_bytes, signature_hex, release_notes, created_at
		FROM agent_releases
		WHERE version = $1 AND os = $2 AND arch = $3
	`, strings.TrimSpace(version), strings.ToLower(strings.TrimSpace(osName)), strings.ToLower(strings.TrimSpace(arch))).Scan(
		&r.ID, &r.Version, &r.OS, &r.Arch, &r.Filename, &r.S3Key, &r.SHA256, &r.SizeBytes, &r.SignatureHex, &r.ReleaseNotes, &r.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) DeleteAgentRelease(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM agent_releases WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (s *Store) UpsertAgentUpdateDeployment(ctx context.Context, orgID, agentID, releaseID, targetVer, prevVer string) (*AgentUpdateDeployment, error) {
	id := uuid.NewString()
	var depID string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_update_deployments (id, org_id, agent_id, release_id, target_version, previous_version, status, attempts, max_attempts, last_error, next_retry_at, completed_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending', 0, 3, '', NULL, NULL)
		ON CONFLICT (agent_id, release_id) DO UPDATE SET
			org_id = EXCLUDED.org_id,
			target_version = EXCLUDED.target_version,
			previous_version = EXCLUDED.previous_version,
			status = 'pending',
			attempts = 0,
			active_job_id = NULL,
			last_error = '',
			next_retry_at = NULL,
			completed_at = NULL,
			updated_at = NOW()
		RETURNING id::text
	`, id, orgID, agentID, releaseID, targetVer, prevVer).Scan(&depID)
	if err != nil {
		return nil, err
	}
	return s.GetAgentUpdateDeployment(ctx, depID)
}

func (s *Store) GetAgentUpdateDeployment(ctx context.Context, id string) (*AgentUpdateDeployment, error) {
	var d AgentUpdateDeployment
	err := s.pool.QueryRow(ctx, `
		SELECT d.id::text, d.org_id::text, COALESCE(o.name, ''), d.agent_id::text, a.hostname, a.os, a.agent_version,
		       d.release_id::text, d.target_version, d.previous_version, d.status, d.attempts, d.max_attempts,
		       COALESCE(d.active_job_id::text, ''), COALESCE(d.last_job_id::text, ''), d.last_error,
		       d.next_retry_at, d.completed_at, d.created_at, d.updated_at
		FROM agent_update_deployments d
		JOIN agents a ON a.id = d.agent_id
		LEFT JOIN organizations o ON o.id = d.org_id
		WHERE d.id = $1
	`, id).Scan(
		&d.ID, &d.OrgID, &d.OrgName, &d.AgentID, &d.AgentHostname, &d.AgentOS, &d.AgentCurrentVer,
		&d.ReleaseID, &d.TargetVersion, &d.PreviousVersion, &d.Status, &d.Attempts, &d.MaxAttempts,
		&d.ActiveJobID, &d.LastJobID, &d.LastError,
		&d.NextRetryAt, &d.CompletedAt, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) ListAgentUpdateDeployments(ctx context.Context, agentID string) ([]AgentUpdateDeployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id::text, d.org_id::text, COALESCE(o.name, ''), d.agent_id::text, a.hostname, a.os, a.agent_version,
		       d.release_id::text, d.target_version, d.previous_version, d.status, d.attempts, d.max_attempts,
		       COALESCE(d.active_job_id::text, ''), COALESCE(d.last_job_id::text, ''), d.last_error,
		       d.next_retry_at, d.completed_at, d.created_at, d.updated_at
		FROM agent_update_deployments d
		JOIN agents a ON a.id = d.agent_id
		LEFT JOIN organizations o ON o.id = d.org_id
		WHERE ($1 = '' OR d.agent_id::text = $1)
		ORDER BY d.updated_at DESC
		LIMIT 200
	`, strings.TrimSpace(agentID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AgentUpdateDeployment, 0)
	for rows.Next() {
		var d AgentUpdateDeployment
		if err := rows.Scan(
			&d.ID, &d.OrgID, &d.OrgName, &d.AgentID, &d.AgentHostname, &d.AgentOS, &d.AgentCurrentVer,
			&d.ReleaseID, &d.TargetVersion, &d.PreviousVersion, &d.Status, &d.Attempts, &d.MaxAttempts,
			&d.ActiveJobID, &d.LastJobID, &d.LastError,
			&d.NextRetryAt, &d.CompletedAt, &d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) NextEligibleAgentUpdateForAgent(ctx context.Context, agentID string) (*AgentUpdateDeployment, error) {
	var inFlight int
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM agent_update_deployments
		WHERE agent_id = $1 AND status IN ('in_progress', 'awaiting_reconnect')
	`, agentID).Scan(&inFlight)
	if inFlight > 0 {
		return nil, nil
	}

	var id string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text
		FROM agent_update_deployments
		WHERE agent_id = $1
		  AND status = 'pending'
		  AND attempts < max_attempts
		  AND (next_retry_at IS NULL OR next_retry_at <= NOW())
		ORDER BY created_at ASC
		LIMIT 1
	`, agentID).Scan(&id)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetAgentUpdateDeployment(ctx, id)
}

func (s *Store) MarkAgentUpdateInProgress(ctx context.Context, depID, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_update_deployments
		SET status = 'in_progress',
		    attempts = attempts + 1,
		    active_job_id = $2,
		    last_job_id = $2,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
	`, depID, jobID)
	return err
}

func (s *Store) RecordAgentUpdateJobOutcome(ctx context.Context, jobID string, succeeded, alreadyInstalled bool, errMsg string) error {
	var depID string
	var attempts, maxAttempts int
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, attempts, max_attempts
		FROM agent_update_deployments
		WHERE active_job_id = $1
	`, jobID).Scan(&depID, &attempts, &maxAttempts)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}

	if succeeded && alreadyInstalled {
		_, err = s.pool.Exec(ctx, `
			UPDATE agent_update_deployments
			SET status = 'updated',
			    active_job_id = NULL,
			    last_error = '',
			    completed_at = NOW(),
			    updated_at = NOW()
			WHERE id = $1
		`, depID)
		return err
	}

	if succeeded {
		// Binary verified and detached A/B swapper spawned; wait for agent hello confirming target_version.
		_, err = s.pool.Exec(ctx, `
			UPDATE agent_update_deployments
			SET status = 'awaiting_reconnect',
			    active_job_id = NULL,
			    last_error = '',
			    updated_at = NOW()
			WHERE id = $1
		`, depID)
		return err
	}

	if attempts >= maxAttempts {
		_, err = s.pool.Exec(ctx, `
			UPDATE agent_update_deployments
			SET status = 'failed',
			    active_job_id = NULL,
			    last_error = $2,
			    next_retry_at = NULL,
			    updated_at = NOW()
			WHERE id = $1
		`, depID, errMsg)
		return err
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE agent_update_deployments
		SET status = 'pending',
		    active_job_id = NULL,
		    last_error = $2,
		    next_retry_at = NOW() + INTERVAL '20 seconds',
		    updated_at = NOW()
		WHERE id = $1
	`, depID, errMsg)
	return err
}

// ConfirmAgentVersionOnHello closes the A/B self-update loop when the agent reconnects over mTLS.
func (s *Store) ConfirmAgentVersionOnHello(ctx context.Context, agentID, reportedVersion string) error {
	reportedVersion = strings.TrimSpace(reportedVersion)
	if reportedVersion == "" {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, target_version, attempts, max_attempts
		FROM agent_update_deployments
		WHERE agent_id = $1 AND status IN ('awaiting_reconnect', 'in_progress')
	`, agentID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type item struct {
		id          string
		targetVer   string
		attempts    int
		maxAttempts int
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.targetVer, &it.attempts, &it.maxAttempts); err != nil {
			return err
		}
		items = append(items, it)
	}
	rows.Close()

	for _, it := range items {
		if strings.EqualFold(it.targetVer, reportedVersion) {
			_, _ = s.pool.Exec(ctx, `
				UPDATE agent_update_deployments
				SET status = 'updated',
				    active_job_id = NULL,
				    last_error = '',
				    completed_at = NOW(),
				    updated_at = NOW()
				WHERE id = $1
			`, it.id)
		} else {
			msg := fmt.Sprintf("agent reconnected running v%s instead of target v%s (A/B rollback occurred)", reportedVersion, it.targetVer)
			if it.attempts >= it.maxAttempts {
				_, _ = s.pool.Exec(ctx, `
					UPDATE agent_update_deployments
					SET status = 'failed', active_job_id = NULL, last_error = $2, updated_at = NOW()
					WHERE id = $1
				`, it.id, msg)
			} else {
				_, _ = s.pool.Exec(ctx, `
					UPDATE agent_update_deployments
					SET status = 'pending', active_job_id = NULL, last_error = $2, next_retry_at = NOW() + INTERVAL '30 seconds', updated_at = NOW()
					WHERE id = $1
				`, it.id, msg)
			}
		}
	}
	return nil
}

func (s *Store) HandleAgentDisconnectAgentUpdates(ctx context.Context, agentID string) error {
	// Only reset 'in_progress' jobs (do NOT disturb 'awaiting_reconnect' which expects a brief restart disconnect!).
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_update_deployments
		SET status = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'pending' END,
		    active_job_id = NULL,
		    last_error = CASE WHEN last_error = '' THEN 'agent disconnected before staging completed' ELSE last_error END,
		    updated_at = NOW()
		WHERE status = 'in_progress'
		  AND ($1 = '' OR agent_id::text = $1)
	`, strings.TrimSpace(agentID))
	return err
}

func (s *Store) ClearAgentUpdateRetryWaitForAgent(ctx context.Context, agentID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_update_deployments
		SET next_retry_at = NULL, updated_at = NOW()
		WHERE agent_id = $1 AND status = 'pending'
	`, agentID)
	return err
}

func (s *Store) ListAgentsWithDueAgentUpdates(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT agent_id::text
		FROM agent_update_deployments
		WHERE status = 'pending'
		  AND attempts < max_attempts
		  AND (next_retry_at IS NULL OR next_retry_at <= NOW())
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) RetryAgentUpdateDeployment(ctx context.Context, id string) (*AgentUpdateDeployment, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_update_deployments
		SET status = 'pending',
		    attempts = 0,
		    active_job_id = NULL,
		    last_error = '',
		    next_retry_at = NULL,
		    completed_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
	`, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetAgentUpdateDeployment(ctx, id)
}

func (s *Store) DeleteAgentUpdateDeployment(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM agent_update_deployments WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
