package db

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/ad"
	"github.com/ivan/rmm/internal/server/bitlocker"
	"github.com/jackc/pgx/v5"
)

// AgentBitLockerState stores detailed per-endpoint BitLocker volume, protector, TPM, and FVE AD-backup policy state.
type AgentBitLockerState struct {
	AgentID                 string                    `json:"agent_id"`
	OrgID                   string                    `json:"org_id"`
	OrgName                 string                    `json:"org_name,omitempty"`
	Hostname                string                    `json:"hostname,omitempty"`
	Online                  bool                      `json:"online,omitempty"`
	DomainJoined            bool                      `json:"domain_joined"`
	DomainName              string                    `json:"domain_name"`
	TPMPresent              bool                      `json:"tpm_present"`
	TPMReady                bool                      `json:"tpm_ready"`
	TPMEnabled              bool                      `json:"tpm_enabled"`
	TPMActivated            bool                      `json:"tpm_activated"`
	ADBackupPolicyCompliant bool                      `json:"ad_backup_policy_compliant"`
	FVEPolicy               bitlocker.FVEPolicyState  `json:"fve_policy"`
	Volumes                 []bitlocker.VolumeInfo    `json:"volumes"`
	OSEncrypted             bool                      `json:"os_encrypted"`
	OSProtectionOn          bool                      `json:"os_protection_on"`
	HasRecoveryProtector    bool                      `json:"has_recovery_protector"`
	ADEscrowCount           int                       `json:"ad_escrow_count"`
	ADEscrowKeys            []ADBitLockerEscrowRecord `json:"ad_escrow_keys,omitempty"`
	ComplianceState         string                    `json:"compliance_state"` // encrypted_escrowed | encrypted_missing_ad_key | unencrypted | workgroup_encrypted | workgroup_unencrypted
	LastJobID               string                    `json:"last_job_id,omitempty"`
	LastAction              string                    `json:"last_action,omitempty"`
	ActionNote              string                    `json:"action_note,omitempty"`
	ScanStatus              string                    `json:"scan_status"`
	LastError               string                    `json:"last_error,omitempty"`
	ScannedAt               *time.Time                `json:"scanned_at,omitempty"`
	UpdatedAt               time.Time                 `json:"updated_at"`
}

// ADBitLockerEscrowRecord stores non-secret msFVE-RecoveryInformation metadata synced from AD DS.
type ADBitLockerEscrowRecord struct {
	ID            string    `json:"id"`
	OrgID         string    `json:"org_id"`
	ObjectGUID    string    `json:"object_guid"`
	ComputerName  string    `json:"computer_name"`
	ComputerDN    string    `json:"computer_dn"`
	RecoveryKeyID string    `json:"recovery_key_id"`
	VolumeGUID    string    `json:"volume_guid,omitempty"`
	CreatedAtAD   string    `json:"created_at_ad,omitempty"`
	AgentID       string    `json:"agent_id,omitempty"`
	SyncedAt      time.Time `json:"synced_at"`
}

// CorrelatedADComputer enriches an AD computer object with RMM agent enrollment & BitLocker escrow data.
type CorrelatedADComputer struct {
	ad.ADComputerEntry
	EnrolledAgentID   string `json:"enrolled_agent_id,omitempty"`
	EnrolledOnline    bool   `json:"enrolled_online,omitempty"`
	MissingRMMAgent   bool   `json:"missing_rmm_agent"`
	BitLockerKeyCount int    `json:"bitlocker_key_count"`
	OSEncrypted       bool   `json:"os_encrypted"`
}

// PrivilegedGroupDrift flags unexpected members inside Tier-0 AD groups (excluding active Phase 5B JIT accounts).
type PrivilegedGroupDrift struct {
	GroupName          string   `json:"group_name"`
	CurrentMembers     []string `json:"current_members"`
	BaselineMembers    []string `json:"baseline_members"`
	UnexpectedMembers  []string `json:"unexpected_members"`
	ActiveJITMembers   []string `json:"active_jit_members,omitempty"`
	BaselineConfigured bool     `json:"baseline_configured"`
}

