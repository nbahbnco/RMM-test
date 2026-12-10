package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

const (
	DeploymentStatusPending    = "pending"
	DeploymentStatusInProgress = "in_progress"
	DeploymentStatusInstalled  = "installed"
	DeploymentStatusFailed     = "failed"

	DefaultMaxDeploymentAttempts = 3
)

type AgentDeployment struct {
	ID                 string            `json:"id"`
	OrgID              string            `json:"org_id"`
	AgentID            string            `json:"agent_id"`
	AgentHostname      string            `json:"agent_hostname,omitempty"`
	AgentOnline        bool              `json:"agent_online"`
	PackageID          string            `json:"package_id"`
	PackageName        string            `json:"package_name,omitempty"`
	PackageVersion     string            `json:"package_version,omitempty"`
	PackageVersionMode string            `json:"package_version_mode,omitempty"`
	TargetVersion      string            `json:"target_version,omitempty"`
	InstalledVersion   string            `json:"installed_version,omitempty"`
	InstallerType      string            `json:"installer_type,omitempty"`
	Params             map[string]string `json:"params"`
	ForceInstall       bool              `json:"force_install"`
	Status             string            `json:"status"`
	Attempts           int               `json:"attempts"`
	MaxAttempts        int               `json:"max_attempts"`
	ActiveJobID        string            `json:"active_job_id,omitempty"`
	LastJobID          string            `json:"last_job_id,omitempty"`
	LastError          string            `json:"last_error,omitempty"`
	RebootRequired     bool              `json:"reboot_required"`
	NextRetryAt        *time.Time        `json:"next_retry_at,omitempty"`
	InstalledAt        *time.Time        `json:"installed_at,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
}

const selectDeploymentCols = `
	d.id::text, d.org_id::text, d.agent_id::text, COALESCE(a.hostname, ''),
	d.package_id::text, COALESCE(p.name, ''), COALESCE(p.version, ''), COALESCE(p.version_mode, 'latest'),
	d.target_version, d.installed_version, COALESCE(p.installer_type, ''),
	d.params, d.force_install, d.status, d.attempts, d.max_attempts,
	COALESCE(d.active_job_id::text, ''), COALESCE(d.last_job_id::text, ''),
	d.last_error, d.reboot_required, d.next_retry_at, d.installed_at, d.created_at, d.updated_at
`

func scanAgentDeployment(row pgx.Row) (*AgentDeployment, error) {
	var d AgentDeployment
	var paramsJSON []byte
	err := row.Scan(
		&d.ID, &d.OrgID, &d.AgentID, &d.AgentHostname,
		&d.PackageID, &d.PackageName, &d.PackageVersion, &d.PackageVersionMode,
		&d.TargetVersion, &d.InstalledVersion, &d.InstallerType,
		&paramsJSON, &d.ForceInstall, &d.Status, &d.Attempts, &d.MaxAttempts,
		&d.ActiveJobID, &d.LastJobID,
		&d.LastError, &d.RebootRequired, &d.NextRetryAt, &d.InstalledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	d.Params = map[string]string{}
	if len(paramsJSON) > 0 {
		_ = json.Unmarshal(paramsJSON, &d.Params)
	}
	return &d, nil
}

// UpsertAgentDeployment marks an endpoint to have a package deployed, resetting failed/previous state to pending (0/max_attempts).
func (s *Store) UpsertAgentDeployment(
	ctx context.Context,
	orgID, agentID, packageID string,
	params map[string]string,
	forceInstall bool,
	maxAttempts int,
) (*AgentDeployment, error) {
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxDeploymentAttempts
	}
	if params == nil {
		params = map[string]string{}
	}
	paramsJSON, _ := json.Marshal(params)

	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_deployments (
			id, org_id, agent_id, package_id, target_version, params, force_install, status, attempts, max_attempts
		)
		VALUES (
			$1, $2, $3, $4,
			COALESCE((SELECT version FROM packages WHERE id = $4), ''),
			$5, $6, 'pending', 0, $7
		)
		ON CONFLICT (agent_id, package_id) DO UPDATE
		SET target_version = EXCLUDED.target_version,
		    params = EXCLUDED.params,
		    force_install = EXCLUDED.force_install,
		    max_attempts = EXCLUDED.max_attempts,
		    status = CASE
		        WHEN agent_deployments.status = 'in_progress' THEN 'in_progress'
		        ELSE 'pending'
		    END,
		    attempts = CASE
		        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.attempts
		        ELSE 0
		    END,
		    last_error = CASE
		        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.last_error
		        ELSE ''
		    END,
		    reboot_required = CASE
		        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.reboot_required
		        ELSE FALSE
		    END,
		    next_retry_at = CASE
		        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.next_retry_at
		        ELSE NULL
		    END,
		    updated_at = NOW()
		RETURNING id::text
	`, uuid.NewString(), orgID, agentID, packageID, paramsJSON, forceInstall, maxAttempts).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetAgentDeployment(ctx, id)
}

