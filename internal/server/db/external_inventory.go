package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/extinv"
	"github.com/jackc/pgx/v5"
)

// ExternalInventoryAsset represents an asset report ingested from a GLPI-Agent
// (JSON) or OCS-Inventory agent (XML), optionally correlated with an enrolled rmm-agent.
type ExternalInventoryAsset struct {
	ID            string          `json:"id"`
	OrgID         string          `json:"org_id"`
	OrgName       string          `json:"org_name,omitempty"`
	AgentID       string          `json:"agent_id,omitempty"`
	AgentHostname string          `json:"agent_hostname,omitempty"`
	Source        string          `json:"source"` // glpi | ocs
	DeviceID      string          `json:"device_id"`
	Hostname      string          `json:"hostname"`
	Domain        string          `json:"domain,omitempty"`
	UserName      string          `json:"user_name,omitempty"`
	AgentVersion  string          `json:"agent_version,omitempty"`
	Manufacturer  string          `json:"manufacturer,omitempty"`
	Model         string          `json:"model,omitempty"`
	SerialNumber  string          `json:"serial_number,omitempty"`
	AssetTag      string          `json:"asset_tag,omitempty"`
	UUID          string          `json:"uuid,omitempty"`
	BIOSVersion   string          `json:"bios_version,omitempty"`
	BIOSDate      string          `json:"bios_date,omitempty"`
	ChassisType   string          `json:"chassis_type,omitempty"`
	OSName        string          `json:"os_name,omitempty"`
	OSVersion     string          `json:"os_version,omitempty"`
	OSBuild       string          `json:"os_build,omitempty"`
	OSArch        string          `json:"os_arch,omitempty"`
	CPUName       string          `json:"cpu_name,omitempty"`
	CPUCores      int             `json:"cpu_cores"`
	CPULogical    int             `json:"cpu_logical"`
	RAMMB         int64           `json:"ram_mb"`
	IPAddresses   []string        `json:"ip_addresses"`
	MACAddresses  []string        `json:"mac_addresses"`
	MonitorCount  int             `json:"monitor_count"`
	MemoryCount   int             `json:"memory_count"`
	StorageCount  int             `json:"storage_count"`
	DriveCount    int             `json:"drive_count"`
	NetworkCount  int             `json:"network_count"`
	PrinterCount  int             `json:"printer_count"`
	BatteryCount  int             `json:"battery_count"`
	USBCount      int             `json:"usb_count"`
	VideoCount    int             `json:"video_count"`
	VMCount       int             `json:"vm_count"`
	SoftwareCount int             `json:"software_count"`
	Details       json.RawMessage `json:"details,omitempty"`
	CollectedAt   time.Time       `json:"collected_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// GetActiveEnrollmentToken validates a non-revoked, non-expired enrollment token
// without incrementing used_count (for recurring GLPI/OCS inventory submissions).
func (s *Store) GetActiveEnrollmentToken(ctx context.Context, tokenStr string) (*EnrollmentToken, error) {
	tokenStr = strings.TrimSpace(tokenStr)
	if tokenStr == "" {
		return nil, errors.New("enrollment token is required")
	}
	var tok EnrollmentToken
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, org_id::text, label, token, max_uses, used_count, expires_at, revoked, created_at
		FROM enrollment_tokens
		WHERE token = $1
	`, tokenStr).Scan(&tok.ID, &tok.OrgID, &tok.Label, &tok.Token, &tok.MaxUses, &tok.UsedCount,
		&tok.ExpiresAt, &tok.Revoked, &tok.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("invalid enrollment token")
	}
	if err != nil {
		return nil, err
	}
	if tok.Revoked {
		return nil, errors.New("enrollment token is revoked")
	}
	if tok.ExpiresAt != nil && time.Now().After(*tok.ExpiresAt) {
		return nil, errors.New("enrollment token expired")
	}
	return &tok, nil
}