// ADDirectorySnapshot holds the synced per-tenant Active Directory view.
type ADDirectorySnapshot struct {
	OrgID              string                 `json:"org_id"`
	OrgName            string                 `json:"org_name,omitempty"`
	DomainName         string                 `json:"domain_name"`
	ForestName         string                 `json:"forest_name"`
	DomainDN           string                 `json:"domain_dn"`
	Users              []ad.ADUserEntry       `json:"users"`
	Groups             []ad.ADGroupEntry      `json:"groups"`
	OUs                []string               `json:"ous"`
	Computers          []CorrelatedADComputer `json:"computers"`
	GPOs               []ad.ADGPOEntry        `json:"gpos"`
	Health             ad.ADHealthSummary     `json:"health"`
	RecycleBin         []ad.ADDeletedObject   `json:"recycle_bin"`
	PrivilegedBaseline map[string][]string    `json:"privileged_baseline"`
	PrivilegedDrift    []PrivilegedGroupDrift `json:"privileged_drift"`
	MissingAgentCount  int                    `json:"missing_agent_count"`
	BitLockerEscrowCnt int                    `json:"bitlocker_escrow_count"`
	LastSyncJobID      string                 `json:"last_sync_job_id,omitempty"`
	LastBLSyncJobID    string                 `json:"last_bl_sync_job_id,omitempty"`
	SyncStatus         string                 `json:"sync_status"`
	LastError          string                 `json:"last_error,omitempty"`
	SyncedAt           *time.Time             `json:"synced_at,omitempty"`
	BitLockerSyncedAt  *time.Time             `json:"bitlocker_synced_at,omitempty"`
	UpdatedAt          time.Time              `json:"updated_at"`
}

// ADGPOBackup tracks a GPO backup archive uploaded to SeaweedFS S3.
type ADGPOBackup struct {
	ID         string    `json:"id"`
	OrgID      string    `json:"org_id"`
	GPOGUID    string    `json:"gpo_guid"`
	GPOName    string    `json:"gpo_name"`
	S3Key      string    `json:"s3_key"`
	SizeBytes  int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256,omitempty"`
	BackedUpBy string    `json:"backed_up_by"`
	JobID      string    `json:"job_id,omitempty"`
	Status     string    `json:"status"`
	LastError  string    `json:"last_error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

func computeBitLockerCompliance(domainJoined, osEncrypted bool, escrowCount int) string {
	if !domainJoined {
		if osEncrypted {
			return "workgroup_encrypted"
		}
		return "workgroup_unencrypted"
	}
	if !osEncrypted {
		return "unencrypted"
	}
	if escrowCount > 0 {
		return "encrypted_escrowed"
	}
	return "encrypted_missing_ad_key"
}

func (s *Store) SetAgentBitLockerJob(ctx context.Context, agentID, orgID, action, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_bitlocker_states (agent_id, org_id, last_job_id, last_action, scan_status, last_error, updated_at)
		VALUES ($1, $2, $3, $4, 'running', '', NOW())
		ON CONFLICT (agent_id) DO UPDATE SET
			org_id = EXCLUDED.org_id,
			last_job_id = EXCLUDED.last_job_id,
			last_action = EXCLUDED.last_action,
			scan_status = 'running',
			last_error = '',
			updated_at = NOW()
	`, agentID, orgID, jobID, action)
	return err
}

