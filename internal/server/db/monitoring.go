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

// AgentInventorySummary represents an endpoint's high-level hardware, security, disk, and alert posture.
type AgentInventorySummary struct {
	AgentID           string                     `json:"agent_id"`
	OrgID             string                     `json:"org_id"`
	OrgName           string                     `json:"org_name"`
	AgentHostname     string                     `json:"agent_hostname"`
	AgentOS           string                     `json:"agent_os"`
	AgentArch         string                     `json:"agent_arch"`
	AgentOSVersion    string                     `json:"agent_os_version"`
	AgentOnline       bool                       `json:"agent_online"`
	HasInventory      bool                       `json:"has_inventory"`
	Manufacturer      string                     `json:"manufacturer"`
	Model             string                     `json:"model"`
	SerialNumber      string                     `json:"serial_number"`
	DomainName        string                     `json:"domain_name"`
	DomainJoined      bool                       `json:"domain_joined"`
	EntraJoined       bool                       `json:"entra_joined"`
	DefenderEnabled   bool                       `json:"defender_enabled"`
	RealtimeProt      bool                       `json:"realtime_protection"`
	BitLockerOSStatus string                     `json:"bitlocker_os_status"`
	BitLockerEnc      bool                       `json:"bitlocker_encrypted"`
	TPMReady          bool                       `json:"tpm_ready"`
	SecureBoot        bool                       `json:"secure_boot"`
	SoftwareCount     int                        `json:"software_count"`
	DiskCount         int                        `json:"disk_count"`
	LowestDiskFreePct float64                    `json:"lowest_disk_free_pct"`
	LocalAdminCount   int                        `json:"local_admin_count"`
	OpenAlertCount    int                        `json:"open_alert_count"`
	CollectedAt       *time.Time                 `json:"collected_at,omitempty"`
	LiveTelemetry     *protocol.TelemetryPayload `json:"live_telemetry,omitempty"`
}

// AgentInventoryDetail extends AgentInventorySummary with full hardware, disks, security, software, services, and events.
type AgentInventoryDetail struct {
	AgentInventorySummary
	Hardware     protocol.HardwareInfo        `json:"hardware"`
	Disks        []protocol.DiskInventory     `json:"disks"`
	Security     protocol.SecurityPosture     `json:"security"`
	Software     []protocol.InstalledSoftware `json:"software"`
	Services     []protocol.ServiceInfo       `json:"services"`
	RecentEvents []protocol.EventLogEntry     `json:"recent_events"`
	LastScanJob  string                       `json:"last_scan_job_id,omitempty"`
}

