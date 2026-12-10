package db

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

type ADConnectorCandidate struct {
	AgentID            string `json:"agent_id"`
	Hostname           string `json:"hostname"`
	OSVersion          string `json:"os_version"`
	DomainName         string `json:"domain_name"`
	DomainRole         string `json:"domain_role"`
	IsDomainController bool   `json:"is_domain_controller"`
	DomainJoined       bool   `json:"domain_joined"`
	Online             bool   `json:"online"`
}

type TenantADConfig struct {
	OrgID                string                 `json:"org_id"`
	OrgName              string                 `json:"org_name,omitempty"`
	ConnectorAgentID     string                 `json:"connector_agent_id,omitempty"`
	ConnectorHostname    string                 `json:"connector_hostname,omitempty"`
	Enabled              bool                   `json:"enabled"`
	ADStatus             string                 `json:"ad_status"`
	DomainName           string                 `json:"domain_name"`
	ForestName           string                 `json:"forest_name"`
	DomainDN             string                 `json:"domain_dn"`
	SiteName             string                 `json:"site_name"`
	JITOUDN              string                 `json:"jit_ou_dn"`
	AccountPrefix        string                 `json:"account_prefix"`
	DefaultTTLMinutes    int                    `json:"default_ttl_minutes"`
	MaxTTLMinutes        int                    `json:"max_ttl_minutes"`
	ExpiryAction         string                 `json:"expiry_action"`
	RequireTier0Approval bool                   `json:"require_tier0_approval"`
	RestrictWorkstations bool                   `json:"restrict_workstations"`
	AllowedGroups        []string               `json:"allowed_groups"`
	DiscoveredDCs        []string               `json:"discovered_dcs"`
	DiscoveredOUs        []string               `json:"discovered_ous"`
	DiscoveredGroups     []string               `json:"discovered_groups"`
	LastDiscoveryJobID   string                 `json:"last_discovery_job_id,omitempty"`
	LastDiscoveryError   string                 `json:"last_discovery_error,omitempty"`
	LastDiscoveredAt     *time.Time             `json:"last_discovered_at,omitempty"`
	Candidates           []ADConnectorCandidate `json:"candidates,omitempty"`
	CreatedAt            time.Time              `json:"created_at"`
	UpdatedAt            time.Time              `json:"updated_at"`
}

