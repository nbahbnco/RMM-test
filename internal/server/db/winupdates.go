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
	WUStatusPending    = "pending"
	WUStatusInProgress = "in_progress"
	WUStatusCompleted  = "completed"
	WUStatusFailed     = "failed"

	DefaultMaxWUAttempts = 3
)

// AgentUpdateState represents an endpoint's monitored Windows Update compliance posture and pending catalog.
type AgentUpdateState struct {
	AgentID          string                          `json:"agent_id"`
	OrgID            string                          `json:"org_id"`
	AgentHostname    string                          `json:"agent_hostname"`
	AgentOSVersion   string                          `json:"agent_os_version"`
	AgentOnline      bool                            `json:"agent_online"`
	HasScanned       bool                            `json:"has_scanned"`
	ScannedAt        *time.Time                      `json:"scanned_at,omitempty"`
	ComplianceStatus string                          `json:"compliance_status"` // unscanned | compliant | updates_available | security_pending | reboot_required
	RebootPending    bool                            `json:"reboot_pending"`
	PendingReasons   []string                        `json:"pending_reasons"`
	WUServiceStatus  string                          `json:"wu_service_status"`
	AUOptions        string                          `json:"au_options,omitempty"`
	LastInstallAt    *time.Time                      `json:"last_install_at,omitempty"`
	PendingCount     int                             `json:"pending_count"`
	SecurityCount    int                             `json:"security_count"`
	CriticalCount    int                             `json:"critical_count"`
	DriverCount      int                             `json:"driver_count"`
	PendingUpdates   []protocol.WinUpdateItem        `json:"pending_updates,omitempty"`
	RecentHistory    []protocol.WinUpdateHistoryItem `json:"recent_history,omitempty"`
	LastScanJobID    string                          `json:"last_scan_job_id,omitempty"`
}

// WinUpdateDeployment represents a stateful Windows Update installation policy/assignment on an endpoint.
type WinUpdateDeployment struct {
	ID             string                       `json:"id"`
	OrgID          string                       `json:"org_id"`
	AgentID        string                       `json:"agent_id"`
	AgentHostname  string                       `json:"agent_hostname,omitempty"`
	AgentOnline    bool                         `json:"agent_online"`
	Label          string                       `json:"label"`
	Spec           protocol.WinUpdateJobPayload `json:"spec"`
	Status         string                       `json:"status"` // pending | in_progress | completed | failed
	Attempts       int                          `json:"attempts"`
	MaxAttempts    int                          `json:"max_attempts"`
	InstalledCount int                          `json:"installed_count"`
	FailedCount    int                          `json:"failed_count"`
	RebootRequired bool                         `json:"reboot_required"`
	ActiveJobID    string                       `json:"active_job_id,omitempty"`
	LastJobID      string                       `json:"last_job_id,omitempty"`
	LastError      string                       `json:"last_error,omitempty"`
	NextRetryAt    *time.Time                   `json:"next_retry_at,omitempty"`
	CompletedAt    *time.Time                   `json:"completed_at,omitempty"`
	CreatedAt      time.Time                    `json:"created_at"`
	UpdatedAt      time.Time                    `json:"updated_at"`
}

func computeComplianceStatus(rep protocol.WinUpdateReportPayload) string {
	switch {
	case rep.CriticalCount > 0 || rep.SecurityCount > 0:
		return "security_pending"
	case rep.PendingCount > 0:
		return "updates_available"
	case rep.RebootPending:
		return "reboot_required"
	default:
		return "compliant"
	}
}

