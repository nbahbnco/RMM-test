package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/admx"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

const (
	RegStatusPending    = "pending"
	RegStatusInProgress = "in_progress"
	RegStatusApplied    = "applied"
	RegStatusFailed     = "failed"

	RegModuleBaseline = "baseline"
	RegModuleADMX     = "admx"
	RegModuleRegistry = "registry"

	DefaultMaxRegAttempts = 3
)

// NormalizeRegistryModule clamps a module name to one of baseline | admx | registry.
func NormalizeRegistryModule(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case RegModuleBaseline:
		return RegModuleBaseline
	case RegModuleRegistry:
		return RegModuleRegistry
	default:
		return RegModuleADMX
	}
}

// CustomADMXTemplate represents an uploaded .admx + .adml bundle stored in PostgreSQL.
type CustomADMXTemplate struct {
	Slug      string    `json:"slug"`
	OrgID     string    `json:"org_id,omitempty"`
	Name      string    `json:"name"`
	Vendor    string    `json:"vendor"`
	ADMXXML   string    `json:"admx_xml"`
	ADMLXML   string    `json:"adml_xml"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RegistryPolicy represents a saved reusable Security Baseline, ADMX profile, or Registry Key pack.
type RegistryPolicy struct {
	ID             string                       `json:"id"`
	OrgID          string                       `json:"org_id,omitempty"`
	Module         string                       `json:"module"` // baseline | admx | registry
	Name           string                       `json:"name"`
	Description    string                       `json:"description"`
	ConfigJSON     json.RawMessage              `json:"config_json,omitempty"`
	ADMXSelections []admx.PolicySelection       `json:"admx_selections"`
	CustomOps      []protocol.RegistryOperation `json:"custom_ops"`
	CompiledOps    []protocol.RegistryOperation `json:"compiled_ops"`
	CreatedAt      time.Time                    `json:"created_at"`
	UpdatedAt      time.Time                    `json:"updated_at"`
}

// RegistryDeployment represents a stateful per-endpoint Baseline / ADMX / Registry rollout with 3-attempt bounded retry.
type RegistryDeployment struct {
	ID            string                       `json:"id"`
	OrgID         string                       `json:"org_id"`
	AgentID       string                       `json:"agent_id"`
	AgentHostname string                       `json:"agent_hostname,omitempty"`
	AgentOnline   bool                         `json:"agent_online"`
	PolicyID      string                       `json:"policy_id,omitempty"`
	Module        string                       `json:"module"` // baseline | admx | registry
	Label         string                       `json:"label"`
	Operations    []protocol.RegistryOperation `json:"operations"`
	Status        string                       `json:"status"` // pending | in_progress | applied | failed
	Attempts      int                          `json:"attempts"`
	MaxAttempts   int                          `json:"max_attempts"`
	AppliedCount  int                          `json:"applied_count"`
	FailedCount   int                          `json:"failed_count"`
	ActiveJobID   string                       `json:"active_job_id,omitempty"`
	LastJobID     string                       `json:"last_job_id,omitempty"`
	LastError     string                       `json:"last_error,omitempty"`
	NextRetryAt   *time.Time                   `json:"next_retry_at,omitempty"`
	AppliedAt     *time.Time                   `json:"applied_at,omitempty"`
	CreatedAt     time.Time                    `json:"created_at"`
	UpdatedAt     time.Time                    `json:"updated_at"`
}

// Custom ADMX Templates

func (s *Store) ListCustomADMXTemplates(ctx context.Context) ([]CustomADMXTemplate, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, COALESCE(org_id::text, ''), name, vendor, admx_xml, adml_xml, created_at, updated_at
		FROM admx_templates
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []CustomADMXTemplate
	for rows.Next() {
		var t CustomADMXTemplate
		if err := rows.Scan(&t.Slug, &t.OrgID, &t.Name, &t.Vendor, &t.ADMXXML, &t.ADMLXML, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) UpsertCustomADMXTemplate(ctx context.Context, orgID, slug, name, vendor, admxXML, admlXML string) (*CustomADMXTemplate, error) {
	var t CustomADMXTemplate
	orgPtr := s.resolveOptionalOrgID(ctx, orgID)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO admx_templates (slug, org_id, name, vendor, admx_xml, adml_xml)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (slug) DO UPDATE
		SET name = EXCLUDED.name,
		    vendor = EXCLUDED.vendor,
		    admx_xml = EXCLUDED.admx_xml,
		    adml_xml = EXCLUDED.adml_xml,
		    updated_at = NOW()
		RETURNING slug, COALESCE(org_id::text, ''), name, vendor, admx_xml, adml_xml, created_at, updated_at
	`, slug, orgPtr, name, vendor, admxXML, admlXML).
		Scan(&t.Slug, &t.OrgID, &t.Name, &t.Vendor, &t.ADMXXML, &t.ADMLXML, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) DeleteCustomADMXTemplate(ctx context.Context, slug string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM admx_templates WHERE slug = $1`, slug)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// Saved Registry & ADMX Policy Profiles

func (s *Store) SaveRegistryPolicy(ctx context.Context, p *RegistryPolicy) error {
	if p.ADMXSelections == nil {
		p.ADMXSelections = []admx.PolicySelection{}
	}
	if p.CustomOps == nil {
		p.CustomOps = []protocol.RegistryOperation{}
	}
	if p.CompiledOps == nil {
		p.CompiledOps = []protocol.RegistryOperation{}
	}
	if strings.TrimSpace(p.Module) == "" {
		if len(p.ADMXSelections) == 0 && len(p.CustomOps) > 0 {
			p.Module = RegModuleRegistry
		} else {
			p.Module = RegModuleADMX
		}
	} else {
		p.Module = NormalizeRegistryModule(p.Module)
	}
	cfgJSON := []byte(strings.TrimSpace(string(p.ConfigJSON)))
	if len(cfgJSON) == 0 || !json.Valid(cfgJSON) {
		cfgJSON = []byte("{}")
	}
	p.ConfigJSON = json.RawMessage(cfgJSON)

	orgPtr := s.resolveOptionalOrgID(ctx, p.OrgID)
	if orgPtr == nil {
		p.OrgID = ""
	} else {
		p.OrgID = *orgPtr
	}
	selJSON, _ := json.Marshal(p.ADMXSelections)
	custJSON, _ := json.Marshal(p.CustomOps)
	compJSON, _ := json.Marshal(p.CompiledOps)

	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO registry_policies (id, org_id, module, name, description, config_json, admx_selections, custom_ops, compiled_ops)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE
		SET module = EXCLUDED.module,
		    name = EXCLUDED.name,
		    description = EXCLUDED.description,
		    config_json = EXCLUDED.config_json,
		    admx_selections = EXCLUDED.admx_selections,
		    custom_ops = EXCLUDED.custom_ops,
		    compiled_ops = EXCLUDED.compiled_ops,
		    updated_at = NOW()
		RETURNING created_at, updated_at
	`, p.ID, orgPtr, p.Module, p.Name, p.Description, cfgJSON, selJSON, custJSON, compJSON).Scan(&p.CreatedAt, &p.UpdatedAt)
}