// QueuePackageUpgradeDeployments transitions existing endpoint deployments for pkg (preserving each endpoint's
// custom parameter overrides and previously recorded installed_version) and/or newly targeted endpoints to pending
// for the package's current target version.
func (s *Store) QueuePackageUpgradeDeployments(
	ctx context.Context,
	pkg *Package,
	deployToExisting bool,
	extraAgents []Agent,
	forceInstall bool,
	maxAttempts int,
) ([]AgentDeployment, error) {
	if pkg == nil {
		return nil, fmt.Errorf("package is nil")
	}
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxDeploymentAttempts
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	affectedIDs := make([]string, 0, len(extraAgents)+8)
	seenID := make(map[string]bool)

	if deployToExisting {
		rows, err := tx.Query(ctx, `
			UPDATE agent_deployments
			SET target_version = $2,
			    force_install = CASE
			        WHEN status = 'in_progress' THEN force_install
			        ELSE $3
			    END,
			    max_attempts = $4,
			    status = CASE
			        WHEN status = 'in_progress' THEN 'in_progress'
			        ELSE 'pending'
			    END,
			    attempts = CASE
			        WHEN status = 'in_progress' THEN attempts
			        ELSE 0
			    END,
			    last_error = CASE
			        WHEN status = 'in_progress' THEN last_error
			        ELSE ''
			    END,
			    reboot_required = CASE
			        WHEN status = 'in_progress' THEN reboot_required
			        ELSE FALSE
			    END,
			    next_retry_at = CASE
			        WHEN status = 'in_progress' THEN next_retry_at
			        ELSE NULL
			    END,
			    updated_at = NOW()
			WHERE package_id = $1
			RETURNING id::text
		`, pkg.ID, pkg.Version, forceInstall, maxAttempts)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			if !seenID[id] {
				seenID[id] = true
				affectedIDs = append(affectedIDs, id)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	for _, ag := range extraAgents {
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO agent_deployments (
				id, org_id, agent_id, package_id, target_version, params, force_install, status, attempts, max_attempts
			)
			VALUES ($1, $2, $3, $4, $5, '{}'::jsonb, $6, 'pending', 0, $7)
			ON CONFLICT (agent_id, package_id) DO UPDATE
			SET target_version = EXCLUDED.target_version,
			    force_install = CASE
			        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.force_install
			        ELSE EXCLUDED.force_install
			    END,
			    max_attempts = EXCLUDED.max_attempts,
			    status = CASE
			        WHEN agent_deployments.status = 'in_progress' THEN 'in_progress'
			        ELSE 'pending'
			    END,
			    attempts = CASE
			        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.attempts
			        ELSE 0
			    END,
			    last_error = CASE
			        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.last_error
			        ELSE ''
			    END,
			    reboot_required = CASE
			        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.reboot_required
			        ELSE FALSE
			    END,
			    next_retry_at = CASE
			        WHEN agent_deployments.status = 'in_progress' THEN agent_deployments.next_retry_at
			        ELSE NULL
			    END,
			    updated_at = NOW()
			RETURNING id::text
		`, uuid.NewString(), ag.OrgID, ag.ID, pkg.ID, pkg.Version, forceInstall, maxAttempts).Scan(&id)
		if err != nil {
			return nil, err
		}
		if !seenID[id] {
			seenID[id] = true
			affectedIDs = append(affectedIDs, id)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if len(affectedIDs) == 0 {
		return []AgentDeployment{}, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT `+selectDeploymentCols+`
		FROM agent_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		LEFT JOIN packages p ON p.id = d.package_id
		WHERE d.id = ANY($1::uuid[])
		ORDER BY d.updated_at DESC
	`, affectedIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AgentDeployment, 0, len(affectedIDs))
	for rows.Next() {
		d, err := scanAgentDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) GetAgentDeployment(ctx context.Context, id string) (*AgentDeployment, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+selectDeploymentCols+`
		FROM agent_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		LEFT JOIN packages p ON p.id = d.package_id
		WHERE d.id = $1
	`, id)
	return scanAgentDeployment(row)
}

func (s *Store) ListAgentDeployments(ctx context.Context, agentID, statusFilter string) ([]AgentDeployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+selectDeploymentCols+`
		FROM agent_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		LEFT JOIN packages p ON p.id = d.package_id
		WHERE ($1 = '' OR d.agent_id::text = $1)
		  AND ($2 = '' OR d.status = $2)
		ORDER BY d.updated_at DESC
	`, strings.TrimSpace(agentID), strings.TrimSpace(statusFilter))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AgentDeployment
	for rows.Next() {
		d, err := scanAgentDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) ListAgentDeploymentsForPackage(ctx context.Context, packageID string) ([]AgentDeployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+selectDeploymentCols+`
		FROM agent_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		LEFT JOIN packages p ON p.id = d.package_id
		WHERE d.package_id = $1
		ORDER BY d.updated_at DESC
	`, strings.TrimSpace(packageID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AgentDeployment
	for rows.Next() {
		d, err := scanAgentDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) ResetAgentDeploymentForRetry(ctx context.Context, id string, forceInstall bool) (*AgentDeployment, error) {
	var updatedID string
	err := s.pool.QueryRow(ctx, `
		UPDATE agent_deployments
		SET target_version = COALESCE((SELECT version FROM packages WHERE id = agent_deployments.package_id), target_version),
		    status = 'pending',
		    attempts = 0,
		    active_job_id = NULL,
		    last_error = '',
		    next_retry_at = NULL,
		    installed_at = CASE WHEN $2 THEN NULL ELSE installed_at END,
		    force_install = CASE WHEN $2 THEN TRUE ELSE force_install END,
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'in_progress'
		RETURNING id::text
	`, id, forceInstall).Scan(&updatedID)
	if err != nil {
		return nil, err
	}
	return s.GetAgentDeployment(ctx, updatedID)
}

func (s *Store) DeleteAgentDeployment(ctx context.Context, id string) (*AgentDeployment, error) {
	existing, err := s.GetAgentDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM agent_deployments WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	return existing, nil
}

// ClearRetryWaitForAgent clears backoff timers when an endpoint establishes a fresh connection so pending retries run immediately.
func (s *Store) ClearRetryWaitForAgent(ctx context.Context, agentID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_deployments
		SET next_retry_at = NULL, updated_at = NOW()
		WHERE agent_id = $1 AND status = 'pending' AND attempts < max_attempts AND next_retry_at IS NOT NULL
	`, agentID)
	return err
}

// NextEligibleDeploymentForAgent returns the next pending deployment for an endpoint if none is currently in_progress.
func (s *Store) NextEligibleDeploymentForAgent(ctx context.Context, agentID string) (*AgentDeployment, error) {
	var busy int
	err := s.pool.QueryRow(ctx, `
		SELECT 1 FROM agent_deployments WHERE agent_id = $1 AND status = 'in_progress' LIMIT 1
	`, agentID).Scan(&busy)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	row := s.pool.QueryRow(ctx, `
		SELECT `+selectDeploymentCols+`
		FROM agent_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		LEFT JOIN packages p ON p.id = d.package_id
		WHERE d.agent_id = $1
		  AND d.status = 'pending'
		  AND d.attempts < d.max_attempts
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= NOW())
		ORDER BY d.created_at ASC
		LIMIT 1
	`, agentID)
	d, err := scanAgentDeployment(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

// StartDeploymentAttemptTx atomically inserts the attempt job and transitions the deployment from pending -> in_progress.
func (s *Store) StartDeploymentAttemptTx(ctx context.Context, depID string, expectedAttempts int, j *Job) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var busy int
	err = tx.QueryRow(ctx, `
		SELECT 1 FROM agent_deployments WHERE agent_id = $1 AND status = 'in_progress' FOR UPDATE
	`, j.AgentID).Scan(&busy)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}

	if j.ID == "" {
		j.ID = uuid.NewString()
	}
	j.DeploymentID = depID

	err = tx.QueryRow(ctx, `
		INSERT INTO jobs (id, org_id, agent_id, deployment_id, kind, summary, status, payload, failure_log_s3_key, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'queued', $7, $8, $9)
		RETURNING created_at
	`, j.ID, j.OrgID, j.AgentID, depID, j.Kind, j.Summary, j.Payload, j.FailureLogS3Key, j.ExpiresAt).Scan(&j.CreatedAt)
	if err != nil {
		return false, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE agent_deployments
		SET target_version = COALESCE((SELECT version FROM packages WHERE id = agent_deployments.package_id), target_version),
		    status = 'in_progress',
		    active_job_id = $2,
		    last_job_id = $2,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
		  AND status = 'pending'
		  AND attempts = $3
		  AND attempts < max_attempts
	`, depID, j.ID, expectedAttempts)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// RevertUnstartedAttempt rolls back an attempt that could not be written to the WebSocket before execution began.
func (s *Store) RevertUnstartedAttempt(ctx context.Context, depID, jobID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, _ = tx.Exec(ctx, `
		UPDATE agent_deployments
		SET status = 'pending',
		    active_job_id = NULL,
		    last_job_id = CASE WHEN last_job_id = $2 THEN NULL ELSE last_job_id END,
		    updated_at = NOW()
		WHERE id = $1 AND active_job_id = $2
	`, depID, jobID)

	_, _ = tx.Exec(ctx, `DELETE FROM jobs WHERE id = $1 AND status = 'queued'`, jobID)

	return tx.Commit(ctx)
}

// RecordDeploymentAttemptResult updates the stateful deployment when an attempt job finishes, marking it 'failed' after max_attempts (3).
func (s *Store) RecordDeploymentAttemptResult(ctx context.Context, jobID string, res protocol.JobResultPayload) (*AgentDeployment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var depID, status string
	var attempts, maxAttempts int
	err = tx.QueryRow(ctx, `
		SELECT id::text, status, attempts, max_attempts
		FROM agent_deployments
		WHERE active_job_id = $1
		FOR UPDATE
	`, jobID).Scan(&depID, &status, &attempts, &maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if status != DeploymentStatusInProgress {
		return nil, nil
	}

	newAttempts := attempts + 1
	if res.Status == "succeeded" {
		_, err = tx.Exec(ctx, `
			UPDATE agent_deployments
			SET status = 'installed',
			    installed_version = CASE
			        WHEN target_version <> '' THEN target_version
			        ELSE COALESCE((SELECT version FROM packages WHERE id = agent_deployments.package_id), installed_version)
			    END,
			    attempts = $2,
			    active_job_id = NULL,
			    last_job_id = $3,
			    last_error = '',
			    reboot_required = $4,
			    force_install = FALSE,
			    next_retry_at = NULL,
			    installed_at = NOW(),
			    updated_at = NOW()
			WHERE id = $1
		`, depID, newAttempts, jobID, res.RebootRequired)
		if err != nil {
			return nil, err
		}
	} else {
		errMsg := strings.TrimSpace(res.ErrorMessage)
		if errMsg == "" {
			errMsg = fmt.Sprintf("attempt %d/%d failed with status %s (exit %d)", newAttempts, maxAttempts, res.Status, res.ExitCode)
		}
		if newAttempts >= maxAttempts {
			_, err = tx.Exec(ctx, `
				UPDATE agent_deployments
				SET status = 'failed',
				    attempts = $2,
				    active_job_id = NULL,
				    last_job_id = $3,
				    last_error = $4,
				    next_retry_at = NULL,
				    updated_at = NOW()
				WHERE id = $1
			`, depID, newAttempts, jobID, errMsg)
		} else {
			retryAt := time.Now().UTC().Add(time.Duration(newAttempts*10) * time.Second)
			_, err = tx.Exec(ctx, `
				UPDATE agent_deployments
				SET status = 'pending',
				    attempts = $2,
				    active_job_id = NULL,
				    last_job_id = $3,
				    last_error = $4,
				    next_retry_at = $5,
				    updated_at = NOW()
				WHERE id = $1
			`, depID, newAttempts, jobID, errMsg, retryAt)
		}
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetAgentDeployment(ctx, depID)
}

// HandleAgentDisconnectDeployments reconciles in-flight deployments if an endpoint disconnects (or server restarts).
// Unstarted ('queued') jobs revert to 'pending' with zero attempt penalty; interrupted ('running') jobs count as an attempt.
func (s *Store) HandleAgentDisconnectDeployments(ctx context.Context, agentID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT d.id::text, d.attempts, d.max_attempts, COALESCE(d.active_job_id::text, ''), COALESCE(j.status, '')
		FROM agent_deployments d
		LEFT JOIN jobs j ON j.id = d.active_job_id
		WHERE d.status = 'in_progress'
		  AND ($1 = '' OR d.agent_id::text = $1)
		FOR UPDATE OF d
	`, strings.TrimSpace(agentID))
	if err != nil {
		return err
	}

	type inflightRow struct {
		depID       string
		attempts    int
		maxAttempts int
		jobID       string
		jobStatus   string
	}
	var items []inflightRow
	for rows.Next() {
		var it inflightRow
		if err := rows.Scan(&it.depID, &it.attempts, &it.maxAttempts, &it.jobID, &it.jobStatus); err != nil {
			rows.Close()
			return err
		}
		items = append(items, it)
	}
	rows.Close()

	for _, it := range items {
		switch it.jobStatus {
		case "", "queued":
			if it.jobID != "" {
				_, _ = tx.Exec(ctx, `
					UPDATE jobs
					SET status = 'failed', error_message = 'endpoint went offline before installation started', completed_at = NOW()
					WHERE id = $1 AND status = 'queued'
				`, it.jobID)
			}
			_, err = tx.Exec(ctx, `
				UPDATE agent_deployments
				SET status = 'pending', active_job_id = NULL, next_retry_at = NULL, updated_at = NOW()
				WHERE id = $1
			`, it.depID)
			if err != nil {
				return err
			}

		case "running":
			msg := "endpoint disconnected while installation was running"
			if it.jobID != "" {
				_, _ = tx.Exec(ctx, `
					UPDATE jobs
					SET status = 'failed', error_message = $2, completed_at = NOW()
					WHERE id = $1 AND status = 'running'
				`, it.jobID, msg)
			}
			newAttempts := it.attempts + 1
			nextStatus := DeploymentStatusPending
			if newAttempts >= it.maxAttempts {
				nextStatus = DeploymentStatusFailed
			}
			_, err = tx.Exec(ctx, `
				UPDATE agent_deployments
				SET status = $2,
				    attempts = $3,
				    active_job_id = NULL,
				    last_error = $4,
				    next_retry_at = NULL,
				    updated_at = NOW()
				WHERE id = $1
			`, it.depID, nextStatus, newAttempts, msg)
			if err != nil {
				return err
			}

		default:
			// Job already finished prior to disconnect; reconcile state cleanly.
			_, _ = tx.Exec(ctx, `
				UPDATE agent_deployments
				SET status = CASE WHEN $2 = 'succeeded' THEN 'installed' WHEN attempts + 1 >= max_attempts THEN 'failed' ELSE 'pending' END,
				    installed_version = CASE
				        WHEN $2 = 'succeeded' AND target_version <> '' THEN target_version
				        ELSE installed_version
				    END,
				    attempts = attempts + 1,
				    active_job_id = NULL,
				    next_retry_at = NULL,
				    updated_at = NOW()
				WHERE id = $1
			`, it.depID, it.jobStatus)
		}
	}

	return tx.Commit(ctx)
}

// ListAgentsWithDueDeployments returns agent IDs that have due pending deployments and none currently in_progress.
func (s *Store) ListAgentsWithDueDeployments(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT d.agent_id::text
		FROM agent_deployments d
		WHERE d.status = 'pending'
		  AND d.attempts < d.max_attempts
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= NOW())
		  AND NOT EXISTS (
		      SELECT 1 FROM agent_deployments ip
		      WHERE ip.agent_id = d.agent_id AND ip.status = 'in_progress'
		  )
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