// UpsertAgentUpdateReport persists an agent's latest Windows Update scan / post-install inventory in PostgreSQL.
func (s *Store) UpsertAgentUpdateReport(ctx context.Context, agentID string, rep protocol.WinUpdateReportPayload) error {
	ag, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return err
	}

	if rep.ScannedAt.IsZero() {
		rep.ScannedAt = time.Now().UTC()
	}
	if rep.PendingReasons == nil {
		rep.PendingReasons = []string{}
	}
	if rep.PendingUpdates == nil {
		rep.PendingUpdates = []protocol.WinUpdateItem{}
	}
	if rep.RecentHistory == nil {
		rep.RecentHistory = []protocol.WinUpdateHistoryItem{}
	}

	reasonsJSON, _ := json.Marshal(rep.PendingReasons)
	pendingJSON, _ := json.Marshal(rep.PendingUpdates)
	historyJSON, _ := json.Marshal(rep.RecentHistory)
	comp := computeComplianceStatus(rep)

	var jobPtr *string
	if rep.TriggerJobID != "" {
		jobPtr = &rep.TriggerJobID
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO agent_update_states (
			agent_id, org_id, scanned_at, compliance_status, reboot_pending, pending_reasons,
			wu_service_status, au_options, last_install_at,
			pending_count, security_count, critical_count, driver_count,
			pending_updates, recent_history, last_scan_job_id, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, NOW())
		ON CONFLICT (agent_id) DO UPDATE
		SET scanned_at = EXCLUDED.scanned_at,
		    compliance_status = EXCLUDED.compliance_status,
		    reboot_pending = EXCLUDED.reboot_pending,
		    pending_reasons = EXCLUDED.pending_reasons,
		    wu_service_status = EXCLUDED.wu_service_status,
		    au_options = EXCLUDED.au_options,
		    last_install_at = COALESCE(EXCLUDED.last_install_at, agent_update_states.last_install_at),
		    pending_count = EXCLUDED.pending_count,
		    security_count = EXCLUDED.security_count,
		    critical_count = EXCLUDED.critical_count,
		    driver_count = EXCLUDED.driver_count,
		    pending_updates = EXCLUDED.pending_updates,
		    recent_history = EXCLUDED.recent_history,
		    last_scan_job_id = COALESCE(EXCLUDED.last_scan_job_id, agent_update_states.last_scan_job_id),
		    updated_at = NOW()
	`, ag.ID, ag.OrgID, rep.ScannedAt, comp, rep.RebootPending, reasonsJSON,
		rep.WUServiceStatus, rep.AUOptions, rep.LastInstallAt,
		rep.PendingCount, rep.SecurityCount, rep.CriticalCount, rep.DriverCount,
		pendingJSON, historyJSON, jobPtr)
	return err
}

// GetAgentUpdateState returns the full Windows Update state (including pending updates and recent history) for an agent.
func (s *Store) GetAgentUpdateState(ctx context.Context, agentID string) (*AgentUpdateState, error) {
	ag, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}

	st := &AgentUpdateState{
		AgentID:          ag.ID,
		OrgID:            ag.OrgID,
		AgentHostname:    ag.Hostname,
		AgentOSVersion:   ag.OSVersion,
		ComplianceStatus: "unscanned",
		PendingReasons:   []string{},
		PendingUpdates:   []protocol.WinUpdateItem{},
		RecentHistory:    []protocol.WinUpdateHistoryItem{},
	}

	var scannedAt time.Time
	var reasonsJSON, pendingJSON, historyJSON []byte
	err = s.pool.QueryRow(ctx, `
		SELECT scanned_at, compliance_status, reboot_pending, pending_reasons,
		       wu_service_status, au_options, last_install_at,
		       pending_count, security_count, critical_count, driver_count,
		       pending_updates, recent_history, COALESCE(last_scan_job_id::text, '')
		FROM agent_update_states
		WHERE agent_id = $1
	`, agentID).Scan(
		&scannedAt, &st.ComplianceStatus, &st.RebootPending, &reasonsJSON,
		&st.WUServiceStatus, &st.AUOptions, &st.LastInstallAt,
		&st.PendingCount, &st.SecurityCount, &st.CriticalCount, &st.DriverCount,
		&pendingJSON, &historyJSON, &st.LastScanJobID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}

	st.HasScanned = true
	st.ScannedAt = &scannedAt
	_ = json.Unmarshal(reasonsJSON, &st.PendingReasons)
	_ = json.Unmarshal(pendingJSON, &st.PendingUpdates)
	_ = json.Unmarshal(historyJSON, &st.RecentHistory)
	return st, nil
}

// ListWindowsUpdateFleetSummary returns compliance summaries for all enrolled Windows endpoints.
func (s *Store) ListWindowsUpdateFleetSummary(ctx context.Context) ([]AgentUpdateState, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.org_id::text, a.hostname, a.os_version,
		       u.scanned_at, COALESCE(u.compliance_status, 'unscanned'),
		       COALESCE(u.reboot_pending, FALSE), COALESCE(u.pending_reasons, '[]'::jsonb),
		       COALESCE(u.wu_service_status, ''), COALESCE(u.au_options, ''), u.last_install_at,
		       COALESCE(u.pending_count, 0), COALESCE(u.security_count, 0),
		       COALESCE(u.critical_count, 0), COALESCE(u.driver_count, 0),
		       COALESCE(u.last_scan_job_id::text, '')
		FROM agents a
		LEFT JOIN agent_update_states u ON u.agent_id = a.id
		WHERE LOWER(a.os) = 'windows'
		ORDER BY a.hostname ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AgentUpdateState
	for rows.Next() {
		var st AgentUpdateState
		var reasonsJSON []byte
		if err := rows.Scan(
			&st.AgentID, &st.OrgID, &st.AgentHostname, &st.AgentOSVersion,
			&st.ScannedAt, &st.ComplianceStatus,
			&st.RebootPending, &reasonsJSON,
			&st.WUServiceStatus, &st.AUOptions, &st.LastInstallAt,
			&st.PendingCount, &st.SecurityCount,
			&st.CriticalCount, &st.DriverCount,
			&st.LastScanJobID,
		); err != nil {
			return nil, err
		}
		st.HasScanned = st.ScannedAt != nil
		st.PendingReasons = []string{}
		_ = json.Unmarshal(reasonsJSON, &st.PendingReasons)
		out = append(out, st)
	}
	return out, rows.Err()
}

// Stateful Windows Update Deployments

const selectWUDeploymentCols = `
	d.id::text, d.org_id::text, d.agent_id::text, COALESCE(a.hostname, ''),
	d.label, d.spec, d.status, d.attempts, d.max_attempts,
	d.installed_count, d.failed_count, d.reboot_required,
	COALESCE(d.active_job_id::text, ''), COALESCE(d.last_job_id::text, ''),
	d.last_error, d.next_retry_at, d.completed_at, d.created_at, d.updated_at
`

func scanWinUpdateDeployment(row pgx.Row) (*WinUpdateDeployment, error) {
	var d WinUpdateDeployment
	var specJSON []byte
	err := row.Scan(
		&d.ID, &d.OrgID, &d.AgentID, &d.AgentHostname,
		&d.Label, &specJSON, &d.Status, &d.Attempts, &d.MaxAttempts,
		&d.InstalledCount, &d.FailedCount, &d.RebootRequired,
		&d.ActiveJobID, &d.LastJobID,
		&d.LastError, &d.NextRetryAt, &d.CompletedAt, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(specJSON, &d.Spec)
	return &d, nil
}

func (s *Store) CreateWinUpdateDeployment(
	ctx context.Context,
	orgID, agentID, label string,
	spec protocol.WinUpdateJobPayload,
	maxAttempts int,
) (*WinUpdateDeployment, error) {
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxWUAttempts
	}
	spec.Action = "install"
	specJSON, _ := json.Marshal(spec)
	id := uuid.NewString()

	_, err := s.pool.Exec(ctx, `
		INSERT INTO windows_update_deployments (
			id, org_id, agent_id, label, spec, status, attempts, max_attempts
		)
		VALUES ($1, $2, $3, $4, $5, 'pending', 0, $6)
	`, id, orgID, agentID, label, specJSON, maxAttempts)
	if err != nil {
		return nil, err
	}
	return s.GetWinUpdateDeployment(ctx, id)
}

func (s *Store) GetWinUpdateDeployment(ctx context.Context, id string) (*WinUpdateDeployment, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+selectWUDeploymentCols+`
		FROM windows_update_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		WHERE d.id = $1
	`, id)
	return scanWinUpdateDeployment(row)
}

func (s *Store) ListWinUpdateDeployments(ctx context.Context, agentID, statusFilter string) ([]WinUpdateDeployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+selectWUDeploymentCols+`
		FROM windows_update_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		WHERE ($1 = '' OR d.agent_id::text = $1)
		  AND ($2 = '' OR d.status = $2)
		ORDER BY d.updated_at DESC
		LIMIT 100
	`, strings.TrimSpace(agentID), strings.TrimSpace(statusFilter))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WinUpdateDeployment
	for rows.Next() {
		d, err := scanWinUpdateDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) ResetWinUpdateDeploymentForRetry(ctx context.Context, id string) (*WinUpdateDeployment, error) {
	var updatedID string
	err := s.pool.QueryRow(ctx, `
		UPDATE windows_update_deployments
		SET status = 'pending',
		    attempts = 0,
		    active_job_id = NULL,
		    last_error = '',
		    next_retry_at = NULL,
		    completed_at = NULL,
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'in_progress'
		RETURNING id::text
	`, id).Scan(&updatedID)
	if err != nil {
		return nil, err
	}
	return s.GetWinUpdateDeployment(ctx, updatedID)
}

func (s *Store) DeleteWinUpdateDeployment(ctx context.Context, id string) (*WinUpdateDeployment, error) {
	existing, err := s.GetWinUpdateDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM windows_update_deployments WHERE id = $1`, id); err != nil {
		return nil, err
	}
	return existing, nil
}