func (s *Store) GetRegistryPolicy(ctx context.Context, id string) (*RegistryPolicy, error) {
	var p RegistryPolicy
	var cfgJSON, selJSON, custJSON, compJSON []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, COALESCE(org_id::text, ''), module, name, description, config_json, admx_selections, custom_ops, compiled_ops, created_at, updated_at
		FROM registry_policies
		WHERE id = $1
	`, id).Scan(&p.ID, &p.OrgID, &p.Module, &p.Name, &p.Description, &cfgJSON, &selJSON, &custJSON, &compJSON, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	p.ConfigJSON = json.RawMessage(cfgJSON)
	_ = json.Unmarshal(selJSON, &p.ADMXSelections)
	_ = json.Unmarshal(custJSON, &p.CustomOps)
	_ = json.Unmarshal(compJSON, &p.CompiledOps)
	return &p, nil
}

func (s *Store) ListRegistryPolicies(ctx context.Context) ([]RegistryPolicy, error) {
	return s.ListRegistryPoliciesFiltered(ctx, "")
}

func (s *Store) ListRegistryPoliciesFiltered(ctx context.Context, moduleFilter string) ([]RegistryPolicy, error) {
	mod := strings.ToLower(strings.TrimSpace(moduleFilter))
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, COALESCE(org_id::text, ''), module, name, description, config_json, admx_selections, custom_ops, compiled_ops, created_at, updated_at
		FROM registry_policies
		WHERE ($1 = '' OR module = $1)
		ORDER BY updated_at DESC
	`, mod)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RegistryPolicy
	for rows.Next() {
		var p RegistryPolicy
		var cfgJSON, selJSON, custJSON, compJSON []byte
		if err := rows.Scan(&p.ID, &p.OrgID, &p.Module, &p.Name, &p.Description, &cfgJSON, &selJSON, &custJSON, &compJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.ConfigJSON = json.RawMessage(cfgJSON)
		_ = json.Unmarshal(selJSON, &p.ADMXSelections)
		_ = json.Unmarshal(custJSON, &p.CustomOps)
		_ = json.Unmarshal(compJSON, &p.CompiledOps)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) DeleteRegistryPolicy(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM registry_policies WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// Stateful Registry / ADMX Deployments

const selectRegDeploymentCols = `
	d.id::text, d.org_id::text, d.agent_id::text, COALESCE(a.hostname, ''),
	COALESCE(d.policy_id::text, ''), d.module, d.label, d.operations, d.status, d.attempts, d.max_attempts,
	d.applied_count, d.failed_count,
	COALESCE(d.active_job_id::text, ''), COALESCE(d.last_job_id::text, ''),
	d.last_error, d.next_retry_at, d.applied_at, d.created_at, d.updated_at
`

func scanRegistryDeployment(row pgx.Row) (*RegistryDeployment, error) {
	var d RegistryDeployment
	var opsJSON []byte
	err := row.Scan(
		&d.ID, &d.OrgID, &d.AgentID, &d.AgentHostname,
		&d.PolicyID, &d.Module, &d.Label, &opsJSON, &d.Status, &d.Attempts, &d.MaxAttempts,
		&d.AppliedCount, &d.FailedCount,
		&d.ActiveJobID, &d.LastJobID,
		&d.LastError, &d.NextRetryAt, &d.AppliedAt, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(opsJSON, &d.Operations)
	return &d, nil
}

func (s *Store) CreateRegistryDeployment(
	ctx context.Context,
	orgID, agentID, policyID, label string,
	ops []protocol.RegistryOperation,
	maxAttempts int,
) (*RegistryDeployment, error) {
	return s.CreateRegistryDeploymentWithModule(ctx, orgID, agentID, policyID, RegModuleADMX, label, ops, maxAttempts)
}

func (s *Store) CreateRegistryDeploymentWithModule(
	ctx context.Context,
	orgID, agentID, policyID, module, label string,
	ops []protocol.RegistryOperation,
	maxAttempts int,
) (*RegistryDeployment, error) {
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxRegAttempts
	}
	mod := NormalizeRegistryModule(module)
	opsJSON, _ := json.Marshal(ops)
	id := uuid.NewString()
	var polPtr *string
	if strings.TrimSpace(policyID) != "" {
		polPtr = &policyID
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO registry_deployments (
			id, org_id, agent_id, policy_id, module, label, operations, status, attempts, max_attempts
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', 0, $8)
	`, id, orgID, agentID, polPtr, mod, label, opsJSON, maxAttempts)
	if err != nil {
		return nil, err
	}
	return s.GetRegistryDeployment(ctx, id)
}

func (s *Store) GetRegistryDeployment(ctx context.Context, id string) (*RegistryDeployment, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+selectRegDeploymentCols+`
		FROM registry_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		WHERE d.id = $1
	`, id)
	return scanRegistryDeployment(row)
}

func (s *Store) ListRegistryDeployments(ctx context.Context, agentID, statusFilter string) ([]RegistryDeployment, error) {
	return s.ListRegistryDeploymentsFiltered(ctx, agentID, statusFilter, "")
}

func (s *Store) ListRegistryDeploymentsFiltered(ctx context.Context, agentID, statusFilter, moduleFilter string) ([]RegistryDeployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+selectRegDeploymentCols+`
		FROM registry_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		WHERE ($1 = '' OR d.agent_id::text = $1)
		  AND ($2 = '' OR d.status = $2)
		  AND ($3 = '' OR d.module = $3)
		ORDER BY d.updated_at DESC
		LIMIT 150
	`, strings.TrimSpace(agentID), strings.TrimSpace(statusFilter), strings.ToLower(strings.TrimSpace(moduleFilter)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RegistryDeployment
	for rows.Next() {
		d, err := scanRegistryDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) ResetRegistryDeploymentForRetry(ctx context.Context, id string) (*RegistryDeployment, error) {
	var updatedID string
	err := s.pool.QueryRow(ctx, `
		UPDATE registry_deployments
		SET status = 'pending',
		    attempts = 0,
		    active_job_id = NULL,
		    last_error = '',
		    next_retry_at = NULL,
		    applied_at = NULL,
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'in_progress'
		RETURNING id::text
	`, id).Scan(&updatedID)
	if err != nil {
		return nil, err
	}
	return s.GetRegistryDeployment(ctx, updatedID)
}

func (s *Store) DeleteRegistryDeployment(ctx context.Context, id string) (*RegistryDeployment, error) {
	existing, err := s.GetRegistryDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM registry_deployments WHERE id = $1`, id); err != nil {
		return nil, err
	}
	return existing, nil
}

func (s *Store) ClearRegistryRetryWaitForAgent(ctx context.Context, agentID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE registry_deployments
		SET next_retry_at = NULL, updated_at = NOW()
		WHERE agent_id = $1 AND status = 'pending' AND attempts < max_attempts AND next_retry_at IS NOT NULL
	`, agentID)
	return err
}

func (s *Store) NextEligibleRegistryDeploymentForAgent(ctx context.Context, agentID string) (*RegistryDeployment, error) {
	var busy int
	err := s.pool.QueryRow(ctx, `
		SELECT 1 FROM registry_deployments WHERE agent_id = $1 AND status = 'in_progress' LIMIT 1
	`, agentID).Scan(&busy)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	row := s.pool.QueryRow(ctx, `
		SELECT `+selectRegDeploymentCols+`
		FROM registry_deployments d
		LEFT JOIN agents a ON a.id = d.agent_id
		WHERE d.agent_id = $1
		  AND d.status = 'pending'
		  AND d.attempts < d.max_attempts
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= NOW())
		ORDER BY d.created_at ASC
		LIMIT 1
	`, agentID)
	d, err := scanRegistryDeployment(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

func (s *Store) StartRegistryAttemptTx(ctx context.Context, regDepID string, expectedAttempts int, j *Job) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var busy int
	err = tx.QueryRow(ctx, `
		SELECT 1 FROM registry_deployments WHERE agent_id = $1 AND status = 'in_progress' FOR UPDATE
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
	j.RegDeploymentID = regDepID

	err = tx.QueryRow(ctx, `
		INSERT INTO jobs (id, org_id, agent_id, reg_deployment_id, kind, summary, status, payload, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'queued', $7, $8)
		RETURNING created_at
	`, j.ID, j.OrgID, j.AgentID, regDepID, j.Kind, j.Summary, j.Payload, j.ExpiresAt).Scan(&j.CreatedAt)
	if err != nil {
		return false, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE registry_deployments
		SET status = 'in_progress',
		    active_job_id = $2,
		    last_job_id = $2,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
		  AND status = 'pending'
		  AND attempts = $3
		  AND attempts < max_attempts
	`, regDepID, j.ID, expectedAttempts)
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

func (s *Store) RevertUnstartedRegistryAttempt(ctx context.Context, regDepID, jobID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, _ = tx.Exec(ctx, `
		UPDATE registry_deployments
		SET status = 'pending',
		    active_job_id = NULL,
		    last_job_id = CASE WHEN last_job_id = $2 THEN NULL ELSE last_job_id END,
		    updated_at = NOW()
		WHERE id = $1 AND active_job_id = $2
	`, regDepID, jobID)
	_, _ = tx.Exec(ctx, `DELETE FROM jobs WHERE id = $1 AND status = 'queued'`, jobID)
	return tx.Commit(ctx)
}

func (s *Store) RecordRegistryAttemptResult(ctx context.Context, jobID string, res protocol.JobResultPayload) (*RegistryDeployment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var depID, status string
	var attempts, maxAttempts int
	err = tx.QueryRow(ctx, `
		SELECT id::text, status, attempts, max_attempts
		FROM registry_deployments
		WHERE active_job_id = $1
		FOR UPDATE
	`, jobID).Scan(&depID, &status, &attempts, &maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if status != RegStatusInProgress {
		return nil, nil
	}

	newAttempts := attempts + 1
	if res.Status == "succeeded" {
		_, err = tx.Exec(ctx, `
			UPDATE registry_deployments
			SET status = 'applied',
			    attempts = $2,
			    applied_count = $3,
			    failed_count = $4,
			    active_job_id = NULL,
			    last_job_id = $5,
			    last_error = '',
			    next_retry_at = NULL,
			    applied_at = NOW(),
			    updated_at = NOW()
			WHERE id = $1
		`, depID, newAttempts, res.InstalledCount, res.FailedCount, jobID)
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
				UPDATE registry_deployments
				SET status = 'failed',
				    attempts = $2,
				    applied_count = $3,
				    failed_count = $4,
				    active_job_id = NULL,
				    last_job_id = $5,
				    last_error = $6,
				    next_retry_at = NULL,
				    updated_at = NOW()
				WHERE id = $1
			`, depID, newAttempts, res.InstalledCount, res.FailedCount, jobID, errMsg)
		} else {
			retryAt := time.Now().UTC().Add(time.Duration(newAttempts*10) * time.Second)
			_, err = tx.Exec(ctx, `
				UPDATE registry_deployments
				SET status = 'pending',
				    attempts = $2,
				    applied_count = $3,
				    failed_count = $4,
				    active_job_id = NULL,
				    last_job_id = $5,
				    last_error = $6,
				    next_retry_at = $7,
				    updated_at = NOW()
				WHERE id = $1
			`, depID, newAttempts, res.InstalledCount, res.FailedCount, jobID, errMsg, retryAt)
		}
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetRegistryDeployment(ctx, depID)
}

func (s *Store) HandleAgentDisconnectRegistryDeployments(ctx context.Context, agentID string) error {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id::text, d.attempts, d.max_attempts, COALESCE(d.active_job_id::text, ''), COALESCE(j.status, '')
		FROM registry_deployments d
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
				UPDATE registry_deployments
				SET status = 'pending', active_job_id = NULL, updated_at = NOW()
				WHERE id = $1 AND status = 'in_progress'
			`, it.depID)
			if it.jobID != "" {
				_, _ = tx.Exec(ctx, `DELETE FROM jobs WHERE id = $1 AND status = 'queued'`, it.jobID)
			}
		} else if it.jobStatus == "running" {
			newAttempts := it.attempts + 1
			nextStatus := RegStatusPending
			if newAttempts >= it.maxAttempts {
				nextStatus = RegStatusFailed
			}
			msg := fmt.Sprintf("endpoint disconnected during registry policy apply (attempt %d/%d)", newAttempts, it.maxAttempts)
			_, _ = tx.Exec(ctx, `
				UPDATE jobs SET status = 'failed', error_message = $2, completed_at = NOW()
				WHERE id = $1 AND status = 'running'
			`, it.jobID, msg)
			_, _ = tx.Exec(ctx, `
				UPDATE registry_deployments
				SET status = $2, attempts = $3, active_job_id = NULL, last_error = $4, next_retry_at = NULL, updated_at = NOW()
				WHERE id = $1 AND status = 'in_progress'
			`, it.depID, nextStatus, newAttempts, msg)
		} else {
			_, _ = tx.Exec(ctx, `
				UPDATE registry_deployments
				SET status = 'pending', active_job_id = NULL, updated_at = NOW()
				WHERE id = $1 AND status = 'in_progress'
			`, it.depID)
		}
		_ = tx.Commit(ctx)
	}
	return nil
}

func (s *Store) ListAgentsWithDueRegistryDeployments(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT d.agent_id::text
		FROM registry_deployments d
		WHERE d.status = 'pending'
		  AND d.attempts < d.max_attempts
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= NOW())
		  AND NOT EXISTS (
		      SELECT 1 FROM registry_deployments d2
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