// MonitorRule defines a configurable threshold / posture / event monitor with optional auto-remediation.
type MonitorRule struct {
	ID                    string    `json:"id"`
	OrgID                 string    `json:"org_id,omitempty"`
	OrgName               string    `json:"org_name,omitempty"`
	GroupID               string    `json:"group_id,omitempty"`
	GroupName             string    `json:"group_name,omitempty"`
	OrgGroupID            string    `json:"org_group_id,omitempty"`
	OrgGroupName          string    `json:"org_group_name,omitempty"`
	Name                  string    `json:"name"`
	Description           string    `json:"description"`
	Enabled               bool      `json:"enabled"`
	MetricType            string    `json:"metric_type"` // cpu_pct | memory_pct | disk_free_pct | service_stopped | event_log | defender_disabled | bitlocker_disabled
	Operator              string    `json:"operator"`    // gt | lt | eq | contains
	Threshold             float64   `json:"threshold"`
	TargetMatch           string    `json:"target_match"`
	Severity              string    `json:"severity"` // info | warning | critical
	CooldownSeconds       int       `json:"cooldown_seconds"`
	RemediationType       string    `json:"remediation_type"` // none | script | restart_service | package
	RemediationScriptID   string    `json:"remediation_script_id,omitempty"`
	RemediationPackageID  string    `json:"remediation_package_id,omitempty"`
	RemediationScriptBody string    `json:"remediation_script_body,omitempty"`
	RemediationShell      string    `json:"remediation_shell"`
	RemediationTarget     string    `json:"remediation_target,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// MonitorAlert represents an active, acknowledged, or resolved monitoring alert on an endpoint.
type MonitorAlert struct {
	ID                string          `json:"id"`
	OrgID             string          `json:"org_id"`
	OrgName           string          `json:"org_name,omitempty"`
	AgentID           string          `json:"agent_id"`
	AgentHostname     string          `json:"agent_hostname"`
	AgentOnline       bool            `json:"agent_online"`
	RuleID            string          `json:"rule_id,omitempty"`
	RuleName          string          `json:"rule_name"`
	Severity          string          `json:"severity"`
	Status            string          `json:"status"` // open | acknowledged | resolved
	MetricType        string          `json:"metric_type"`
	MetricValue       string          `json:"metric_value"`
	Message           string          `json:"message"`
	Details           json.RawMessage `json:"details"`
	RemediationStatus string          `json:"remediation_status"` // none | dispatched | succeeded | failed
	RemediationJobID  string          `json:"remediation_job_id,omitempty"`
	LastRemediatedAt  *time.Time      `json:"last_remediated_at,omitempty"`
	TriggeredAt       time.Time       `json:"triggered_at"`
	LastSeenAt        time.Time       `json:"last_seen_at"`
	AcknowledgedAt    *time.Time      `json:"acknowledged_at,omitempty"`
	ResolvedAt        *time.Time      `json:"resolved_at,omitempty"`
}

// UpsertAgentInventory persists an endpoint's latest hardware, security, software, service, and event log snapshot.
func (s *Store) UpsertAgentInventory(ctx context.Context, agentID string, rep protocol.InventoryReportPayload) error {
	var orgID string
	if err := s.pool.QueryRow(ctx, `SELECT org_id FROM agents WHERE id = $1`, agentID).Scan(&orgID); err != nil {
		return fmt.Errorf("lookup agent org: %w", err)
	}

	collectedAt := rep.CollectedAt
	if collectedAt.IsZero() {
		collectedAt = time.Now().UTC()
	}

	lowestFree := 100.0
	if len(rep.Disks) > 0 {
		lowestFree = rep.Disks[0].FreePercent
		for _, d := range rep.Disks[1:] {
			if d.FreePercent < lowestFree {
				lowestFree = d.FreePercent
			}
		}
	}

	blLower := strings.ToLower(rep.Security.BitLockerOSStatus)
	blEnc := strings.Contains(blLower, "fullyencrypted") ||
		strings.Contains(blLower, "encryptioninprogress") ||
		strings.Contains(blLower, "(on)")

	hwJSON, _ := json.Marshal(rep.Hardware)
	disksJSON, _ := json.Marshal(nonNilSlice(rep.Disks))
	secJSON, _ := json.Marshal(rep.Security)
	swJSON, _ := json.Marshal(nonNilSlice(rep.Software))
	svcJSON, _ := json.Marshal(nonNilSlice(rep.Services))
	evtJSON, _ := json.Marshal(nonNilSlice(rep.RecentEvents))

	var jobID any
	if strings.TrimSpace(rep.TriggerJobID) != "" {
		jobID = rep.TriggerJobID
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_inventories (
			agent_id, org_id, manufacturer, model, serial_number,
			domain_name, domain_joined, domain_role, is_domain_controller, entra_joined,
			defender_enabled, realtime_protection, bitlocker_os_status, bitlocker_encrypted,
			tpm_ready, secure_boot,
			software_count, disk_count, lowest_disk_free_pct, local_admin_count,
			hardware, disks, security, software, services, recent_events,
			last_scan_job_id, collected_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9, $10,
			$11, $12, $13, $14,
			$15, $16,
			$17, $18, $19, $20,
			$21, $22, $23, $24, $25, $26,
			$27, $28, NOW()
		)
		ON CONFLICT (agent_id) DO UPDATE SET
			org_id               = EXCLUDED.org_id,
			manufacturer         = EXCLUDED.manufacturer,
			model                = EXCLUDED.model,
			serial_number        = EXCLUDED.serial_number,
			domain_name          = EXCLUDED.domain_name,
			domain_joined        = EXCLUDED.domain_joined,
			domain_role          = EXCLUDED.domain_role,
			is_domain_controller = EXCLUDED.is_domain_controller,
			entra_joined         = EXCLUDED.entra_joined,
			defender_enabled     = EXCLUDED.defender_enabled,
			realtime_protection  = EXCLUDED.realtime_protection,
			bitlocker_os_status  = EXCLUDED.bitlocker_os_status,
			bitlocker_encrypted  = EXCLUDED.bitlocker_encrypted,
			tpm_ready            = EXCLUDED.tpm_ready,
			secure_boot          = EXCLUDED.secure_boot,
			software_count       = EXCLUDED.software_count,
			disk_count           = EXCLUDED.disk_count,
			lowest_disk_free_pct = EXCLUDED.lowest_disk_free_pct,
			local_admin_count    = EXCLUDED.local_admin_count,
			hardware             = EXCLUDED.hardware,
			disks                = EXCLUDED.disks,
			security             = EXCLUDED.security,
			software             = EXCLUDED.software,
			services             = EXCLUDED.services,
			recent_events        = EXCLUDED.recent_events,
			last_scan_job_id     = COALESCE(EXCLUDED.last_scan_job_id, agent_inventories.last_scan_job_id),
			collected_at         = EXCLUDED.collected_at,
			updated_at           = NOW()
	`,
		agentID, orgID, rep.Hardware.Manufacturer, rep.Hardware.Model, rep.Hardware.SerialNumber,
		rep.Hardware.DomainOrWorkgroup, rep.Hardware.DomainJoined, rep.Hardware.DomainRole, rep.Hardware.IsDomainController, rep.Hardware.EntraJoined,
		rep.Security.DefenderEnabled, rep.Security.RealTimeProtection, rep.Security.BitLockerOSStatus, blEnc,
		rep.Security.TPMReady, rep.Security.SecureBoot,
		len(rep.Software), len(rep.Disks), lowestFree, len(rep.Security.LocalAdmins),
		hwJSON, disksJSON, secJSON, swJSON, svcJSON, evtJSON,
		jobID, collectedAt,
	)
	if err == nil && (rep.Hardware.IsDomainController || rep.Hardware.DomainJoined) {
		s.RecordDetectedADFromInventory(ctx, orgID, agentID, rep.Hardware)
	}
	return err
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