func (s *Store) ClearWinUpdateRetryWaitForAgent(ctx context.Context, agentID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE windows_update_deployments
		SET next_retry_at = NULL, updated_at = NOW()
		WHERE agent_id = $1 AND status = 'pending' AND attempts < max_attempts AND next_retry_at IS NOT NULL
	`, agentID)
	return err
}

func (s *Store) NextEligibleWinUpdateDeploymentForAgent(ctx context.Context, agentID string) (*WinUpdateDeployment, error) {
	var busy int
	err := s.pool.QueryRow(ctx, `
		SELECT 1 FROM windows_update_deployments WHERE agent_id = $1 AND status = 'in_progress' LIMIT 1
	`, agentID).Scan(&busy)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	row := s.pool.QueryRow(ctx, `
		SELECT `+selectWUDeploymentCols+`
		FROM windows_update_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		WHERE d.agent_id = $1
		  AND d.status = 'pending'
		  AND d.attempts < d.max_attempts
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= NOW())
		ORDER BY d.created_at ASC
		LIMIT 1
	`, agentID)
	d, err := scanWinUpdateDeployment(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

func (s *Store) StartWinUpdateAttemptTx(ctx context.Context, wuDepID string, expectedAttempts int, j *Job) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var busy int
	err = tx.QueryRow(ctx, `
		SELECT 1 FROM windows_update_deployments WHERE agent_id = $1 AND status = 'in_progress' FOR UPDATE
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
	j.WUDeploymentID = wuDepID

	err = tx.QueryRow(ctx, `
		INSERT INTO jobs (id, org_id, agent_id, wu_deployment_id, kind, summary, status, payload, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'queued', $7, $8)
		RETURNING created_at
	`, j.ID, j.OrgID, j.AgentID, wuDepID, j.Kind, j.Summary, j.Payload, j.ExpiresAt).Scan(&j.CreatedAt)
	if err != nil {
		return false, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE windows_update_deployments
		SET status = 'in_progress',
		    active_job_id = $2,
		    last_job_id = $2,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
		  AND status = 'pending'
		  AND attempts = $3
		  AND attempts < max_attempts
	`, wuDepID, j.ID, expectedAttempts)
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

func (s *Store) RevertUnstartedWinUpdateAttempt(ctx context.Context, wuDepID, jobID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, _ = tx.Exec(ctx, `
		UPDATE windows_update_deployments
		SET status = 'pending',
		    active_job_id = NULL,
		    last_job_id = CASE WHEN last_job_id = $2 THEN NULL ELSE last_job_id END,
		    updated_at = NOW()
		WHERE id = $1 AND active_job_id = $2
	`, wuDepID, jobID)
	_, _ = tx.Exec(ctx, `DELETE FROM jobs WHERE id = $1 AND status = 'queued'`, jobID)
	return tx.Commit(ctx)
}

func (s *Store) RecordWinUpdateAttemptResult(ctx context.Context, jobID string, res protocol.JobResultPayload) (*WinUpdateDeployment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var depID, status string
	var attempts, maxAttempts int
	err = tx.QueryRow(ctx, `
		SELECT id::text, status, attempts, max_attempts
		FROM windows_update_deployments
		WHERE active_job_id = $1
		FOR UPDATE
	`, jobID).Scan(&depID, &status, &attempts, &maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if status != WUStatusInProgress {
		return nil, nil
	}

	newAttempts := attempts + 1
	if res.Status == "succeeded" {
		_, err = tx.Exec(ctx, `
			UPDATE windows_update_deployments
			SET status = 'completed',
			    attempts = $2,
			    installed_count = installed_count + $3,
			    failed_count = $4,
			    reboot_required = $5,
			    active_job_id = NULL,
			    last_job_id = $6,
			    last_error = '',
			    next_retry_at = NULL,
			    completed_at = NOW(),
			    updated_at = NOW()
			WHERE id = $1
		`, depID, newAttempts, res.InstalledCount, res.FailedCount, res.RebootRequired, jobID)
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
				UPDATE windows_update_deployments
				SET status = 'failed',
				    attempts = $2,
				    installed_count = installed_count + $3,
				    failed_count = $4,
				    reboot_required = $5,
				    active_job_id = NULL,
				    last_job_id = $6,
				    last_error = $7,
				    next_retry_at = NULL,
				    updated_at = NOW()
				WHERE id = $1
			`, depID, newAttempts, res.InstalledCount, res.FailedCount, res.RebootRequired, jobID, errMsg)
		} else {
			retryAt := time.Now().UTC().Add(time.Duration(newAttempts*15) * time.Second)
			_, err = tx.Exec(ctx, `
				UPDATE windows_update_deployments
				SET status = 'pending',
				    attempts = $2,
				    installed_count = installed_count + $3,
				    failed_count = $4,
				    reboot_required = $5,
				    active_job_id = NULL,
				    last_job_id = $6,
				    last_error = $7,
				    next_retry_at = $8,
				    updated_at = NOW()
				WHERE id = $1
			`, depID, newAttempts, res.InstalledCount, res.FailedCount, res.RebootRequired, jobID, errMsg, retryAt)
		}
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetWinUpdateDeployment(ctx, depID)
}