func (s *Store) CompleteAgentBitLockerJob(ctx context.Context, jobID string, succeeded bool, scan *bitlocker.ScanOutput, errMsg string) (agentID, orgID, action string, matched bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT agent_id::text, org_id::text, last_action FROM agent_bitlocker_states WHERE last_job_id = $1
	`, jobID).Scan(&agentID, &orgID, &action)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", "", false, nil
		}
		return "", "", "", false, err
	}
	if !succeeded || scan == nil {
		_, err = s.pool.Exec(ctx, `
			UPDATE agent_bitlocker_states
			SET scan_status = 'failed', last_error = $2, updated_at = NOW()
			WHERE agent_id = $1
		`, agentID, strings.TrimSpace(errMsg))
		return agentID, orgID, action, true, err
	}

	var osEnc, osProt, hasRP bool
	for _, v := range scan.Volumes {
		isOS := strings.EqualFold(v.VolumeType, "OperatingSystem") || strings.EqualFold(v.MountPoint, "C:")
		if isOS {
			stLower := strings.ToLower(v.VolumeStatus)
			if strings.Contains(stLower, "encrypted") || v.EncryptionPercentage >= 99 {
				osEnc = true
			}
			if strings.EqualFold(v.ProtectionStatus, "On") {
				osProt = true
			}
			for _, kp := range v.KeyProtectors {
				if strings.EqualFold(kp.Type, "RecoveryPassword") {
					hasRP = true
				}
			}
		}
	}
	fveRaw, _ := json.Marshal(scan.FVEPolicy)
	volRaw, _ := json.Marshal(scan.Volumes)
	_, err = s.pool.Exec(ctx, `
		UPDATE agent_bitlocker_states
		SET domain_joined = $2,
		    domain_name = $3,
		    tpm_present = $4,
		    tpm_ready = $5,
		    tpm_enabled = $6,
		    tpm_activated = $7,
		    ad_backup_policy_compliant = $8,
		    fve_policy_json = $9::jsonb,
		    volumes_json = $10::jsonb,
		    os_encrypted = $11,
		    os_protection_on = $12,
		    has_recovery_protector = $13,
		    action_note = $14,
		    scan_status = 'ready',
		    last_error = '',
		    scanned_at = NOW(),
		    updated_at = NOW()
		WHERE agent_id = $1
	`, agentID, scan.DomainJoined, scan.DomainName,
		scan.TPMPresent, scan.TPMReady, scan.TPMEnabled, scan.TPMActivated,
		scan.ADBackupPolicyCompliant, string(fveRaw), string(volRaw),
		osEnc, osProt, hasRP, scan.ActionNote)
	return agentID, orgID, action, true, err
}

func (s *Store) GetAgentBitLockerState(ctx context.Context, agentID string) (*AgentBitLockerState, error) {
	var st AgentBitLockerState
	var fveRaw, volRaw []byte
	var lastJobID *string
	err := s.pool.QueryRow(ctx, `
		SELECT a.id::text, a.org_id::text, o.name, a.hostname,
		       COALESCE(b.domain_joined, COALESCE(i.domain_joined, FALSE)),
		       COALESCE(NULLIF(b.domain_name, ''), COALESCE(i.domain_name, '')),
		       COALESCE(b.tpm_present, COALESCE(i.tpm_ready, FALSE)),
		       COALESCE(b.tpm_ready, COALESCE(i.tpm_ready, FALSE)),
		       COALESCE(b.tpm_enabled, FALSE),
		       COALESCE(b.tpm_activated, FALSE),
		       COALESCE(b.ad_backup_policy_compliant, FALSE),
		       COALESCE(b.fve_policy_json, '{}'::jsonb),
		       COALESCE(b.volumes_json, '[]'::jsonb),
		       COALESCE(b.os_encrypted, COALESCE(i.bitlocker_encrypted, FALSE)),
		       COALESCE(b.os_protection_on, FALSE),
		       COALESCE(b.has_recovery_protector, FALSE),
		       b.last_job_id::text, COALESCE(b.last_action, ''), COALESCE(b.action_note, ''),
		       COALESCE(b.scan_status, 'idle'), COALESCE(b.last_error, ''),
		       b.scanned_at, COALESCE(b.updated_at, a.enrolled_at)
		FROM agents a
		JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_bitlocker_states b ON b.agent_id = a.id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		WHERE a.id = $1
	`, agentID).Scan(
		&st.AgentID, &st.OrgID, &st.OrgName, &st.Hostname,
		&st.DomainJoined, &st.DomainName,
		&st.TPMPresent, &st.TPMReady, &st.TPMEnabled, &st.TPMActivated,
		&st.ADBackupPolicyCompliant, &fveRaw, &volRaw,
		&st.OSEncrypted, &st.OSProtectionOn, &st.HasRecoveryProtector,
		&lastJobID, &st.LastAction, &st.ActionNote,
		&st.ScanStatus, &st.LastError, &st.ScannedAt, &st.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if lastJobID != nil {
		st.LastJobID = *lastJobID
	}
	_ = json.Unmarshal(fveRaw, &st.FVEPolicy)
	_ = json.Unmarshal(volRaw, &st.Volumes)
	if st.Volumes == nil {
		st.Volumes = []bitlocker.VolumeInfo{}
	}
	escrowKeys, _ := s.ListADBitLockerEscrow(ctx, st.OrgID, st.Hostname)
	st.ADEscrowKeys = escrowKeys
	st.ADEscrowCount = len(escrowKeys)
	st.ComplianceState = computeBitLockerCompliance(st.DomainJoined, st.OSEncrypted, st.ADEscrowCount)
	return &st, nil
}

func (s *Store) ListBitLockerOverview(ctx context.Context, orgID string) ([]AgentBitLockerState, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.org_id::text, o.name, a.hostname,
		       COALESCE(b.domain_joined, COALESCE(i.domain_joined, FALSE)),
		       COALESCE(NULLIF(b.domain_name, ''), COALESCE(i.domain_name, '')),
		       COALESCE(b.tpm_present, COALESCE(i.tpm_ready, FALSE)),
		       COALESCE(b.tpm_ready, COALESCE(i.tpm_ready, FALSE)),
		       COALESCE(b.tpm_enabled, FALSE),
		       COALESCE(b.tpm_activated, FALSE),
		       COALESCE(b.ad_backup_policy_compliant, FALSE),
		       COALESCE(b.fve_policy_json, '{}'::jsonb),
		       COALESCE(b.volumes_json, '[]'::jsonb),
		       COALESCE(b.os_encrypted, COALESCE(i.bitlocker_encrypted, FALSE)),
		       COALESCE(b.os_protection_on, FALSE),
		       COALESCE(b.has_recovery_protector, FALSE),
		       b.last_job_id::text, COALESCE(b.last_action, ''), COALESCE(b.action_note, ''),
		       COALESCE(b.scan_status, 'idle'), COALESCE(b.last_error, ''),
		       b.scanned_at, COALESCE(b.updated_at, a.enrolled_at),
		       (SELECT COUNT(*) FROM ad_bitlocker_escrow e
		        WHERE e.org_id = a.org_id AND lower(e.computer_name) = lower(split_part(a.hostname, '.', 1)))
		FROM agents a
		JOIN organizations o ON o.id = a.org_id
		LEFT JOIN agent_bitlocker_states b ON b.agent_id = a.id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		WHERE ($1 = '' OR a.org_id::text = $1)
		ORDER BY o.name ASC, a.hostname ASC
	`, strings.TrimSpace(orgID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AgentBitLockerState
	for rows.Next() {
		var st AgentBitLockerState
		var fveRaw, volRaw []byte
		var lastJobID *string
		if err := rows.Scan(
			&st.AgentID, &st.OrgID, &st.OrgName, &st.Hostname,
			&st.DomainJoined, &st.DomainName,
			&st.TPMPresent, &st.TPMReady, &st.TPMEnabled, &st.TPMActivated,
			&st.ADBackupPolicyCompliant, &fveRaw, &volRaw,
			&st.OSEncrypted, &st.OSProtectionOn, &st.HasRecoveryProtector,
			&lastJobID, &st.LastAction, &st.ActionNote,
			&st.ScanStatus, &st.LastError, &st.ScannedAt, &st.UpdatedAt,
			&st.ADEscrowCount,
		); err != nil {
			return nil, err
		}
		if lastJobID != nil {
			st.LastJobID = *lastJobID
		}
		_ = json.Unmarshal(fveRaw, &st.FVEPolicy)
		_ = json.Unmarshal(volRaw, &st.Volumes)
		if st.Volumes == nil {
			st.Volumes = []bitlocker.VolumeInfo{}
		}
		st.ComplianceState = computeBitLockerCompliance(st.DomainJoined, st.OSEncrypted, st.ADEscrowCount)
		out = append(out, st)
	}
	if out == nil {
		out = []AgentBitLockerState{}
	}
	return out, rows.Err()
}

func (s *Store) SetADBitLockerSyncJob(ctx context.Context, orgID, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ad_directory_snapshots (org_id, last_bl_sync_job_id, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (org_id) DO UPDATE SET
			last_bl_sync_job_id = EXCLUDED.last_bl_sync_job_id,
			updated_at = NOW()
	`, orgID, jobID)
	return err
}

func (s *Store) CompleteADBitLockerSyncJob(ctx context.Context, jobID string, succeeded bool, out *ad.ADBitLockerMetaOutput, errMsg string) (orgID string, matched bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT org_id::text FROM ad_directory_snapshots WHERE last_bl_sync_job_id = $1
	`, jobID).Scan(&orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	if !succeeded || out == nil {
		_, err = s.pool.Exec(ctx, `
			UPDATE ad_directory_snapshots SET last_error = $2, updated_at = NOW() WHERE org_id = $1
		`, orgID, strings.TrimSpace(errMsg))
		return orgID, true, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return orgID, true, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM ad_bitlocker_escrow WHERE org_id = $1`, orgID); err != nil {
		return orgID, true, err
	}
	for _, it := range out.Items {
		guid := strings.TrimSpace(it.ObjectGUID)
		if guid == "" {
			guid = uuid.NewString()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ad_bitlocker_escrow (id, org_id, object_guid, computer_name, computer_dn, recovery_key_id, volume_guid, created_at_ad, synced_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
			ON CONFLICT (org_id, object_guid) DO UPDATE SET
				computer_name = EXCLUDED.computer_name,
				computer_dn = EXCLUDED.computer_dn,
				recovery_key_id = EXCLUDED.recovery_key_id,
				volume_guid = EXCLUDED.volume_guid,
				created_at_ad = EXCLUDED.created_at_ad,
				synced_at = NOW()
		`, uuid.NewString(), orgID, guid, it.ComputerName, it.ComputerDN, it.RecoveryKeyID, it.VolumeGUID, it.CreatedAtAD); err != nil {
			return orgID, true, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE ad_directory_snapshots SET bitlocker_synced_at = NOW(), last_error = '', updated_at = NOW() WHERE org_id = $1
	`, orgID); err != nil {
		return orgID, true, err
	}
	if err := tx.Commit(ctx); err != nil {
		return orgID, true, err
	}
	return orgID, true, nil
}

func (s *Store) ListADBitLockerEscrow(ctx context.Context, orgID, computerNameFilter string) ([]ADBitLockerEscrowRecord, error) {
	shortFilter := strings.ToLower(strings.TrimSpace(strings.Split(computerNameFilter, ".")[0]))
	rows, err := s.pool.Query(ctx, `
		SELECT e.id::text, e.org_id::text, e.object_guid, e.computer_name, e.computer_dn,
		       e.recovery_key_id, e.volume_guid, e.created_at_ad,
		       COALESCE((SELECT a.id::text FROM agents a WHERE a.org_id = e.org_id AND lower(split_part(a.hostname, '.', 1)) = lower(e.computer_name) LIMIT 1), ''),
		       e.synced_at
		FROM ad_bitlocker_escrow e
		WHERE ($1 = '' OR e.org_id::text = $1)
		  AND ($2 = '' OR lower(e.computer_name) = $2)
		ORDER BY e.computer_name ASC, e.created_at_ad DESC
	`, orgID, shortFilter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ADBitLockerEscrowRecord
	for rows.Next() {
		var r ADBitLockerEscrowRecord
		if err := rows.Scan(
			&r.ID, &r.OrgID, &r.ObjectGUID, &r.ComputerName, &r.ComputerDN,
			&r.RecoveryKeyID, &r.VolumeGUID, &r.CreatedAtAD, &r.AgentID, &r.SyncedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if out == nil {
		out = []ADBitLockerEscrowRecord{}
	}
	return out, rows.Err()
}

func (s *Store) GetADBitLockerEscrowByID(ctx context.Context, id string) (*ADBitLockerEscrowRecord, error) {
	var r ADBitLockerEscrowRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, org_id::text, object_guid, computer_name, computer_dn, recovery_key_id, volume_guid, created_at_ad, synced_at
		FROM ad_bitlocker_escrow WHERE id = $1
	`, id).Scan(&r.ID, &r.OrgID, &r.ObjectGUID, &r.ComputerName, &r.ComputerDN, &r.RecoveryKeyID, &r.VolumeGUID, &r.CreatedAtAD, &r.SyncedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ============================================================================
// Phase 6B: Active Directory Directory Snapshots, Correlation, Drift & GPOs
// ============================================================================

func (s *Store) SetADDirectorySyncJob(ctx context.Context, orgID, jobID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ad_directory_snapshots (org_id, last_sync_job_id, sync_status, last_error, updated_at)
		VALUES ($1, $2, 'syncing', '', NOW())
		ON CONFLICT (org_id) DO UPDATE SET
			last_sync_job_id = EXCLUDED.last_sync_job_id,
			sync_status = 'syncing',
			last_error = '',
			updated_at = NOW()
	`, orgID, jobID)
	return err
}

func (s *Store) CompleteADDirectorySyncJob(ctx context.Context, jobID string, succeeded bool, out *ad.DirectorySyncOutput, errMsg string) (orgID string, matched bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT org_id::text FROM ad_directory_snapshots WHERE last_sync_job_id = $1
	`, jobID).Scan(&orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	if !succeeded || out == nil {
		_, err = s.pool.Exec(ctx, `
			UPDATE ad_directory_snapshots SET sync_status = 'failed', last_error = $2, updated_at = NOW() WHERE org_id = $1
		`, orgID, strings.TrimSpace(errMsg))
		return orgID, true, err
	}

	usersRaw, _ := json.Marshal(out.Users)
	groupsRaw, _ := json.Marshal(out.Groups)
	ousRaw, _ := json.Marshal(out.OUs)
	compsRaw, _ := json.Marshal(out.Computers)
	gposRaw, _ := json.Marshal(out.GPOs)
	healthRaw, _ := json.Marshal(out.Health)
	binRaw, _ := json.Marshal(out.RecycleBin)
	_, err = s.pool.Exec(ctx, `
		UPDATE ad_directory_snapshots
		SET domain_name = $2,
		    forest_name = $3,
		    domain_dn = $4,
		    users_json = $5::jsonb,
		    groups_json = $6::jsonb,
		    ous_json = $7::jsonb,
		    computers_json = $8::jsonb,
		    gpos_json = $9::jsonb,
		    health_json = $10::jsonb,
		    recycle_bin_json = $11::jsonb,
		    sync_status = 'ready',
		    last_error = '',
		    synced_at = NOW(),
		    updated_at = NOW()
		WHERE org_id = $1
	`, orgID, out.DomainName, out.ForestName, out.DomainDN,
		string(usersRaw), string(groupsRaw), string(ousRaw), string(compsRaw),
		string(gposRaw), string(healthRaw), string(binRaw))
	return orgID, true, err
}

// SaveADPrivilegedBaseline stores the accepted member list for each Tier-0 group for drift detection.
func (s *Store) SaveADPrivilegedBaseline(ctx context.Context, orgID string, baseline map[string][]string) error {
	raw, _ := json.Marshal(baseline)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ad_directory_snapshots (org_id, privileged_baseline_json, updated_at)
		VALUES ($1, $2::jsonb, NOW())
		ON CONFLICT (org_id) DO UPDATE SET
			privileged_baseline_json = EXCLUDED.privileged_baseline_json,
			updated_at = NOW()
	`, orgID, string(raw))
	return err
}

func (s *Store) GetADDirectorySnapshot(ctx context.Context, orgID string) (*ADDirectorySnapshot, error) {
	var snap ADDirectorySnapshot
	var usersRaw, groupsRaw, ousRaw, compsRaw, gposRaw, healthRaw, binRaw, baseRaw []byte
	var syncJobID, blJobID *string
	err := s.pool.QueryRow(ctx, `
		SELECT o.id::text, o.name,
		       COALESCE(NULLIF(s.domain_name, ''), COALESCE(c.domain_name, '')),
		       COALESCE(NULLIF(s.forest_name, ''), COALESCE(c.forest_name, '')),
		       COALESCE(NULLIF(s.domain_dn, ''), COALESCE(c.domain_dn, '')),
		       COALESCE(s.users_json, '[]'::jsonb),
		       COALESCE(s.groups_json, '[]'::jsonb),
		       COALESCE(s.ous_json, '[]'::jsonb),
		       COALESCE(s.computers_json, '[]'::jsonb),
		       COALESCE(s.gpos_json, '[]'::jsonb),
		       COALESCE(s.health_json, '{}'::jsonb),
		       COALESCE(s.recycle_bin_json, '[]'::jsonb),
		       COALESCE(s.privileged_baseline_json, '{}'::jsonb),
		       s.last_sync_job_id::text, s.last_bl_sync_job_id::text,
		       COALESCE(s.sync_status, 'idle'), COALESCE(s.last_error, ''),
		       s.synced_at, s.bitlocker_synced_at, COALESCE(s.updated_at, o.created_at)
		FROM organizations o
		LEFT JOIN ad_directory_snapshots s ON s.org_id = o.id
		LEFT JOIN tenant_ad_configs c ON c.org_id = o.id
		WHERE o.id = $1
	`, orgID).Scan(
		&snap.OrgID, &snap.OrgName, &snap.DomainName, &snap.ForestName, &snap.DomainDN,
		&usersRaw, &groupsRaw, &ousRaw, &compsRaw, &gposRaw, &healthRaw, &binRaw, &baseRaw,
		&syncJobID, &blJobID, &snap.SyncStatus, &snap.LastError,
		&snap.SyncedAt, &snap.BitLockerSyncedAt, &snap.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if syncJobID != nil {
		snap.LastSyncJobID = *syncJobID
	}
	if blJobID != nil {
		snap.LastBLSyncJobID = *blJobID
	}

	var rawComps []ad.ADComputerEntry
	_ = json.Unmarshal(usersRaw, &snap.Users)
	_ = json.Unmarshal(groupsRaw, &snap.Groups)
	_ = json.Unmarshal(ousRaw, &snap.OUs)
	_ = json.Unmarshal(compsRaw, &rawComps)
	_ = json.Unmarshal(gposRaw, &snap.GPOs)
	_ = json.Unmarshal(healthRaw, &snap.Health)
	_ = json.Unmarshal(binRaw, &snap.RecycleBin)
	_ = json.Unmarshal(baseRaw, &snap.PrivilegedBaseline)

	if snap.Users == nil {
		snap.Users = []ad.ADUserEntry{}
	}
	if snap.Groups == nil {
		snap.Groups = []ad.ADGroupEntry{}
	}
	if snap.OUs == nil {
		snap.OUs = []string{}
	}
	if snap.GPOs == nil {
		snap.GPOs = []ad.ADGPOEntry{}
	}
	if snap.RecycleBin == nil {
		snap.RecycleBin = []ad.ADDeletedObject{}
	}
	if snap.PrivilegedBaseline == nil {
		snap.PrivilegedBaseline = map[string][]string{}
	}

	// Correlate AD Computers against enrolled RMM agents & AD BitLocker escrow records
	type agMatch struct {
		id  string
		enc bool
	}
	agentByHost := map[string]agMatch{}
	if agRows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.hostname, COALESCE(b.os_encrypted, COALESCE(i.bitlocker_encrypted, FALSE))
		FROM agents a
		LEFT JOIN agent_bitlocker_states b ON b.agent_id = a.id
		LEFT JOIN agent_inventories i ON i.agent_id = a.id
		WHERE a.org_id = $1
	`, orgID); err == nil {
		defer agRows.Close()
		for agRows.Next() {
			var id, host string
			var enc bool
			if agRows.Scan(&id, &host, &enc) == nil {
				short := strings.ToLower(strings.TrimSpace(strings.Split(host, ".")[0]))
				agentByHost[short] = agMatch{id: id, enc: enc}
			}
		}
	}

	escrowByComp := map[string]int{}
	if escRows, err := s.ListADBitLockerEscrow(ctx, orgID, ""); err == nil {
		snap.BitLockerEscrowCnt = len(escRows)
		for _, e := range escRows {
			escrowByComp[strings.ToLower(strings.TrimSpace(e.ComputerName))]++
		}
	}

	snap.Computers = make([]CorrelatedADComputer, 0, len(rawComps))
	for _, c := range rawComps {
		short := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(c.Name, "$")))
		cor := CorrelatedADComputer{
			ADComputerEntry:   c,
			BitLockerKeyCount: escrowByComp[short],
		}
		if m, ok := agentByHost[short]; ok {
			cor.EnrolledAgentID = m.id
			cor.OSEncrypted = m.enc
			cor.MissingRMMAgent = false
		} else {
			cor.MissingRMMAgent = true
			if c.Enabled {
				snap.MissingAgentCount++
			}
		}
		snap.Computers = append(snap.Computers, cor)
	}

	// Compute Tier-0 Privileged Group Drift excluding active Phase 5B JIT sessions!
	activeJIT := map[string]bool{}
	if jitRows, err := s.pool.Query(ctx, `
		SELECT sam_account_name FROM jit_ad_sessions WHERE org_id = $1 AND status IN ('provisioning', 'active')
	`, orgID); err == nil {
		defer jitRows.Close()
		for jitRows.Next() {
			var sam string
			if jitRows.Scan(&sam) == nil {
				activeJIT[strings.ToLower(strings.TrimSpace(sam))] = true
			}
		}
	}

	snap.PrivilegedDrift = []PrivilegedGroupDrift{}
	for _, g := range snap.Groups {
		if !g.IsTier0 {
			continue
		}
		base, hasBase := snap.PrivilegedBaseline[g.Name]
		baseSet := map[string]bool{}
		for _, b := range base {
			baseSet[strings.ToLower(strings.TrimSpace(b))] = true
		}
		var unexpected, jitMembers []string
		for _, m := range g.Members {
			ml := strings.ToLower(strings.TrimSpace(m))
			if activeJIT[ml] {
				jitMembers = append(jitMembers, m)
				continue
			}
			if hasBase && !baseSet[ml] {
				unexpected = append(unexpected, m)
			}
		}
		sort.Strings(unexpected)
		sort.Strings(jitMembers)
		snap.PrivilegedDrift = append(snap.PrivilegedDrift, PrivilegedGroupDrift{
			GroupName:          g.Name,
			CurrentMembers:     g.Members,
			BaselineMembers:    base,
			UnexpectedMembers:  unexpected,
			ActiveJITMembers:   jitMembers,
			BaselineConfigured: hasBase,
		})
	}
	return &snap, nil
}

func (s *Store) CreateADGPOBackup(ctx context.Context, b ADGPOBackup) (*ADGPOBackup, error) {
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	if b.Status == "" {
		b.Status = "pending"
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ad_gpo_backups (id, org_id, gpo_guid, gpo_name, s3_key, backed_up_by, job_id, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::uuid, $8, NOW(), NOW())
	`, b.ID, b.OrgID, b.GPOGUID, b.GPOName, b.S3Key, b.BackedUpBy, b.JobID, b.Status)
	if err != nil {
		return nil, err
	}
	b.CreatedAt = time.Now().UTC()
	return &b, nil
}

func (s *Store) CompleteADGPOBackupJob(ctx context.Context, jobID string, succeeded bool, out *ad.GPOBackupOutput, errMsg string) (orgID string, matched bool, err error) {
	var id string
	err = s.pool.QueryRow(ctx, `
		SELECT id::text, org_id::text FROM ad_gpo_backups WHERE job_id = $1
	`, jobID).Scan(&id, &orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	if !succeeded || out == nil {
		_, err = s.pool.Exec(ctx, `
			UPDATE ad_gpo_backups SET status = 'failed', last_error = $2, updated_at = NOW() WHERE id = $1
		`, id, strings.TrimSpace(errMsg))
		return orgID, true, err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE ad_gpo_backups
		SET gpo_name = CASE WHEN $2 <> '' THEN $2 ELSE gpo_name END,
		    size_bytes = $3,
		    sha256 = $4,
		    status = 'completed',
		    last_error = '',
		    updated_at = NOW()
		WHERE id = $1
	`, id, out.GPOName, out.SizeBytes, out.SHA256)
	return orgID, true, err
}

func (s *Store) ListADGPOBackups(ctx context.Context, orgID string) ([]ADGPOBackup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, org_id::text, gpo_guid, gpo_name, s3_key, size_bytes, sha256,
		       backed_up_by, COALESCE(job_id::text, ''), status, last_error, created_at
		FROM ad_gpo_backups
		WHERE ($1 = '' OR org_id::text = $1)
		ORDER BY created_at DESC
		LIMIT 100
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ADGPOBackup
	for rows.Next() {
		var b ADGPOBackup
		if err := rows.Scan(&b.ID, &b.OrgID, &b.GPOGUID, &b.GPOName, &b.S3Key, &b.SizeBytes, &b.SHA256, &b.BackedUpBy, &b.JobID, &b.Status, &b.LastError, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if out == nil {
		out = []ADGPOBackup{}
	}
	return out, rows.Err()
}

func (s *Store) GetADGPOBackup(ctx context.Context, id string) (*ADGPOBackup, error) {
	var b ADGPOBackup
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, org_id::text, gpo_guid, gpo_name, s3_key, size_bytes, sha256,
		       backed_up_by, COALESCE(job_id::text, ''), status, last_error, created_at
		FROM ad_gpo_backups WHERE id = $1
	`, id).Scan(&b.ID, &b.OrgID, &b.GPOGUID, &b.GPOName, &b.S3Key, &b.SizeBytes, &b.SHA256, &b.BackedUpBy, &b.JobID, &b.Status, &b.LastError, &b.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &b, nil
}