// ListAgentInventorySummaries returns fleet-wide asset inventory summaries joined with open alert counts.
func (s *Store) ListAgentInventorySummaries(ctx context.Context) ([]AgentInventorySummary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			a.id, a.org_id, COALESCE(o.name, ''), a.hostname, a.os, a.arch, a.os_version,
			(i.agent_id IS NOT NULL) AS has_inv,
			COALESCE(i.manufacturer, ''), COALESCE(i.model, ''), COALESCE(i.serial_number, ''),
			COALESCE(i.domain_name, ''), COALESCE(i.domain_joined, FALSE), COALESCE(i.entra_joined, FALSE),
			COALESCE(i.defender_enabled, FALSE), COALESCE(i.realtime_protection, FALSE),
			COALESCE(i.bitlocker_os_status, ''), COALESCE(i.bitlocker_encrypted, FALSE),
			COALESCE(i.tpm_ready, FALSE), COALESCE(i.secure_boot, FALSE),
			COALESCE(i.software_count, 0), COALESCE(i.disk_count, 0),
			COALESCE(i.lowest_disk_free_pct, 100), COALESCE(i.local_admin_count, 0),
			COALESCE(al.open_cnt, 0),
			i.collected_at
		FROM agents a
		LEFT JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		LEFT JOIN (
			SELECT agent_id, COUNT(*)::int AS open_cnt
			FROM monitor_alerts
			WHERE status IN ('open', 'acknowledged')
			GROUP BY agent_id
		) al ON al.agent_id = a.id
		ORDER BY a.hostname ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AgentInventorySummary
	for rows.Next() {
		var r AgentInventorySummary
		if err := rows.Scan(
			&r.AgentID, &r.OrgID, &r.OrgName, &r.AgentHostname, &r.AgentOS, &r.AgentArch, &r.AgentOSVersion,
			&r.HasInventory,
			&r.Manufacturer, &r.Model, &r.SerialNumber,
			&r.DomainName, &r.DomainJoined, &r.EntraJoined,
			&r.DefenderEnabled, &r.RealtimeProt,
			&r.BitLockerOSStatus, &r.BitLockerEnc,
			&r.TPMReady, &r.SecureBoot,
			&r.SoftwareCount, &r.DiskCount,
			&r.LowestDiskFreePct, &r.LocalAdminCount,
			&r.OpenAlertCount,
			&r.CollectedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if out == nil {
		out = []AgentInventorySummary{}
	}
	return out, rows.Err()
}

// GetAgentInventory fetches full asset inventory details for a single endpoint.
func (s *Store) GetAgentInventory(ctx context.Context, agentID string) (*AgentInventoryDetail, error) {
	var d AgentInventoryDetail
	var hwRaw, disksRaw, secRaw, swRaw, svcRaw, evtRaw []byte
	var scanJob *string

	err := s.pool.QueryRow(ctx, `
		SELECT
			a.id, a.org_id, COALESCE(o.name, ''), a.hostname, a.os, a.arch, a.os_version,
			(i.agent_id IS NOT NULL) AS has_inv,
			COALESCE(i.manufacturer, ''), COALESCE(i.model, ''), COALESCE(i.serial_number, ''),
			COALESCE(i.domain_name, ''), COALESCE(i.domain_joined, FALSE), COALESCE(i.entra_joined, FALSE),
			COALESCE(i.defender_enabled, FALSE), COALESCE(i.realtime_protection, FALSE),
			COALESCE(i.bitlocker_os_status, ''), COALESCE(i.bitlocker_encrypted, FALSE),
			COALESCE(i.tpm_ready, FALSE), COALESCE(i.secure_boot, FALSE),
			COALESCE(i.software_count, 0), COALESCE(i.disk_count, 0),
			COALESCE(i.lowest_disk_free_pct, 100), COALESCE(i.local_admin_count, 0),
			COALESCE((SELECT COUNT(*)::int FROM monitor_alerts ma WHERE ma.agent_id = a.id AND ma.status IN ('open','acknowledged')), 0),
			i.collected_at,
			COALESCE(i.hardware, '{}'::jsonb),
			COALESCE(i.disks, '[]'::jsonb),
			COALESCE(i.security, '{}'::jsonb),
			COALESCE(i.software, '[]'::jsonb),
			COALESCE(i.services, '[]'::jsonb),
			COALESCE(i.recent_events, '[]'::jsonb),
			i.last_scan_job_id::text
		FROM agents a
		LEFT JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		WHERE a.id = $1
	`, agentID).Scan(
		&d.AgentID, &d.OrgID, &d.OrgName, &d.AgentHostname, &d.AgentOS, &d.AgentArch, &d.AgentOSVersion,
		&d.HasInventory,
		&d.Manufacturer, &d.Model, &d.SerialNumber,
		&d.DomainName, &d.DomainJoined, &d.EntraJoined,
		&d.DefenderEnabled, &d.RealtimeProt,
		&d.BitLockerOSStatus, &d.BitLockerEnc,
		&d.TPMReady, &d.SecureBoot,
		&d.SoftwareCount, &d.DiskCount,
		&d.LowestDiskFreePct, &d.LocalAdminCount,
		&d.OpenAlertCount,
		&d.CollectedAt,
		&hwRaw, &disksRaw, &secRaw, &swRaw, &svcRaw, &evtRaw,
		&scanJob,
	)
	if err != nil {
		return nil, err
	}
	if scanJob != nil {
		d.LastScanJob = *scanJob
	}
	_ = json.Unmarshal(hwRaw, &d.Hardware)
	_ = json.Unmarshal(disksRaw, &d.Disks)
	_ = json.Unmarshal(secRaw, &d.Security)
	_ = json.Unmarshal(swRaw, &d.Software)
	_ = json.Unmarshal(svcRaw, &d.Services)
	_ = json.Unmarshal(evtRaw, &d.RecentEvents)

	if d.Hardware.IPAddresses == nil {
		d.Hardware.IPAddresses = []string{}
	}
	if d.Hardware.MACAddresses == nil {
		d.Hardware.MACAddresses = []string{}
	}
	if d.Disks == nil {
		d.Disks = []protocol.DiskInventory{}
	}
	if d.Security.LocalAdmins == nil {
		d.Security.LocalAdmins = []string{}
	}
	if d.Software == nil {
		d.Software = []protocol.InstalledSoftware{}
	}
	if d.Services == nil {
		d.Services = []protocol.ServiceInfo{}
	}
	if d.RecentEvents == nil {
		d.RecentEvents = []protocol.EventLogEntry{}
	}
	return &d, nil
}

// EnsureDefaultMonitorRules seeds 4 practical baseline MSP monitoring rules if the monitor_rules table is empty.
func (s *Store) EnsureDefaultMonitorRules(ctx context.Context) error {
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM monitor_rules`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	defaults := []MonitorRule{
		{
			Name:            "High CPU Utilization (> 90%)",
			Description:     "Alerts when sustained endpoint CPU usage exceeds 90%.",
			Enabled:         true,
			MetricType:      "cpu_pct",
			Operator:        "gt",
			Threshold:       90,
			Severity:        "warning",
			CooldownSeconds: 300,
			RemediationType: "none",
		},
		{
			Name:            "High Memory Utilization (> 90%)",
			Description:     "Alerts when physical RAM consumption exceeds 90%.",
			Enabled:         true,
			MetricType:      "memory_pct",
			Operator:        "gt",
			Threshold:       90,
			Severity:        "warning",
			CooldownSeconds: 300,
			RemediationType: "none",
		},
		{
			Name:                  "Low Disk Free Space (< 10%)",
			Description:           "Alerts when any fixed volume drops below 10% free capacity and cleans Windows Temp files automatically.",
			Enabled:               true,
			MetricType:            "disk_free_pct",
			Operator:              "lt",
			Threshold:             10,
			Severity:              "critical",
			CooldownSeconds:       1800,
			RemediationType:       "script",
			RemediationShell:      "powershell",
			RemediationScriptBody: "Write-Output '[auto-remediate] Cleaning stale Windows temp files older than 3 days...'; Get-ChildItem -Path \"$env:SystemRoot\\Temp\" -Force -ErrorAction SilentlyContinue | Where-Object { $_.LastWriteTime -lt (Get-Date).AddDays(-3) } | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue; Write-Output '[auto-remediate] Temp cleanup completed.'",
		},
		{
			Name:            "Microsoft Defender Real-Time Protection Disabled",
			Description:     "Raises a critical security alert if Microsoft Defender real-time protection is reported disabled in asset inventory.",
			Enabled:         true,
			MetricType:      "defender_disabled",
			Operator:        "eq",
			Threshold:       1,
			Severity:        "critical",
			CooldownSeconds: 900,
			RemediationType: "none",
		},
	}
	for i := range defaults {
		if _, err := s.CreateMonitorRule(ctx, defaults[i]); err != nil {
			return err
		}
	}
	return nil
}

func normalizeMonitorRule(r *MonitorRule) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return errors.New("rule name is required")
	}
	r.MetricType = strings.TrimSpace(strings.ToLower(r.MetricType))
	switch r.MetricType {
	case "cpu_pct", "memory_pct", "disk_free_pct", "service_stopped", "event_log", "defender_disabled", "bitlocker_disabled":
	default:
		return fmt.Errorf("unsupported metric_type %q", r.MetricType)
	}
	r.Operator = strings.TrimSpace(strings.ToLower(r.Operator))
	if r.Operator == "" {
		switch r.MetricType {
		case "disk_free_pct":
			r.Operator = "lt"
		case "service_stopped", "event_log":
			r.Operator = "contains"
		case "defender_disabled", "bitlocker_disabled":
			r.Operator = "eq"
		default:
			r.Operator = "gt"
		}
	}
	switch r.Operator {
	case "gt", "lt", "eq", "contains":
	default:
		return fmt.Errorf("unsupported operator %q", r.Operator)
	}
	r.Severity = strings.TrimSpace(strings.ToLower(r.Severity))
	if r.Severity == "" {
		r.Severity = "warning"
	}
	switch r.Severity {
	case "info", "warning", "critical":
	default:
		return fmt.Errorf("unsupported severity %q", r.Severity)
	}
	if r.CooldownSeconds < 0 {
		r.CooldownSeconds = 300
	}
	r.RemediationType = strings.TrimSpace(strings.ToLower(r.RemediationType))
	if r.RemediationType == "" {
		r.RemediationType = "none"
	}
	switch r.RemediationType {
	case "none", "script", "restart_service", "package":
	default:
		return fmt.Errorf("unsupported remediation_type %q", r.RemediationType)
	}
	r.RemediationShell = strings.TrimSpace(strings.ToLower(r.RemediationShell))
	if r.RemediationShell == "" {
		r.RemediationShell = "powershell"
	}
	return nil
}

func nullableUUID(v string) any {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) CreateMonitorRule(ctx context.Context, r MonitorRule) (*MonitorRule, error) {
	if err := normalizeMonitorRule(&r); err != nil {
		return nil, err
	}
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO monitor_rules (
			id, org_id, group_id, org_group_id,
			name, description, enabled, metric_type, operator, threshold, target_match,
			severity, cooldown_seconds,
			remediation_type, remediation_script_id, remediation_package_id,
			remediation_script_body, remediation_shell, remediation_target
		) VALUES (
			$1, $2, $3, $4,
			$5, $6, $7, $8, $9, $10, $11,
			$12, $13,
			$14, $15, $16,
			$17, $18, $19
		)
	`,
		r.ID, nullableUUID(r.OrgID), nullableUUID(r.GroupID), nullableUUID(r.OrgGroupID),
		r.Name, r.Description, r.Enabled, r.MetricType, r.Operator, r.Threshold, strings.TrimSpace(r.TargetMatch),
		r.Severity, r.CooldownSeconds,
		r.RemediationType, nullableUUID(r.RemediationScriptID), nullableUUID(r.RemediationPackageID),
		r.RemediationScriptBody, r.RemediationShell, strings.TrimSpace(r.RemediationTarget),
	)
	if err != nil {
		return nil, err
	}
	return s.GetMonitorRule(ctx, r.ID)
}

func (s *Store) UpdateMonitorRule(ctx context.Context, id string, r MonitorRule) (*MonitorRule, error) {
	if err := normalizeMonitorRule(&r); err != nil {
		return nil, err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE monitor_rules SET
			org_id                  = $2,
			group_id                = $3,
			org_group_id            = $4,
			name                    = $5,
			description             = $6,
			enabled                 = $7,
			metric_type             = $8,
			operator                = $9,
			threshold               = $10,
			target_match            = $11,
			severity                = $12,
			cooldown_seconds        = $13,
			remediation_type        = $14,
			remediation_script_id   = $15,
			remediation_package_id  = $16,
			remediation_script_body = $17,
			remediation_shell       = $18,
			remediation_target      = $19,
			updated_at              = NOW()
		WHERE id = $1
	`,
		id, nullableUUID(r.OrgID), nullableUUID(r.GroupID), nullableUUID(r.OrgGroupID),
		r.Name, r.Description, r.Enabled, r.MetricType, r.Operator, r.Threshold, strings.TrimSpace(r.TargetMatch),
		r.Severity, r.CooldownSeconds,
		r.RemediationType, nullableUUID(r.RemediationScriptID), nullableUUID(r.RemediationPackageID),
		r.RemediationScriptBody, r.RemediationShell, strings.TrimSpace(r.RemediationTarget),
	)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetMonitorRule(ctx, id)
}

func (s *Store) DeleteMonitorRule(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM monitor_rules WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

const monitorRuleSelectSQL = `
	SELECT
		r.id,
		COALESCE(r.org_id::text, ''), COALESCE(o.name, ''),
		COALESCE(r.group_id::text, ''), COALESCE(g.name, ''),
		COALESCE(r.org_group_id::text, ''), COALESCE(og.name, ''),
		r.name, r.description, r.enabled, r.metric_type, r.operator, r.threshold, r.target_match,
		r.severity, r.cooldown_seconds,
		r.remediation_type,
		COALESCE(r.remediation_script_id::text, ''),
		COALESCE(r.remediation_package_id::text, ''),
		r.remediation_script_body, r.remediation_shell, r.remediation_target,
		r.created_at, r.updated_at
	FROM monitor_rules r
	LEFT JOIN organizations o ON o.id = r.org_id
	LEFT JOIN computer_groups g ON g.id = r.group_id
	LEFT JOIN org_groups og ON og.id = r.org_group_id
`

func scanMonitorRule(row pgx.Row) (MonitorRule, error) {
	var r MonitorRule
	err := row.Scan(
		&r.ID,
		&r.OrgID, &r.OrgName,
		&r.GroupID, &r.GroupName,
		&r.OrgGroupID, &r.OrgGroupName,
		&r.Name, &r.Description, &r.Enabled, &r.MetricType, &r.Operator, &r.Threshold, &r.TargetMatch,
		&r.Severity, &r.CooldownSeconds,
		&r.RemediationType,
		&r.RemediationScriptID,
		&r.RemediationPackageID,
		&r.RemediationScriptBody, &r.RemediationShell, &r.RemediationTarget,
		&r.CreatedAt, &r.UpdatedAt,
	)
	return r, err
}

func (s *Store) GetMonitorRule(ctx context.Context, id string) (*MonitorRule, error) {
	r, err := scanMonitorRule(s.pool.QueryRow(ctx, monitorRuleSelectSQL+` WHERE r.id = $1`, id))
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) ListMonitorRules(ctx context.Context, enabledOnly bool) ([]MonitorRule, error) {
	q := monitorRuleSelectSQL
	if enabledOnly {
		q += ` WHERE r.enabled = TRUE`
	}
	q += ` ORDER BY r.created_at ASC`
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MonitorRule
	for rows.Next() {
		r, err := scanMonitorRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if out == nil {
		out = []MonitorRule{}
	}
	return out, rows.Err()
}

// OpenOrUpdateAlert creates a new open alert or updates an existing open/acknowledged alert for (agent, rule).
// Returns shouldRemediate = true when the rule has an auto-remediation action and its cooldown window has elapsed.
func (s *Store) OpenOrUpdateAlert(
	ctx context.Context,
	agentID, orgID string,
	rule MonitorRule,
	metricValue, message string,
	details any,
) (alert *MonitorAlert, shouldRemediate bool, err error) {
	detJSON := []byte("{}")
	if details != nil {
		if b, mErr := json.Marshal(details); mErr == nil {
			detJSON = b
		}
	}

	var existingID string
	var lastRem *time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT id, last_remediated_at
		FROM monitor_alerts
		WHERE agent_id = $1 AND rule_id = $2 AND status IN ('open', 'acknowledged')
		ORDER BY triggered_at DESC
		LIMIT 1
	`, agentID, rule.ID).Scan(&existingID, &lastRem)

	if err == nil {
		// Update existing alert
		_, err = s.pool.Exec(ctx, `
			UPDATE monitor_alerts
			SET metric_value = $2, message = $3, details = $4, severity = $5, last_seen_at = NOW()
			WHERE id = $1
		`, existingID, metricValue, message, detJSON, rule.Severity)
		if err != nil {
			return nil, false, err
		}
		a, err := s.GetMonitorAlert(ctx, existingID)
		if err != nil {
			return nil, false, err
		}
		if rule.RemediationType != "none" {
			if lastRem == nil || time.Since(*lastRem) >= time.Duration(rule.CooldownSeconds)*time.Second {
				shouldRemediate = true
			}
		}
		return a, shouldRemediate, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}

	id := uuid.NewString()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO monitor_alerts (
			id, org_id, agent_id, rule_id, rule_name, severity, status,
			metric_type, metric_value, message, details, remediation_status
		) VALUES (
			$1, $2, $3, $4, $5, $6, 'open',
			$7, $8, $9, $10, 'none'
		)
	`, id, orgID, agentID, rule.ID, rule.Name, rule.Severity,
		rule.MetricType, metricValue, message, detJSON)
	if err != nil {
		return nil, false, err
	}
	a, err := s.GetMonitorAlert(ctx, id)
	if err != nil {
		return nil, false, err
	}
	return a, rule.RemediationType != "none", nil
}

func (s *Store) MarkAlertRemediationDispatched(ctx context.Context, alertID, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE monitor_alerts
		SET remediation_status = 'dispatched',
		    remediation_job_id = $2,
		    last_remediated_at = NOW()
		WHERE id = $1
	`, alertID, nullableUUID(jobID))
	return err
}