func (s *Store) HandleAgentDisconnectWinUpdateDeployments(ctx context.Context, agentID string) error {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id::text, d.attempts, d.max_attempts, COALESCE(d.active_job_id::text, ''), COALESCE(j.status, '')
		FROM windows_update_deployments d
		LEFT JOIN jobs j ON j.id = d.active_job_id
		WHERE d.status = 'in_progress'
		  AND ($1 = '' OR d.agent_id::text = $1)
	`, strings.TrimSpace(agentID))
	if err != nil {
		return err
	}
	type rowItem struct {
		depID       string
		attempts    int
		maxAttempts int
		jobID       string
		jobStatus   string
	}
	var items []rowItem
	for rows.Next() {
		var it rowItem
		if err := rows.Scan(&it.depID, &it.attempts, &it.maxAttempts, &it.jobID, &it.jobStatus); err != nil {
			rows.Close()
			return err
		}
		items = append(items, it)
	}
	rows.Close()

	for _, it := range items {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			continue
		}
		if it.jobStatus == "queued" || it.jobID == "" {
			_, _ = tx.Exec(ctx, `
				UPDATE windows_update_deployments
				SET status = 'pending', active_job_id = NULL, updated_at = NOW()
				WHERE id = $1 AND status = 'in_progress'
			`, it.depID)
			if it.jobID != "" {
				_, _ = tx.Exec(ctx, `DELETE FROM jobs WHERE id = $1 AND status = 'queued'`, it.jobID)
			}
		} else if it.jobStatus == "running" {
			// Note: if the endpoint intentionally rebooted during a Windows Update install, count as an interrupted attempt
			// and verify remaining updates on next connection.
			newAttempts := it.attempts + 1
			nextStatus := WUStatusPending
			if newAttempts >= it.maxAttempts {
				nextStatus = WUStatusFailed
			}
			msg := fmt.Sprintf("endpoint disconnected or rebooted during Windows Update installation (attempt %d/%d)", newAttempts, it.maxAttempts)
			_, _ = tx.Exec(ctx, `
				UPDATE jobs SET status = 'failed', error_message = $2, completed_at = NOW()
				WHERE id = $1 AND status = 'running'
			`, it.jobID, msg)
			_, _ = tx.Exec(ctx, `
				UPDATE windows_update_deployments
				SET status = $2, attempts = $3, active_job_id = NULL, last_error = $4, next_retry_at = NULL, updated_at = NOW()
				WHERE id = $1 AND status = 'in_progress'
			`, it.depID, nextStatus, newAttempts, msg)
		} else {
			_, _ = tx.Exec(ctx, `
				UPDATE windows_update_deployments
				SET status = 'pending', active_job_id = NULL, updated_at = NOW()
				WHERE id = $1 AND status = 'in_progress'
			`, it.depID)
		}
		_ = tx.Commit(ctx)
	}
	return nil
}

func (s *Store) ListAgentsWithDueWinUpdateDeployments(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT d.agent_id::text
		FROM windows_update_deployments d
		WHERE d.status = 'pending'
		  AND d.attempts < d.max_attempts
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= NOW())
		  AND NOT EXISTS (
		      SELECT 1 FROM windows_update_deployments d2
		      WHERE d2.agent_id = d.agent_id AND d2.status = 'in_progress'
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