type JITADSession struct {
	ID                   string     `json:"id"`
	OrgID                string     `json:"org_id"`
	OrgName              string     `json:"org_name,omitempty"`
	ConnectorAgentID     string     `json:"connector_agent_id,omitempty"`
	ConnectorHostname    string     `json:"connector_hostname,omitempty"`
	RequesterID          string     `json:"requester_id,omitempty"`
	RequesterActor       string     `json:"requester_actor"`
	ApproverID           string     `json:"approver_id,omitempty"`
	ApproverActor        string     `json:"approver_actor,omitempty"`
	RevokedBy            string     `json:"revoked_by,omitempty"`
	Reason               string     `json:"reason"`
	SAMAccountName       string     `json:"sam_account_name"`
	UserPrincipalName    string     `json:"user_principal_name"`
	DomainName           string     `json:"domain_name"`
	OUDN                 string     `json:"ou_dn"`
	ADDistinguishedName  string     `json:"ad_distinguished_name,omitempty"`
	ADObjectGUID         string     `json:"ad_object_guid,omitempty"`
	ADSID                string     `json:"ad_sid,omitempty"`
	RolePreset           string     `json:"role_preset,omitempty"`
	Groups               []string   `json:"groups"`
	IsTier0              bool       `json:"is_tier0"`
	TargetAgentIDs       []string   `json:"target_agent_ids"`
	TargetWorkstations   []string   `json:"target_workstations"`
	RestrictWorkstations bool       `json:"restrict_workstations"`
	ExpiryAction         string     `json:"expiry_action"`
	Status               string     `json:"status"`
	TTLMinutes           int        `json:"ttl_minutes"`
	ExpiresAt            time.Time  `json:"expires_at"`
	ProvisionJobID       string     `json:"provision_job_id,omitempty"`
	RevokeJobID          string     `json:"revoke_job_id,omitempty"`
	LastError            string     `json:"last_error,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	ProvisionedAt        *time.Time `json:"provisioned_at,omitempty"`
	RevokedAt            *time.Time `json:"revoked_at,omitempty"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

func defaultTenantADConfig(orgID, orgName string) TenantADConfig {
	return TenantADConfig{
		OrgID:                orgID,
		OrgName:              orgName,
		Enabled:              true,
		ADStatus:             "not_detected",
		AccountPrefix:        "rmm-jit-",
		DefaultTTLMinutes:    60,
		MaxTTLMinutes:        480,
		ExpiryAction:         "delete",
		RequireTier0Approval: true,
		RestrictWorkstations: false,
		AllowedGroups:        []string{"Remote Desktop Users", "Server Operators", "DNSAdmins", "DHCP Administrators", "Backup Operators", "Domain Admins"},
		DiscoveredDCs:        []string{},
		DiscoveredOUs:        []string{},
		DiscoveredGroups:     []string{},
		Candidates:           []ADConnectorCandidate{},
	}
}

// RecordDetectedADFromInventory automatically records Active Directory presence for a tenant when
// a Domain Controller or domain-joined agent reports inventory.
func (s *Store) RecordDetectedADFromInventory(ctx context.Context, orgID, agentID string, hw protocol.HardwareInfo) {
	if orgID == "" || (!hw.IsDomainController && !hw.DomainJoined) {
		return
	}
	domainName := strings.TrimSpace(hw.DomainOrWorkgroup)
	if domainName == "" {
		return
	}
	var connPtr *string
	if hw.IsDomainController {
		connPtr = &agentID
	}
	jitOU := ""
	if strings.TrimSpace(hw.ADDomainDN) != "" {
		jitOU = "OU=RMM-JIT-Users," + strings.TrimSpace(hw.ADDomainDN)
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO tenant_ad_configs (
			org_id, connector_agent_id, ad_status, domain_name, forest_name, domain_dn, site_name, jit_ou_dn
		) VALUES ($1, $2, 'detected', $3, $4, $5, $6, $7)
		ON CONFLICT (org_id) DO UPDATE SET
			connector_agent_id = COALESCE(tenant_ad_configs.connector_agent_id, EXCLUDED.connector_agent_id),
			ad_status = CASE WHEN tenant_ad_configs.ad_status = 'not_detected' THEN 'detected' ELSE tenant_ad_configs.ad_status END,
			domain_name = CASE WHEN tenant_ad_configs.domain_name = '' THEN EXCLUDED.domain_name ELSE tenant_ad_configs.domain_name END,
			forest_name = CASE WHEN tenant_ad_configs.forest_name = '' THEN EXCLUDED.forest_name ELSE tenant_ad_configs.forest_name END,
			domain_dn = CASE WHEN tenant_ad_configs.domain_dn = '' THEN EXCLUDED.domain_dn ELSE tenant_ad_configs.domain_dn END,
			site_name = CASE WHEN tenant_ad_configs.site_name = '' THEN EXCLUDED.site_name ELSE tenant_ad_configs.site_name END,
			jit_ou_dn = CASE WHEN tenant_ad_configs.jit_ou_dn = '' THEN EXCLUDED.jit_ou_dn ELSE tenant_ad_configs.jit_ou_dn END,
			updated_at = NOW()
	`, orgID, connPtr, domainName, strings.TrimSpace(hw.ADForestName), strings.TrimSpace(hw.ADDomainDN), strings.TrimSpace(hw.ADSiteName), jitOU)
}

func (s *Store) ListADConnectorCandidates(ctx context.Context, orgID string) ([]ADConnectorCandidate, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.hostname, a.os_version,
		       COALESCE(i.domain_name, ''), COALESCE(i.domain_role, ''),
		       COALESCE(i.is_domain_controller, FALSE), COALESCE(i.domain_joined, FALSE)
		FROM agents a
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		WHERE a.org_id = $1 AND LOWER(a.os) = 'windows'
		ORDER BY COALESCE(i.is_domain_controller, FALSE) DESC, COALESCE(i.domain_joined, FALSE) DESC, a.hostname ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ADConnectorCandidate{}
	for rows.Next() {
		var c ADConnectorCandidate
		if err := rows.Scan(&c.AgentID, &c.Hostname, &c.OSVersion, &c.DomainName, &c.DomainRole, &c.IsDomainController, &c.DomainJoined); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanTenantADConfig(row pgx.Row) (*TenantADConfig, error) {
	var c TenantADConfig
	var connID, connHost, lastJobID *string
	var allowedB, dcsB, ousB, grpsB []byte
	err := row.Scan(
		&c.OrgID, &c.OrgName, &connID, &connHost, &c.Enabled, &c.ADStatus,
		&c.DomainName, &c.ForestName, &c.DomainDN, &c.SiteName, &c.JITOUDN,
		&c.AccountPrefix, &c.DefaultTTLMinutes, &c.MaxTTLMinutes, &c.ExpiryAction,
		&c.RequireTier0Approval, &c.RestrictWorkstations,
		&allowedB, &dcsB, &ousB, &grpsB,
		&lastJobID, &c.LastDiscoveryError, &c.LastDiscoveredAt, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if connID != nil {
		c.ConnectorAgentID = *connID
	}
	if connHost != nil {
		c.ConnectorHostname = *connHost
	}
	if lastJobID != nil {
		c.LastDiscoveryJobID = *lastJobID
	}
	_ = json.Unmarshal(allowedB, &c.AllowedGroups)
	_ = json.Unmarshal(dcsB, &c.DiscoveredDCs)
	_ = json.Unmarshal(ousB, &c.DiscoveredOUs)
	_ = json.Unmarshal(grpsB, &c.DiscoveredGroups)
	if c.AllowedGroups == nil {
		c.AllowedGroups = []string{}
	}
	if c.DiscoveredDCs == nil {
		c.DiscoveredDCs = []string{}
	}
	if c.DiscoveredOUs == nil {
		c.DiscoveredOUs = []string{}
	}
	if c.DiscoveredGroups == nil {
		c.DiscoveredGroups = []string{}
	}
	return &c, nil
}

const tenantADSelect = `
	SELECT c.org_id, o.name, c.connector_agent_id::text, a.hostname, c.enabled, c.ad_status,
	       c.domain_name, c.forest_name, c.domain_dn, c.site_name, c.jit_ou_dn,
	       c.account_prefix, c.default_ttl_minutes, c.max_ttl_minutes, c.expiry_action,
	       c.require_tier0_approval, c.restrict_workstations,
	       c.allowed_groups, c.discovered_dcs, c.discovered_ous, c.discovered_groups,
	       c.last_discovery_job_id::text, c.last_discovery_error, c.last_discovered_at, c.created_at, c.updated_at
	FROM tenant_ad_configs c
	JOIN organizations o ON o.id = c.org_id
	LEFT JOIN agents a ON a.id = c.connector_agent_id
`

func (s *Store) GetTenantADConfig(ctx context.Context, orgID string) (*TenantADConfig, error) {
	cfg, err := scanTenantADConfig(s.pool.QueryRow(ctx, tenantADSelect+` WHERE c.org_id = $1`, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		var orgName string
		if oErr := s.pool.QueryRow(ctx, `SELECT name FROM organizations WHERE id = $1`, orgID).Scan(&orgName); oErr != nil {
			return nil, oErr
		}
		def := defaultTenantADConfig(orgID, orgName)
		def.Candidates, _ = s.ListADConnectorCandidates(ctx, orgID)
		return &def, nil
	}
	if err != nil {
		return nil, err
	}
	cfg.Candidates, _ = s.ListADConnectorCandidates(ctx, orgID)
	return cfg, nil
}

func (s *Store) ListTenantADConfigs(ctx context.Context) ([]TenantADConfig, error) {
	orgs, err := s.ListOrganizations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TenantADConfig, 0, len(orgs))
	for _, o := range orgs {
		cfg, err := s.GetTenantADConfig(ctx, o.ID)
		if err != nil {
			continue
		}
		out = append(out, *cfg)
	}
	return out, nil
}

func (s *Store) UpsertTenantADConfig(ctx context.Context, cfg TenantADConfig) (*TenantADConfig, error) {
	if cfg.OrgID == "" {
		return nil, errors.New("org_id is required")
	}
	if strings.TrimSpace(cfg.AccountPrefix) == "" {
		cfg.AccountPrefix = "rmm-jit-"
	}
	if cfg.DefaultTTLMinutes < 5 {
		cfg.DefaultTTLMinutes = 60
	}
	if cfg.MaxTTLMinutes < cfg.DefaultTTLMinutes {
		cfg.MaxTTLMinutes = cfg.DefaultTTLMinutes
	}
	if cfg.MaxTTLMinutes > 1440 {
		cfg.MaxTTLMinutes = 1440
	}
	if cfg.ExpiryAction != "disable" {
		cfg.ExpiryAction = "delete"
	}
	if cfg.ADStatus == "" {
		cfg.ADStatus = "not_detected"
	}
	var connPtr *string
	if strings.TrimSpace(cfg.ConnectorAgentID) != "" {
		id := strings.TrimSpace(cfg.ConnectorAgentID)
		// Ensure connector agent belongs to the same tenant org
		var agOrg string
		if err := s.pool.QueryRow(ctx, `SELECT org_id FROM agents WHERE id = $1`, id).Scan(&agOrg); err != nil {
			return nil, errors.New("connector_agent_id not found")
		}
		if agOrg != cfg.OrgID {
			return nil, errors.New("connector_agent_id must belong to the same organization")
		}
		connPtr = &id
	}
	allowedB, _ := json.Marshal(cleanStringSlice(cfg.AllowedGroups))

	_, err := s.pool.Exec(ctx, `
		INSERT INTO tenant_ad_configs (
			org_id, connector_agent_id, enabled, ad_status,
			domain_name, forest_name, domain_dn, site_name, jit_ou_dn,
			account_prefix, default_ttl_minutes, max_ttl_minutes, expiry_action,
			require_tier0_approval, restrict_workstations, allowed_groups, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,NOW())
		ON CONFLICT (org_id) DO UPDATE SET
			connector_agent_id     = EXCLUDED.connector_agent_id,
			enabled                = EXCLUDED.enabled,
			domain_name            = CASE WHEN EXCLUDED.domain_name <> '' THEN EXCLUDED.domain_name ELSE tenant_ad_configs.domain_name END,
			forest_name            = CASE WHEN EXCLUDED.forest_name <> '' THEN EXCLUDED.forest_name ELSE tenant_ad_configs.forest_name END,
			domain_dn              = CASE WHEN EXCLUDED.domain_dn <> '' THEN EXCLUDED.domain_dn ELSE tenant_ad_configs.domain_dn END,
			site_name              = CASE WHEN EXCLUDED.site_name <> '' THEN EXCLUDED.site_name ELSE tenant_ad_configs.site_name END,
			jit_ou_dn              = EXCLUDED.jit_ou_dn,
			account_prefix         = EXCLUDED.account_prefix,
			default_ttl_minutes    = EXCLUDED.default_ttl_minutes,
			max_ttl_minutes        = EXCLUDED.max_ttl_minutes,
			expiry_action          = EXCLUDED.expiry_action,
			require_tier0_approval = EXCLUDED.require_tier0_approval,
			restrict_workstations  = EXCLUDED.restrict_workstations,
			allowed_groups         = EXCLUDED.allowed_groups,
			updated_at             = NOW()
	`, cfg.OrgID, connPtr, cfg.Enabled, cfg.ADStatus,
		strings.TrimSpace(cfg.DomainName), strings.TrimSpace(cfg.ForestName),
		strings.TrimSpace(cfg.DomainDN), strings.TrimSpace(cfg.SiteName), strings.TrimSpace(cfg.JITOUDN),
		strings.TrimSpace(cfg.AccountPrefix), cfg.DefaultTTLMinutes, cfg.MaxTTLMinutes, cfg.ExpiryAction,
		cfg.RequireTier0Approval, cfg.RestrictWorkstations, allowedB,
	)
	if err != nil {
		return nil, err
	}
	return s.GetTenantADConfig(ctx, cfg.OrgID)
}

func (s *Store) SetADDiscoveryJob(ctx context.Context, orgID, connectorAgentID, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tenant_ad_configs (org_id, connector_agent_id, last_discovery_job_id, last_discovery_error)
		VALUES ($1, $2, $3, '')
		ON CONFLICT (org_id) DO UPDATE SET
			connector_agent_id = COALESCE(tenant_ad_configs.connector_agent_id, EXCLUDED.connector_agent_id),
			last_discovery_job_id = EXCLUDED.last_discovery_job_id,
			last_discovery_error = '',
			updated_at = NOW()
	`, orgID, connectorAgentID, jobID)
	return err
}

func (s *Store) CompleteADDiscoveryJob(
	ctx context.Context,
	jobID string,
	succeeded bool,
	domainName, forestName, domainDN, siteName string,
	dcs, ous, groups []string,
	errMsg string,
) (string, bool, error) {
	var orgID string
	err := s.pool.QueryRow(ctx, `SELECT org_id FROM tenant_ad_configs WHERE last_discovery_job_id = $1`, jobID).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !succeeded {
		_, err = s.pool.Exec(ctx, `
			UPDATE tenant_ad_configs SET ad_status = 'error', last_discovery_error = $2, updated_at = NOW()
			WHERE org_id = $1
		`, orgID, strings.TrimSpace(errMsg))
		return orgID, true, err
	}

	dcsB, _ := json.Marshal(cleanStringSlice(dcs))
	ousB, _ := json.Marshal(cleanStringSlice(ous))
	grpsB, _ := json.Marshal(cleanStringSlice(groups))
	defaultJITOUDN := ""
	if strings.TrimSpace(domainDN) != "" {
		defaultJITOUDN = "OU=RMM-JIT-Users," + strings.TrimSpace(domainDN)
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE tenant_ad_configs SET
			ad_status = 'connected',
			domain_name = $2,
			forest_name = $3,
			domain_dn = $4,
			site_name = $5,
			jit_ou_dn = CASE WHEN jit_ou_dn = '' THEN $6 ELSE jit_ou_dn END,
			discovered_dcs = $7,
			discovered_ous = $8,
			discovered_groups = $9,
			last_discovery_error = '',
			last_discovered_at = NOW(),
			updated_at = NOW()
		WHERE org_id = $1
	`, orgID, strings.TrimSpace(domainName), strings.TrimSpace(forestName),
		strings.TrimSpace(domainDN), strings.TrimSpace(siteName), defaultJITOUDN,
		dcsB, ousB, grpsB)
	return orgID, true, err
}

// --- JIT AD Sessions ---

func scanJITADSession(row pgx.Row) (*JITADSession, error) {
	var r JITADSession
	var connID, connHost, provJobID, revJobID *string
	var groupsB, targetIDsB, wsB []byte
	err := row.Scan(
		&r.ID, &r.OrgID, &r.OrgName, &connID, &connHost,
		&r.RequesterID, &r.RequesterActor, &r.ApproverID, &r.ApproverActor, &r.RevokedBy,
		&r.Reason, &r.SAMAccountName, &r.UserPrincipalName, &r.DomainName, &r.OUDN,
		&r.ADDistinguishedName, &r.ADObjectGUID, &r.ADSID, &r.RolePreset,
		&groupsB, &r.IsTier0, &targetIDsB, &wsB, &r.RestrictWorkstations,
		&r.ExpiryAction, &r.Status, &r.TTLMinutes, &r.ExpiresAt,
		&provJobID, &revJobID, &r.LastError,
		&r.CreatedAt, &r.ProvisionedAt, &r.RevokedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if connID != nil {
		r.ConnectorAgentID = *connID
	}
	if connHost != nil {
		r.ConnectorHostname = *connHost
	}
	if provJobID != nil {
		r.ProvisionJobID = *provJobID
	}
	if revJobID != nil {
		r.RevokeJobID = *revJobID
	}
	_ = json.Unmarshal(groupsB, &r.Groups)
	_ = json.Unmarshal(targetIDsB, &r.TargetAgentIDs)
	_ = json.Unmarshal(wsB, &r.TargetWorkstations)
	if r.Groups == nil {
		r.Groups = []string{}
	}
	if r.TargetAgentIDs == nil {
		r.TargetAgentIDs = []string{}
	}
	if r.TargetWorkstations == nil {
		r.TargetWorkstations = []string{}
	}
	return &r, nil
}

const jitADSessionSelect = `
	SELECT s.id, s.org_id, o.name, s.connector_agent_id::text, a.hostname,
	       s.requester_id, s.requester_actor, s.approver_id, s.approver_actor, s.revoked_by,
	       s.reason, s.sam_account_name, s.user_principal_name, s.domain_name, s.ou_dn,
	       s.ad_distinguished_name, s.ad_object_guid, s.ad_sid, s.role_preset,
	       s.groups, s.is_tier0, s.target_agent_ids, s.target_workstations, s.restrict_workstations,
	       s.expiry_action, s.status, s.ttl_minutes, s.expires_at,
	       s.provision_job_id::text, s.revoke_job_id::text, s.last_error,
	       s.created_at, s.provisioned_at, s.revoked_at, s.updated_at
	FROM jit_ad_sessions s
	JOIN organizations o ON o.id = s.org_id
	LEFT JOIN agents a ON a.id = s.connector_agent_id
`

func (s *Store) CreateJITADSession(ctx context.Context, sess *JITADSession) (*JITADSession, error) {
	if sess.ID == "" {
		sess.ID = uuid.NewString()
	}
	groupsB, _ := json.Marshal(cleanStringSlice(sess.Groups))
	targetIDsB, _ := json.Marshal(cleanStringSlice(sess.TargetAgentIDs))
	wsB, _ := json.Marshal(cleanStringSlice(sess.TargetWorkstations))

	var connPtr, provJobPtr *string
	if sess.ConnectorAgentID != "" {
		connPtr = &sess.ConnectorAgentID
	}
	if sess.ProvisionJobID != "" {
		provJobPtr = &sess.ProvisionJobID
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO jit_ad_sessions (
			id, org_id, connector_agent_id, requester_id, requester_actor,
			reason, sam_account_name, user_principal_name, domain_name, ou_dn,
			role_preset, groups, is_tier0, target_agent_ids, target_workstations, restrict_workstations,
			expiry_action, status, ttl_minutes, expires_at, provision_job_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
	`, sess.ID, sess.OrgID, connPtr, sess.RequesterID, sess.RequesterActor,
		strings.TrimSpace(sess.Reason), sess.SAMAccountName, sess.UserPrincipalName, sess.DomainName, sess.OUDN,
		sess.RolePreset, groupsB, sess.IsTier0, targetIDsB, wsB, sess.RestrictWorkstations,
		sess.ExpiryAction, sess.Status, sess.TTLMinutes, sess.ExpiresAt, provJobPtr,
	)
	if err != nil {
		return nil, err
	}
	return s.GetJITADSession(ctx, sess.ID)
}

func (s *Store) GetJITADSession(ctx context.Context, id string) (*JITADSession, error) {
	return scanJITADSession(s.pool.QueryRow(ctx, jitADSessionSelect+` WHERE s.id = $1`, id))
}

func (s *Store) ListJITADSessions(ctx context.Context, orgID, status string, limit int) ([]JITADSession, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var conds []string
	var args []any
	idx := 1
	if v := strings.TrimSpace(orgID); v != "" {
		conds = append(conds, "s.org_id = $"+itoa(idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(status); v != "" && v != "all" {
		conds = append(conds, "s.status = $"+itoa(idx))
		args = append(args, v)
		idx++
	}
	q := jitADSessionSelect
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY CASE WHEN s.status IN ('pending_approval','provisioning','active','revoking') THEN 0 ELSE 1 END, s.created_at DESC LIMIT $" + itoa(idx)
	args = append(args, limit)

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JITADSession{}
	for rows.Next() {
		item, err := scanJITADSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func itoa(n int) string { return strconv.Itoa(n) }

func (s *Store) MarkJITADSessionProvisioning(ctx context.Context, id, approverID, approverActor, provisionJobID string, newExpiresAt time.Time) (*JITADSession, error) {
	ct, err := s.pool.Exec(ctx, `
		UPDATE jit_ad_sessions SET
			status = 'provisioning',
			approver_id = $2,
			approver_actor = $3,
			provision_job_id = $4,
			expires_at = $5,
			updated_at = NOW()
		WHERE id = $1 AND status = 'pending_approval'
	`, id, approverID, approverActor, provisionJobID, newExpiresAt)
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		return nil, errors.New("JIT AD request is no longer pending approval")
	}
	return s.GetJITADSession(ctx, id)
}

func (s *Store) RejectJITADSession(ctx context.Context, id, approverID, approverActor, note string) (*JITADSession, error) {
	ct, err := s.pool.Exec(ctx, `
		UPDATE jit_ad_sessions SET
			status = 'rejected',
			approver_id = $2,
			approver_actor = $3,
			last_error = $4,
			updated_at = NOW()
		WHERE id = $1 AND status = 'pending_approval'
	`, id, approverID, approverActor, strings.TrimSpace(note))
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		return nil, errors.New("JIT AD request is no longer pending approval")
	}
	return s.GetJITADSession(ctx, id)
}

func (s *Store) MarkJITADSessionRevoking(ctx context.Context, id, revokedBy, revokeJobID string) (*JITADSession, error) {
	_, err := s.pool.Exec(ctx, `
		UPDATE jit_ad_sessions SET
			status = 'revoking',
			revoked_by = CASE WHEN $2 <> '' THEN $2 ELSE revoked_by END,
			revoke_job_id = $3,
			updated_at = NOW()
		WHERE id = $1 AND status IN ('active', 'provisioning')
	`, id, revokedBy, revokeJobID)
	if err != nil {
		return nil, err
	}
	return s.GetJITADSession(ctx, id)
}

func (s *Store) UpdateJITADSessionExpiry(ctx context.Context, id string, newExpiresAt time.Time, addedMinutes int) (*JITADSession, error) {
	_, err := s.pool.Exec(ctx, `
		UPDATE jit_ad_sessions SET
			expires_at = $2,
			ttl_minutes = ttl_minutes + $3,
			updated_at = NOW()
		WHERE id = $1 AND status = 'active'
	`, id, newExpiresAt, addedMinutes)
	if err != nil {
		return nil, err
	}
	return s.GetJITADSession(ctx, id)
}

func (s *Store) ListExpiredActiveJITADSessions(ctx context.Context) ([]JITADSession, error) {
	rows, err := s.pool.Query(ctx, jitADSessionSelect+` WHERE s.status = 'active' AND s.expires_at <= NOW() ORDER BY s.expires_at ASC LIMIT 25`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JITADSession
	for rows.Next() {
		item, err := scanJITADSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

// CompleteJITADProvisionJob transitions a provisioning JIT AD session to active or failed when its signed AD job finishes.
func (s *Store) CompleteJITADProvisionJob(
	ctx context.Context,
	jobID string,
	succeeded bool,
	dn, guid, sid, upn, errMsg string,
) (*JITADSession, bool, error) {
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id FROM jit_ad_sessions WHERE provision_job_id = $1`, jobID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !succeeded {
		_, err = s.pool.Exec(ctx, `
			UPDATE jit_ad_sessions SET status = 'failed', last_error = $2, updated_at = NOW()
			WHERE id = $1
		`, id, strings.TrimSpace(errMsg))
		sess, _ := s.GetJITADSession(ctx, id)
		return sess, true, err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE jit_ad_sessions SET
			status = 'active',
			ad_distinguished_name = $2,
			ad_object_guid = $3,
			ad_sid = $4,
			user_principal_name = CASE WHEN $5 <> '' THEN $5 ELSE user_principal_name END,
			provisioned_at = NOW(),
			last_error = '',
			updated_at = NOW()
		WHERE id = $1
	`, id, dn, guid, sid, upn)
	sess, _ := s.GetJITADSession(ctx, id)
	return sess, true, err
}

// CompleteJITADRevokeJob transitions a revoking JIT AD session to revoked or expired when its signed AD revoke job finishes.
func (s *Store) CompleteJITADRevokeJob(ctx context.Context, jobID string, succeeded bool, errMsg string) (*JITADSession, bool, error) {
	var id, revokedBy string
	err := s.pool.QueryRow(ctx, `SELECT id, revoked_by FROM jit_ad_sessions WHERE revoke_job_id = $1`, jobID).Scan(&id, &revokedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	finalStatus := "revoked"
	if revokedBy == "system:ttl_expired" {
		finalStatus = "expired"
	}
	if !succeeded {
		// Keep last_error visible for admin inspection
		_, err = s.pool.Exec(ctx, `
			UPDATE jit_ad_sessions SET status = 'failed', last_error = $2, updated_at = NOW()
			WHERE id = $1
		`, id, "revoke failed: "+strings.TrimSpace(errMsg))
	} else {
		_, err = s.pool.Exec(ctx, `
			UPDATE jit_ad_sessions SET status = $2, revoked_at = NOW(), last_error = '', updated_at = NOW()
			WHERE id = $1
		`, id, finalStatus)
	}
	sess, _ := s.GetJITADSession(ctx, id)
	return sess, true, err
}