// UpsertExternalInventoryAsset saves a normalized GLPI/OCS asset report and
// attempts to link it to an enrolled rmm-agent in the same org via cleaned
// serial number or short hostname.
func (s *Store) UpsertExternalInventoryAsset(ctx context.Context, orgID string, a *extinv.NormalizedAsset) (*ExternalInventoryAsset, error) {
	if a == nil {
		return nil, errors.New("asset is required")
	}
	source := strings.ToLower(strings.TrimSpace(a.Source))
	if source != "glpi" && source != "ocs" {
		return nil, errors.New("source must be glpi or ocs")
	}
	deviceID := strings.TrimSpace(a.DeviceID)
	if deviceID == "" {
		deviceID = strings.TrimSpace(a.SerialNumber)
	}
	if deviceID == "" {
		deviceID = strings.TrimSpace(a.Hostname)
	}
	if deviceID == "" {
		return nil, errors.New("asset is missing device_id, serial_number, and hostname")
	}

	var matchedAgentID *string
	serial := extinv.CleanSerial(a.SerialNumber)
	if serial != "" {
		var aid string
		if err := s.pool.QueryRow(ctx, `
			SELECT agent_id::text
			FROM agent_inventories
			WHERE org_id = $1 AND LOWER(serial_number) = LOWER($2)
			ORDER BY updated_at DESC
			LIMIT 1
		`, orgID, serial).Scan(&aid); err == nil && aid != "" {
			matchedAgentID = &aid
		}
	}
	if matchedAgentID == nil && strings.TrimSpace(a.Hostname) != "" {
		shortHost := strings.ToLower(strings.SplitN(strings.TrimSpace(a.Hostname), ".", 2)[0])
		if shortHost != "" {
			var aid string
			if err := s.pool.QueryRow(ctx, `
				SELECT id::text
				FROM agents
				WHERE org_id = $1 AND LOWER(split_part(hostname, '.', 1)) = $2
				ORDER BY last_seen_at DESC
				LIMIT 1
			`, orgID, shortHost).Scan(&aid); err == nil && aid != "" {
				matchedAgentID = &aid
			}
		}
	}

	ips := a.IPAddresses
	if ips == nil {
		ips = []string{}
	}
	macs := a.MACAddresses
	if macs == nil {
		macs = []string{}
	}
	ipsB, _ := json.Marshal(ips)
	macsB, _ := json.Marshal(macs)
	detailsB, _ := json.Marshal(a.Details)
	collected := a.CollectedAt
	if collected.IsZero() {
		collected = time.Now().UTC()
	}

	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO external_inventory_assets (
			id, org_id, agent_id, source, device_id, hostname, domain, user_name, agent_version,
			manufacturer, model, serial_number, asset_tag, uuid, bios_version, bios_date, chassis_type,
			os_name, os_version, os_build, os_arch, cpu_name, cpu_cores, cpu_logical, ram_mb,
			ip_addresses, mac_addresses,
			monitor_count, memory_count, storage_count, drive_count, network_count,
			printer_count, battery_count, usb_count, video_count, vm_count, software_count,
			details, collected_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9,
			$10, $11, $12, $13, $14, $15, $16, $17,
			$18, $19, $20, $21, $22, $23, $24, $25,
			$26, $27,
			$28, $29, $30, $31, $32,
			$33, $34, $35, $36, $37, $38,
			$39, $40, NOW()
		)
		ON CONFLICT (org_id, source, device_id) DO UPDATE SET
			agent_id       = COALESCE(EXCLUDED.agent_id, external_inventory_assets.agent_id),
			hostname       = EXCLUDED.hostname,
			domain         = EXCLUDED.domain,
			user_name      = EXCLUDED.user_name,
			agent_version  = EXCLUDED.agent_version,
			manufacturer   = EXCLUDED.manufacturer,
			model          = EXCLUDED.model,
			serial_number  = EXCLUDED.serial_number,
			asset_tag      = EXCLUDED.asset_tag,
			uuid           = EXCLUDED.uuid,
			bios_version   = EXCLUDED.bios_version,
			bios_date      = EXCLUDED.bios_date,
			chassis_type   = EXCLUDED.chassis_type,
			os_name        = EXCLUDED.os_name,
			os_version     = EXCLUDED.os_version,
			os_build       = EXCLUDED.os_build,
			os_arch        = EXCLUDED.os_arch,
			cpu_name       = EXCLUDED.cpu_name,
			cpu_cores      = EXCLUDED.cpu_cores,
			cpu_logical    = EXCLUDED.cpu_logical,
			ram_mb         = EXCLUDED.ram_mb,
			ip_addresses   = EXCLUDED.ip_addresses,
			mac_addresses  = EXCLUDED.mac_addresses,
			monitor_count  = EXCLUDED.monitor_count,
			memory_count   = EXCLUDED.memory_count,
			storage_count  = EXCLUDED.storage_count,
			drive_count    = EXCLUDED.drive_count,
			network_count  = EXCLUDED.network_count,
			printer_count  = EXCLUDED.printer_count,
			battery_count  = EXCLUDED.battery_count,
			usb_count      = EXCLUDED.usb_count,
			video_count    = EXCLUDED.video_count,
			vm_count       = EXCLUDED.vm_count,
			software_count = EXCLUDED.software_count,
			details        = EXCLUDED.details,
			collected_at   = EXCLUDED.collected_at,
			updated_at     = NOW()
		RETURNING id::text
	`,
		uuid.NewString(), orgID, matchedAgentID, source, deviceID,
		strings.TrimSpace(a.Hostname), strings.TrimSpace(a.Domain), strings.TrimSpace(a.UserName), strings.TrimSpace(a.AgentVersion),
		strings.TrimSpace(a.Manufacturer), strings.TrimSpace(a.Model), serial, strings.TrimSpace(a.AssetTag),
		strings.TrimSpace(a.UUID), strings.TrimSpace(a.BIOSVersion), strings.TrimSpace(a.BIOSDate), strings.TrimSpace(a.ChassisType),
		strings.TrimSpace(a.OSName), strings.TrimSpace(a.OSVersion), strings.TrimSpace(a.OSBuild), strings.TrimSpace(a.OSArch),
		strings.TrimSpace(a.CPUName), a.CPUCores, a.CPULogical, a.RAMMB,
		ipsB, macsB,
		len(a.Details.Monitors), len(a.Details.Memories), len(a.Details.Storages), len(a.Details.Drives), len(a.Details.Networks),
		len(a.Details.Printers), len(a.Details.Batteries), len(a.Details.USBDevices), len(a.Details.Videos), len(a.Details.VirtualMachines), len(a.Details.Software),
		detailsB, collected,
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetExternalInventoryAsset(ctx, id)
}

func scanExternalInventoryAsset(row pgx.Row, includeDetails bool) (*ExternalInventoryAsset, error) {
	var e ExternalInventoryAsset
	var ipsB, macsB, detailsB []byte
	if includeDetails {
		err := row.Scan(
			&e.ID, &e.OrgID, &e.OrgName, &e.AgentID, &e.AgentHostname,
			&e.Source, &e.DeviceID, &e.Hostname, &e.Domain, &e.UserName, &e.AgentVersion,
			&e.Manufacturer, &e.Model, &e.SerialNumber, &e.AssetTag, &e.UUID,
			&e.BIOSVersion, &e.BIOSDate, &e.ChassisType,
			&e.OSName, &e.OSVersion, &e.OSBuild, &e.OSArch,
			&e.CPUName, &e.CPUCores, &e.CPULogical, &e.RAMMB,
			&ipsB, &macsB,
			&e.MonitorCount, &e.MemoryCount, &e.StorageCount, &e.DriveCount, &e.NetworkCount,
			&e.PrinterCount, &e.BatteryCount, &e.USBCount, &e.VideoCount, &e.VMCount, &e.SoftwareCount,
			&detailsB, &e.CollectedAt, &e.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		e.Details = detailsB
	} else {
		err := row.Scan(
			&e.ID, &e.OrgID, &e.OrgName, &e.AgentID, &e.AgentHostname,
			&e.Source, &e.DeviceID, &e.Hostname, &e.Domain, &e.UserName, &e.AgentVersion,
			&e.Manufacturer, &e.Model, &e.SerialNumber, &e.AssetTag, &e.UUID,
			&e.BIOSVersion, &e.BIOSDate, &e.ChassisType,
			&e.OSName, &e.OSVersion, &e.OSBuild, &e.OSArch,
			&e.CPUName, &e.CPUCores, &e.CPULogical, &e.RAMMB,
			&ipsB, &macsB,
			&e.MonitorCount, &e.MemoryCount, &e.StorageCount, &e.DriveCount, &e.NetworkCount,
			&e.PrinterCount, &e.BatteryCount, &e.USBCount, &e.VideoCount, &e.VMCount, &e.SoftwareCount,
			&e.CollectedAt, &e.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
	}
	_ = json.Unmarshal(ipsB, &e.IPAddresses)
	_ = json.Unmarshal(macsB, &e.MACAddresses)
	if e.IPAddresses == nil {
		e.IPAddresses = []string{}
	}
	if e.MACAddresses == nil {
		e.MACAddresses = []string{}
	}
	return &e, nil
}

const extInvBaseCols = `
	e.id::text, e.org_id::text, COALESCE(o.name, ''), COALESCE(e.agent_id::text, ''), COALESCE(a.hostname, ''),
	e.source, e.device_id, e.hostname, e.domain, e.user_name, e.agent_version,
	e.manufacturer, e.model, e.serial_number, e.asset_tag, e.uuid,
	e.bios_version, e.bios_date, e.chassis_type,
	e.os_name, e.os_version, e.os_build, e.os_arch,
	e.cpu_name, e.cpu_cores, e.cpu_logical, e.ram_mb,
	e.ip_addresses, e.mac_addresses,
	e.monitor_count, e.memory_count, e.storage_count, e.drive_count, e.network_count,
	e.printer_count, e.battery_count, e.usb_count, e.video_count, e.vm_count, e.software_count
`

func (s *Store) ListExternalInventoryAssets(ctx context.Context, orgID, source string) ([]ExternalInventoryAsset, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+extInvBaseCols+`, e.collected_at, e.updated_at
		FROM external_inventory_assets e
		LEFT JOIN organizations o ON o.id = e.org_id
		LEFT JOIN agents a ON a.id = e.agent_id
		WHERE ($1 = '' OR e.org_id::text = $1)
		  AND ($2 = '' OR e.source = $2)
		ORDER BY e.updated_at DESC
	`, strings.TrimSpace(orgID), strings.ToLower(strings.TrimSpace(source)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExternalInventoryAsset{}
	for rows.Next() {
		item, err := scanExternalInventoryAsset(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (s *Store) GetExternalInventoryAsset(ctx context.Context, id string) (*ExternalInventoryAsset, error) {
	return scanExternalInventoryAsset(s.pool.QueryRow(ctx, `
		SELECT `+extInvBaseCols+`, e.details, e.collected_at, e.updated_at
		FROM external_inventory_assets e
		LEFT JOIN organizations o ON o.id = e.org_id
		LEFT JOIN agents a ON a.id = e.agent_id
		WHERE e.id = $1
	`, strings.TrimSpace(id)), true)
}

func (s *Store) DeleteExternalInventoryAsset(ctx context.Context, id string) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM external_inventory_assets WHERE id = $1`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