func (s *Store) RecordAlertRemediationJobResult(ctx context.Context, jobID string, succeeded bool) error {
	st := "failed"
	if succeeded {
		st = "succeeded"
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE monitor_alerts
		SET remediation_status = $2
		WHERE remediation_job_id = $1
	`, jobID, st)
	return err
}

// AutoResolveAlertForRule automatically resolves any active open/acknowledged alert when a host recovers to healthy.
func (s *Store) AutoResolveAlertForRule(ctx context.Context, agentID, ruleID string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE monitor_alerts
		SET status = 'resolved', resolved_at = NOW()
		WHERE agent_id = $1 AND rule_id = $2 AND status IN ('open', 'acknowledged')
	`, agentID, ruleID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

const monitorAlertSelectSQL = `
	SELECT
		ma.id, ma.org_id, COALESCE(o.name, ''), ma.agent_id, COALESCE(a.hostname, ''),
		COALESCE(ma.rule_id::text, ''), ma.rule_name, ma.severity, ma.status,
		ma.metric_type, ma.metric_value, ma.message, ma.details,
		ma.remediation_status, COALESCE(ma.remediation_job_id::text, ''),
		ma.last_remediated_at, ma.triggered_at, ma.last_seen_at, ma.acknowledged_at, ma.resolved_at
	FROM monitor_alerts ma
	LEFT JOIN organizations o ON o.id = ma.org_id
	LEFT JOIN agents a ON a.id = ma.agent_id
`

func scanMonitorAlert(row pgx.Row) (MonitorAlert, error) {
	var a MonitorAlert
	err := row.Scan(
		&a.ID, &a.OrgID, &a.OrgName, &a.AgentID, &a.AgentHostname,
		&a.RuleID, &a.RuleName, &a.Severity, &a.Status,
		&a.MetricType, &a.MetricValue, &a.Message, &a.Details,
		&a.RemediationStatus, &a.RemediationJobID,
		&a.LastRemediatedAt, &a.TriggeredAt, &a.LastSeenAt, &a.AcknowledgedAt, &a.ResolvedAt,
	)
	if len(a.Details) == 0 {
		a.Details = json.RawMessage(`{}`)
	}
	return a, err
}

func (s *Store) GetMonitorAlert(ctx context.Context, id string) (*MonitorAlert, error) {
	a, err := scanMonitorAlert(s.pool.QueryRow(ctx, monitorAlertSelectSQL+` WHERE ma.id = $1`, id))
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) ListMonitorAlerts(ctx context.Context, status, agentID, severity string) ([]MonitorAlert, error) {
	var conds []string
	var args []any
	add := func(expr string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(expr, len(args)))
	}
	if s := strings.TrimSpace(status); s != "" && s != "all" {
		if s == "active" {
			conds = append(conds, `ma.status IN ('open', 'acknowledged')`)
		} else {
			add(`ma.status = $%d`, s)
		}
	}
	if aid := strings.TrimSpace(agentID); aid != "" {
		add(`ma.agent_id = $%d`, aid)
	}
	if sev := strings.TrimSpace(severity); sev != "" && sev != "all" {
		add(`ma.severity = $%d`, sev)
	}

	q := monitorAlertSelectSQL
	if len(conds) > 0 {
		q += ` WHERE ` + strings.Join(conds, " AND ")
	}
	q += ` ORDER BY CASE ma.status WHEN 'open' THEN 0 WHEN 'acknowledged' THEN 1 ELSE 2 END, ma.last_seen_at DESC LIMIT 200`

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MonitorAlert
	for rows.Next() {
		a, err := scanMonitorAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if out == nil {
		out = []MonitorAlert{}
	}
	return out, rows.Err()
}

func (s *Store) AcknowledgeAlert(ctx context.Context, id string) (*MonitorAlert, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE monitor_alerts
		SET status = 'acknowledged', acknowledged_at = NOW()
		WHERE id = $1 AND status = 'open'
	`, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return s.GetMonitorAlert(ctx, id)
	}
	return s.GetMonitorAlert(ctx, id)
}

func (s *Store) ResolveAlert(ctx context.Context, id string) (*MonitorAlert, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE monitor_alerts
		SET status = 'resolved', resolved_at = NOW()
		WHERE id = $1
	`, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetMonitorAlert(ctx, id)
}
