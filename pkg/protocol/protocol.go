package protocol

import (
	"encoding/json"
	"time"
)

// Envelope wraps all WebSocket messages exchanged over the mTLS channel.
type Envelope struct {
	Type      string          `json:"type"`
	Timestamp time.Time       `json:"timestamp"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

const (
	// Agent -> Server message types
	MsgAgentHello           = "agent.hello"
	MsgAgentHeartbeat       = "agent.heartbeat"
	MsgAgentWinUpdateReport = "agent.winupdate_report"
	MsgAgentInventoryReport = "agent.inventory_report"
	MsgAgentTelemetry       = "agent.telemetry"
	MsgJobAck               = "job.ack"
	MsgJobOutput            = "job.output"
	MsgJobResult            = "job.result"
	MsgBackstageResp        = "backstage.resp"
	MsgTermOutput           = "term.output"
	MsgTermClosed           = "term.closed"

	// Server -> Agent message types
	MsgServerWelcome = "server.welcome"
	MsgJobDispatch   = "job.dispatch"
	MsgJobCancel     = "job.cancel"
	MsgBackstageReq  = "backstage.req"
	MsgTermOpen      = "term.open"
	MsgTermInput     = "term.input"
	MsgTermResize    = "term.resize"
	MsgTermClose     = "term.close"
)

// EnrollRequest is sent by an un-enrolled agent presenting a bootstrap token and CSR.
type EnrollRequest struct {
	Token      string `json:"token"`
	CSRPEM     string `json:"csr_pem"`
	Hostname   string `json:"hostname"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	OSVersion  string `json:"os_version"`
	AgentVer   string `json:"agent_version"`
	RustDeskID string `json:"rustdesk_id,omitempty"`
}

// EnrollResponse returns the issued mTLS client certificate, CA chain, pinned Ed25519 script verification key,
// and optional self-hosted RustDesk relay configuration + bundled installer path.
type EnrollResponse struct {
	AgentID              string `json:"agent_id"`
	OrgID                string `json:"org_id"`
	ClientCertPEM        string `json:"client_cert_pem"`
	CACertPEM            string `json:"ca_cert_pem"`
	ScriptSignPubKeyHex  string `json:"script_sign_pub_key_hex"`
	AgentWSURL           string `json:"agent_ws_url"`
	RustDeskHost         string `json:"rustdesk_host,omitempty"`
	RustDeskRelay        string `json:"rustdesk_relay,omitempty"`
	RustDeskKey          string `json:"rustdesk_key,omitempty"`
	RustDeskConfig       string `json:"rustdesk_config,omitempty"`
	RustDeskInstallerURL string `json:"rustdesk_installer_url,omitempty"`
}

// HelloPayload is sent immediately when an agent establishes its mTLS WebSocket session.
type HelloPayload struct {
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	OSVersion    string `json:"os_version"`
	AgentVersion string `json:"agent_version"`
	CPUCount     int    `json:"cpu_count"`
	TotalRAMMB   uint64 `json:"total_ram_mb"`
	ActiveUser   string `json:"active_user,omitempty"`
	RustDeskID   string `json:"rustdesk_id,omitempty"`
}

// HeartbeatPayload updates ephemeral metrics and active session info in Valkey.
type HeartbeatPayload struct {
	UptimeSeconds uint64 `json:"uptime_seconds"`
	ActiveUser    string `json:"active_user,omitempty"`
	RustDeskID    string `json:"rustdesk_id,omitempty"`
}

// JobKind identifies the class of job dispatched to an endpoint.
type JobKind string

const (
	JobKindScript      JobKind = "script"
	JobKindAppDeploy   JobKind = "app_deploy"
	JobKindWinUpdate   JobKind = "win_update"
	JobKindRegistry    JobKind = "registry_apply"
	JobKindInventory   JobKind = "inventory_scan"
	JobKindAgentUpdate JobKind = "agent_update"
)

// JobDispatch is pushed from the control plane to the endpoint agent.
type JobDispatch struct {
	JobID       string                 `json:"job_id"`
	Kind        JobKind                `json:"kind"`
	IssuedAt    time.Time              `json:"issued_at"`
	ExpiresAt   *time.Time             `json:"expires_at,omitempty"`
	Script      *ScriptJobPayload      `json:"script,omitempty"`
	AppDeploy   *AppDeployJobPayload   `json:"app_deploy,omitempty"`
	WinUpdate   *WinUpdateJobPayload   `json:"win_update,omitempty"`
	Registry    *RegistryJobPayload    `json:"registry,omitempty"`
	Inventory   *InventoryJobPayload   `json:"inventory,omitempty"`
	AgentUpdate *AgentUpdateJobPayload `json:"agent_update,omitempty"`
}

// AgentUpdateJobPayload instructs an agent to perform a cryptographically signed A/B self-update from SeaweedFS.
type AgentUpdateJobPayload struct {
	ReleaseID    string `json:"release_id,omitempty"`
	Version      string `json:"version"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	Filename     string `json:"filename"`
	DownloadURL  string `json:"download_url"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	SignatureHex string `json:"signature_hex"`
	Force        bool   `json:"force,omitempty"`
}

// ScriptJobPayload describes a cryptographically signed remote script execution task.
type ScriptJobPayload struct {
	ScriptID       string            `json:"script_id,omitempty"`
	Name           string            `json:"name"`
	Shell          string            `json:"shell"`  // pwsh | powershell | cmd | bash | sh
	RunAs          string            `json:"run_as"` // system | active_user
	Body           string            `json:"body"`
	Args           []string          `json:"args,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds"`
	SignatureHex   string            `json:"signature_hex"`
}

// PackageParam defines a configurable deployment parameter (e.g. MSI public property or CLI switch)
// supporting template defaults, per-deployment overrides, and built-in endpoint macros like {{device.hostname}}.
type PackageParam struct {
	Key           string   `json:"key" yaml:"key"`
	Label         string   `json:"label" yaml:"label"`
	Description   string   `json:"description,omitempty" yaml:"description,omitempty"`
	Default       string   `json:"default,omitempty" yaml:"default,omitempty"`
	Required      bool     `json:"required,omitempty" yaml:"required,omitempty"`
	Options       []string `json:"options,omitempty" yaml:"options,omitempty"`
	ArgFormat     string   `json:"arg_format,omitempty" yaml:"arg_format,omitempty"` // e.g. "SERVER={{value}}" or "/DIR={{value}}"
	OmitIfEmpty   bool     `json:"omit_if_empty,omitempty" yaml:"omit_if_empty,omitempty"`
	InheritedFrom string   `json:"inherited_from,omitempty" yaml:"-"`
}

// DetectionRule checks whether an application is already present before/after deployment.
type DetectionRule struct {
	// Type: registry_uninstall | msi_product_code | file_exists
	Type                string `json:"type" yaml:"type"`
	DisplayNameContains string `json:"display_name_contains,omitempty" yaml:"display_name_contains,omitempty"`
	ExactVersion        string `json:"exact_version,omitempty" yaml:"exact_version,omitempty"`
	ProductCode         string `json:"product_code,omitempty" yaml:"product_code,omitempty"`
	FilePath            string `json:"file_path,omitempty" yaml:"file_path,omitempty"`
}

// AppDeployJobPayload describes a software installation or upgrade task backed by SeaweedFS presigned URLs.
type AppDeployJobPayload struct {
	PackageID        string         `json:"package_id"`
	Name             string         `json:"name"`
	Version          string         `json:"version"`
	VersionPinned    bool           `json:"version_pinned,omitempty"`
	InstallerType    string         `json:"installer_type"` // msi | exe | zip | winget
	DownloadURL      string         `json:"download_url,omitempty"`
	SHA256           string         `json:"sha256,omitempty"`
	SizeBytes        int64          `json:"size_bytes,omitempty"`
	Filename         string         `json:"filename,omitempty"`
	SilentArgs       []string       `json:"silent_args,omitempty"`
	WingetID         string         `json:"winget_id,omitempty"`
	SuccessExitCodes []int          `json:"success_exit_codes,omitempty"`
	ForceInstall     bool           `json:"force_install,omitempty"`
	DetectionRule    *DetectionRule `json:"detection_rule,omitempty"`
	FailureLogPutURL string         `json:"failure_log_put_url,omitempty"`
	TimeoutSeconds   int            `json:"timeout_seconds"`
}

// RegistryOperation describes an atomic Windows Registry modification (compiled from ADMX policies or authored directly).
type RegistryOperation struct {
	Action      string   `json:"action"`                 // set_value | create_key | delete_value | delete_key
	Hive        string   `json:"hive"`                   // HKLM | HKCU | HKCR | HKU
	KeyPath     string   `json:"key_path"`               // e.g. Software\Policies\Google\Chrome
	ValueName   string   `json:"value_name,omitempty"`   // "" or "(Default)" for default value
	ValueType   string   `json:"value_type,omitempty"`   // REG_SZ | REG_EXPAND_SZ | REG_DWORD | REG_QWORD | REG_MULTI_SZ | REG_BINARY
	Value       string   `json:"value,omitempty"`        // string, integer/0xhex, or hex bytes for REG_BINARY
	MultiValues []string `json:"multi_values,omitempty"` // lines for REG_MULTI_SZ
	ClearKey    bool     `json:"clear_key,omitempty"`    // clear existing values in key before setting (used for ADMX <list> subkeys)
	Wow6432     bool     `json:"wow64_32,omitempty"`     // target 32-bit view (KEY_WOW64_32KEY)
	SourceLabel string   `json:"source_label,omitempty"` // e.g. "admx:google-chrome/IncognitoModeAvailability" or "custom"
}

// RegistryJobPayload describes a batch of Windows Registry & ADMX policy operations to apply on an endpoint.
type RegistryJobPayload struct {
	PolicyName     string              `json:"policy_name,omitempty"`
	Operations     []RegistryOperation `json:"operations"`
	TimeoutSeconds int                 `json:"timeout_seconds"`
}

// InventoryJobPayload triggers an on-demand hardware, security, software, services, and event log inventory collection.
type InventoryJobPayload struct {
	IncludeSoftware     bool `json:"include_software,omitempty"`
	IncludeServices     bool `json:"include_services,omitempty"`
	IncludeEvents       bool `json:"include_events,omitempty"`
	IncludeDeepHardware bool `json:"include_deep_hardware,omitempty"`
	TimeoutSeconds      int  `json:"timeout_seconds,omitempty"`
}

// MemoryModuleInfo captures an installed RAM DIMM from Win32_PhysicalMemory.
type MemoryModuleInfo struct {
	DeviceLocator string `json:"device_locator,omitempty"`
	CapacityMB    uint64 `json:"capacity_mb"`
	SpeedMHz      int    `json:"speed_mhz,omitempty"`
	MemoryType    string `json:"memory_type,omitempty"`
	Manufacturer  string `json:"manufacturer,omitempty"`
	SerialNumber  string `json:"serial_number,omitempty"`
}

// PhysicalDiskInfo captures a physical storage device from MSFT_PhysicalDisk or Win32_DiskDrive.
type PhysicalDiskInfo struct {
	Model             string  `json:"model"`
	SerialNumber      string  `json:"serial_number,omitempty"`
	FirmwareVersion   string  `json:"firmware_version,omitempty"`
	BusType           string  `json:"bus_type,omitempty"`
	MediaType         string  `json:"media_type,omitempty"`
	SizeGB            float64 `json:"size_gb"`
	HealthStatus      string  `json:"health_status,omitempty"`
	OperationalStatus string  `json:"operational_status,omitempty"`
}

// MonitorInfo captures a connected display decoded from WmiMonitorID (EDID).
type MonitorInfo struct {
	Manufacturer string `json:"manufacturer,omitempty"`
	Name         string `json:"name,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	Year         int    `json:"year,omitempty"`
	Week         int    `json:"week,omitempty"`
	Active       bool   `json:"active,omitempty"`
}

// NetworkAdapterDetail captures IP-enabled NIC configuration and link details.
type NetworkAdapterDetail struct {
	Description string   `json:"description"`
	MACAddress  string   `json:"mac_address,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	Subnets     []string `json:"subnets,omitempty"`
	Gateways    []string `json:"gateways,omitempty"`
	DNSServers  []string `json:"dns_servers,omitempty"`
	DHCPEnabled bool     `json:"dhcp_enabled,omitempty"`
	LinkSpeed   string   `json:"link_speed,omitempty"`
	Status      string   `json:"status,omitempty"`
}

// GPUInfo captures a display adapter from Win32_VideoController.
type GPUInfo struct {
	Name          string `json:"name"`
	Vendor        string `json:"vendor,omitempty"`
	VRAMMB        uint64 `json:"vram_mb,omitempty"`
	DriverVersion string `json:"driver_version,omitempty"`
	Resolution    string `json:"resolution,omitempty"`
}

// BatteryInfo captures laptop battery details and wear/health percentage.
type BatteryInfo struct {
	Name                string  `json:"name,omitempty"`
	Manufacturer        string  `json:"manufacturer,omitempty"`
	SerialNumber        string  `json:"serial_number,omitempty"`
	Chemistry           string  `json:"chemistry,omitempty"`
	DesignedCapacityMWh uint64  `json:"designed_capacity_mwh,omitempty"`
	FullChargedMWh      uint64  `json:"full_charged_mwh,omitempty"`
	HealthPercent       float64 `json:"health_percent,omitempty"`
}

// PrinterInfo captures an installed printer from Win32_Printer.
type PrinterInfo struct {
	Name      string `json:"name"`
	Driver    string `json:"driver,omitempty"`
	Port      string `json:"port,omitempty"`
	Network   bool   `json:"network,omitempty"`
	Shared    bool   `json:"shared,omitempty"`
	ShareName string `json:"share_name,omitempty"`
	Status    string `json:"status,omitempty"`
}

// USBDeviceInfo captures a connected USB/PnP peripheral with extracted VID/PID.
type USBDeviceInfo struct {
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer,omitempty"`
	DeviceID     string `json:"device_id,omitempty"`
	VID          string `json:"vid,omitempty"`
	PID          string `json:"pid,omitempty"`
	PNPClass     string `json:"pnp_class,omitempty"`
	Status       string `json:"status,omitempty"`
}

// VirtualMachineInfo captures a local Hyper-V VM from Msvm_ComputerSystem.
type VirtualMachineInfo struct {
	Name  string `json:"name"`
	ID    string `json:"id,omitempty"`
	State string `json:"state,omitempty"`
}

// HardwareInfo captures core endpoint hardware, OS, BIOS, network, and domain/Entra identity metadata.
type HardwareInfo struct {
	Manufacturer        string                 `json:"manufacturer"`
	Model               string                 `json:"model"`
	SerialNumber        string                 `json:"serial_number"`
	BIOSVersion         string                 `json:"bios_version"`
	BIOSDate            string                 `json:"bios_date,omitempty"`
	AssetTag            string                 `json:"asset_tag,omitempty"`
	BaseBoardProduct    string                 `json:"base_board_product,omitempty"`
	BaseBoardSerial     string                 `json:"base_board_serial,omitempty"`
	CPUName             string                 `json:"cpu_name"`
	CPUCores            int                    `json:"cpu_cores"`
	CPULogical          int                    `json:"cpu_logical"`
	TotalRAMMB          uint64                 `json:"total_ram_mb"`
	MemorySlotsTotal    int                    `json:"memory_slots_total,omitempty"`
	SystemType          string                 `json:"system_type,omitempty"`
	ChassisType         string                 `json:"chassis_type,omitempty"`
	IPAddresses         []string               `json:"ip_addresses"`
	MACAddresses        []string               `json:"mac_addresses"`
	DomainOrWorkgroup   string                 `json:"domain_or_workgroup"`
	DomainJoined        bool                   `json:"domain_joined"`
	DomainRole          string                 `json:"domain_role,omitempty"`
	IsDomainController  bool                   `json:"is_domain_controller,omitempty"`
	ADForestName        string                 `json:"ad_forest_name,omitempty"`
	ADDomainDN          string                 `json:"ad_domain_dn,omitempty"`
	ADSiteName          string                 `json:"ad_site_name,omitempty"`
	ADDSModuleAvailable bool                   `json:"ad_ds_module_available,omitempty"`
	EntraJoined         bool                   `json:"entra_joined"`
	OSName              string                 `json:"os_name"`
	OSBuild             string                 `json:"os_build"`
	OSInstallDate       string                 `json:"os_install_date,omitempty"`
	LastBootAt          *time.Time             `json:"last_boot_at,omitempty"`
	UptimeSeconds       uint64                 `json:"uptime_seconds"`
	MemoryModules       []MemoryModuleInfo     `json:"memory_modules,omitempty"`
	PhysicalDisks       []PhysicalDiskInfo     `json:"physical_disks,omitempty"`
	Monitors            []MonitorInfo          `json:"monitors,omitempty"`
	NetworkAdapters     []NetworkAdapterDetail `json:"network_adapters,omitempty"`
	GPUs                []GPUInfo              `json:"gpus,omitempty"`
	Batteries           []BatteryInfo          `json:"batteries,omitempty"`
	Printers            []PrinterInfo          `json:"printers,omitempty"`
	USBDevices          []USBDeviceInfo        `json:"usb_devices,omitempty"`
	VirtualMachines     []VirtualMachineInfo   `json:"virtual_machines,omitempty"`
	DeepHWCollectedAt   *time.Time             `json:"deep_hw_collected_at,omitempty"`
}

// DiskInventory captures per-volume storage capacity and BitLocker encryption state.
type DiskInventory struct {
	DeviceID            string  `json:"device_id"`
	VolumeName          string  `json:"volume_name,omitempty"`
	FileSystem          string  `json:"file_system,omitempty"`
	TotalGB             float64 `json:"total_gb"`
	FreeGB              float64 `json:"free_gb"`
	UsedPercent         float64 `json:"used_percent"`
	FreePercent         float64 `json:"free_percent"`
	BitLockerStatus     string  `json:"bitlocker_status,omitempty"`
	BitLockerProtection string  `json:"bitlocker_protection,omitempty"`
}

// SecurityPosture summarizes Defender/AV, Firewall, BitLocker, TPM, Secure Boot, UAC, and Local Administrators.
type SecurityPosture struct {
	DefenderEnabled    bool     `json:"defender_enabled"`
	RealTimeProtection bool     `json:"realtime_protection"`
	AntivirusProduct   string   `json:"antivirus_product,omitempty"`
	AntivirusUpdated   bool     `json:"antivirus_updated"`
	FirewallDomain     bool     `json:"firewall_domain"`
	FirewallPrivate    bool     `json:"firewall_private"`
	FirewallPublic     bool     `json:"firewall_public"`
	TPMReady           bool     `json:"tpm_ready"`
	SecureBoot         bool     `json:"secure_boot"`
	BitLockerOSStatus  string   `json:"bitlocker_os_status,omitempty"`
	UACEnabled         bool     `json:"uac_enabled"`
	LocalAdmins        []string `json:"local_admins"`
}

// InstalledSoftware represents a discovered application from the OS uninstall registry or package manager.
type InstalledSoftware struct {
	Name         string `json:"name"`
	Version      string `json:"version,omitempty"`
	Publisher    string `json:"publisher,omitempty"`
	InstallDate  string `json:"install_date,omitempty"`
	Architecture string `json:"architecture,omitempty"`
}

// ServiceInfo represents an OS service state snapshot.
type ServiceInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Status      string `json:"status"`     // running | stopped | paused | start_pending | stop_pending
	StartType   string `json:"start_type"` // automatic | automatic_delayed | manual | disabled
}

// EventLogEntry captures a critical or error OS event log entry for monitoring and troubleshooting.
type EventLogEntry struct {
	RecordID    uint64    `json:"record_id,omitempty"`
	LogName     string    `json:"log_name"`
	EventID     int       `json:"event_id"`
	Level       string    `json:"level"` // Critical | Error | Warning
	Source      string    `json:"source"`
	Message     string    `json:"message"`
	TimeCreated time.Time `json:"time_created"`
}

// InventoryReportPayload is sent from the agent to update PostgreSQL asset inventory and evaluate inventory monitors.
type InventoryReportPayload struct {
	CollectedAt  time.Time           `json:"collected_at"`
	TriggerJobID string              `json:"trigger_job_id,omitempty"`
	Hardware     HardwareInfo        `json:"hardware"`
	Disks        []DiskInventory     `json:"disks"`
	Security     SecurityPosture     `json:"security"`
	Software     []InstalledSoftware `json:"software"`
	Services     []ServiceInfo       `json:"services"`
	RecentEvents []EventLogEntry     `json:"recent_events"`
}

// DiskTelemetry captures lightweight per-drive free-space telemetry sent on periodic ticks.
type DiskTelemetry struct {
	DeviceID    string  `json:"device_id"`
	TotalGB     float64 `json:"total_gb"`
	FreeGB      float64 `json:"free_gb"`
	UsedPercent float64 `json:"used_percent"`
	FreePercent float64 `json:"free_percent"`
}

// TelemetryPayload is sent periodically (e.g. every 30s) for live resource graphs, Valkey caching, and real-time alerting.
type TelemetryPayload struct {
	CollectedAt         time.Time       `json:"collected_at"`
	CPUPercent          float64         `json:"cpu_percent"`
	MemoryPercent       float64         `json:"memory_percent"`
	MemoryUsedMB        uint64          `json:"memory_used_mb"`
	MemoryTotalMB       uint64          `json:"memory_total_mb"`
	UptimeSeconds       uint64          `json:"uptime_seconds"`
	Disks               []DiskTelemetry `json:"disks"`
	StoppedAutoServices []string        `json:"stopped_auto_services,omitempty"`
	NewEvents           []EventLogEntry `json:"new_events,omitempty"`
}

// WinUpdateJobPayload describes a Windows Update Agent (WUA) scan or update installation task.
type WinUpdateJobPayload struct {
	Action             string   `json:"action"` // scan | install
	IncludeOptional    bool     `json:"include_optional,omitempty"`
	IncludeDrivers     bool     `json:"include_drivers,omitempty"`
	Categories         []string `json:"categories,omitempty"` // security | critical | definition | rollup | updates | drivers
	Severities         []string `json:"severities,omitempty"` // Critical | Important | Moderate | Low
	UpdateIDs          []string `json:"update_ids,omitempty"`
	KBIDs              []string `json:"kb_ids,omitempty"`
	ExcludeKBIDs       []string `json:"exclude_kb_ids,omitempty"`
	AutoReboot         bool     `json:"auto_reboot,omitempty"`
	RebootDelaySeconds int      `json:"reboot_delay_seconds,omitempty"`
	TimeoutSeconds     int      `json:"timeout_seconds"`
}

// WinUpdateItem represents a pending Windows Update discovered via Microsoft.Update.Session.
type WinUpdateItem struct {
	UpdateID             string     `json:"update_id"`
	RevisionNumber       int        `json:"revision_number"`
	Title                string     `json:"title"`
	Description          string     `json:"description,omitempty"`
	KBIDs                []string   `json:"kb_ids"`
	Categories           []string   `json:"categories"`
	MsrcSeverity         string     `json:"msrc_severity"`
	IsDownloaded         bool       `json:"is_downloaded"`
	IsMandatory          bool       `json:"is_mandatory"`
	IsDriver             bool       `json:"is_driver"`
	RebootBehavior       string     `json:"reboot_behavior,omitempty"`
	MaxDownloadSizeBytes int64      `json:"max_download_size_bytes"`
	SupportURL           string     `json:"support_url,omitempty"`
	PublishedAt          *time.Time `json:"published_at,omitempty"`
}

// WinUpdateHistoryItem represents a recent Windows Update installation/uninstallation record on an endpoint.
type WinUpdateHistoryItem struct {
	UpdateID    string     `json:"update_id,omitempty"`
	Title       string     `json:"title"`
	KBID        string     `json:"kb_id,omitempty"`
	Operation   string     `json:"operation"`
	ResultCode  string     `json:"result_code"`
	HResult     int64      `json:"hresult"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
}

// WinUpdateInstallOutcome captures the per-update result of an installation run.
type WinUpdateInstallOutcome struct {
	UpdateID       string   `json:"update_id"`
	Title          string   `json:"title"`
	KBIDs          []string `json:"kb_ids,omitempty"`
	ResultCode     string   `json:"result_code"`
	HResult        int64    `json:"hresult"`
	RebootRequired bool     `json:"reboot_required"`
}

// WinUpdateReportPayload is sent from the agent to update the server's Windows Update inventory and compliance state.
type WinUpdateReportPayload struct {
	ScannedAt        time.Time                 `json:"scanned_at"`
	TriggerJobID     string                    `json:"trigger_job_id,omitempty"`
	RebootPending    bool                      `json:"reboot_pending"`
	PendingReasons   []string                  `json:"pending_reasons"`
	WUServiceStatus  string                    `json:"wu_service_status"`
	AUOptions        string                    `json:"au_options,omitempty"`
	LastInstallAt    *time.Time                `json:"last_install_at,omitempty"`
	PendingCount     int                       `json:"pending_count"`
	SecurityCount    int                       `json:"security_count"`
	CriticalCount    int                       `json:"critical_count"`
	DriverCount      int                       `json:"driver_count"`
	InstalledCount   int                       `json:"installed_count,omitempty"`
	FailedCount      int                       `json:"failed_count,omitempty"`
	PendingUpdates   []WinUpdateItem           `json:"pending_updates"`
	RecentHistory    []WinUpdateHistoryItem    `json:"recent_history"`
	InstalledResults []WinUpdateInstallOutcome `json:"installed_results,omitempty"`
}

// JobAckPayload notifies the server that the agent accepted and started executing the job.
type JobAckPayload struct {
	JobID string `json:"job_id"`
}

// JobOutputChunk streams real-time stdout/stderr output chunks from the agent.
type JobOutputChunk struct {
	JobID  string `json:"job_id"`
	Stream string `json:"stream"` // stdout | stderr
	Data   string `json:"data"`
	Seq    uint64 `json:"seq"`
}

// JobResultPayload reports terminal completion state of a job.
type JobResultPayload struct {
	JobID            string `json:"job_id"`
	Status           string `json:"status"` // succeeded | failed | timed_out
	ExitCode         int    `json:"exit_code"`
	RebootRequired   bool   `json:"reboot_required"`
	AlreadyInstalled bool   `json:"already_installed"`
	InstalledCount   int    `json:"installed_count,omitempty"`
	FailedCount      int    `json:"failed_count,omitempty"`
	ErrorMessage     string `json:"error_message,omitempty"`
	FailureLogStored bool   `json:"failure_log_stored,omitempty"`
	DurationMs       int64  `json:"duration_ms"`
}

// JobCancelPayload instructs an agent to abort an in-flight job and kill its process tree.
type JobCancelPayload struct {
	JobID string `json:"job_id"`
}

// ---------------------------------------------------------------------------
// Phase 4: Live Remote Troubleshooting (Backstage Tools + Interactive Terminal)
// ---------------------------------------------------------------------------

// BackstageRequest invokes a zero-interruption live troubleshooting operation on an online agent.
type BackstageRequest struct {
	RequestID   string             `json:"request_id"`
	Action      string             `json:"action"` // process_list | process_kill | service_list | service_action | fs_list | fs_read | fs_write | fs_mkdir | fs_delete | reg_list | reg_op
	PID         uint32             `json:"pid,omitempty"`
	ServiceName string             `json:"service_name,omitempty"`
	ServiceOp   string             `json:"service_op,omitempty"` // start | stop | restart
	Path        string             `json:"path,omitempty"`
	DataBase64  string             `json:"data_base64,omitempty"`
	MaxBytes    int64              `json:"max_bytes,omitempty"`
	RegHive     string             `json:"reg_hive,omitempty"`
	RegKeyPath  string             `json:"reg_key_path,omitempty"`
	RegWow6432  bool               `json:"reg_wow64_32,omitempty"`
	RegOp       *RegistryOperation `json:"reg_op,omitempty"`
}

// RegistrySubkeyInfo represents a subkey entry returned by live Backstage registry browsing.
type RegistrySubkeyInfo struct {
	Name        string `json:"name"`
	SubkeyCount int    `json:"subkey_count,omitempty"`
	ValueCount  int    `json:"value_count,omitempty"`
}

// RegistryValueInfo represents a single value entry returned by live Backstage registry browsing.
type RegistryValueInfo struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Value       string   `json:"value"`
	MultiValues []string `json:"multi_values,omitempty"`
}

// ProcessInfo represents a live running process on an endpoint.
type ProcessInfo struct {
	PID       uint32  `json:"pid"`
	PPID      uint32  `json:"ppid"`
	Name      string  `json:"name"`
	Threads   uint32  `json:"threads"`
	SessionID uint32  `json:"session_id"`
	MemoryMB  float64 `json:"memory_mb"`
	ExePath   string  `json:"exe_path,omitempty"`
	Username  string  `json:"username,omitempty"`
}

// FileEntry represents a directory, file, or filesystem drive root.
type FileEntry struct {
	Name      string     `json:"name"`
	Path      string     `json:"path"`
	IsDir     bool       `json:"is_dir"`
	SizeBytes int64      `json:"size_bytes"`
	ModTime   *time.Time `json:"mod_time,omitempty"`
	Mode      string     `json:"mode,omitempty"`
}

// BackstageResponse carries the synchronous result of a BackstageRequest.
type BackstageResponse struct {
	RequestID       string               `json:"request_id"`
	OK              bool                 `json:"ok"`
	Error           string               `json:"error,omitempty"`
	Message         string               `json:"message,omitempty"`
	Processes       []ProcessInfo        `json:"processes,omitempty"`
	Services        []ServiceInfo        `json:"services,omitempty"`
	Path            string               `json:"path,omitempty"`
	ParentPath      string               `json:"parent_path,omitempty"`
	Entries         []FileEntry          `json:"entries,omitempty"`
	DataBase64      string               `json:"data_base64,omitempty"`
	SizeBytes       int64                `json:"size_bytes,omitempty"`
	Truncated       bool                 `json:"truncated,omitempty"`
	RegHive         string               `json:"reg_hive,omitempty"`
	RegKeyPath      string               `json:"reg_key_path,omitempty"`
	RegResolvedHive string               `json:"reg_resolved_hive,omitempty"`
	RegSubkeys      []RegistrySubkeyInfo `json:"reg_subkeys,omitempty"`
	RegValues       []RegistryValueInfo  `json:"reg_values,omitempty"`
}

// TermOpenPayload opens an interactive PTY/ConPTY shell session on the agent.
type TermOpenPayload struct {
	SessionID string `json:"session_id"`
	Shell     string `json:"shell"` // powershell | pwsh | cmd | bash
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
}

// TermInputPayload sends raw keystrokes (base64-encoded UTF-8/VT bytes) to an interactive terminal.
type TermInputPayload struct {
	SessionID  string `json:"session_id"`
	DataBase64 string `json:"data_base64"`
}

// TermResizePayload updates the ConPTY/PTY viewport dimensions.
type TermResizePayload struct {
	SessionID string `json:"session_id"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
}

// TermClosePayload instructs the agent to terminate an active terminal session.
type TermClosePayload struct {
	SessionID string `json:"session_id"`
}

// TermOutputPayload streams raw PTY/ConPTY output bytes (base64) back to the technician browser.
type TermOutputPayload struct {
	SessionID  string `json:"session_id"`
	DataBase64 string `json:"data_base64"`
}

// TermClosedPayload notifies the control plane that an interactive terminal session exited.
type TermClosedPayload struct {
	SessionID string `json:"session_id"`
	ExitCode  int    `json:"exit_code"`
	Error     string `json:"error,omitempty"`
}

// NewEnvelope marshals v into a typed Envelope.
func NewEnvelope(msgType string, v any) (Envelope, error) {
	var raw json.RawMessage
	if v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return Envelope{}, err
		}
		raw = b
	}
	return Envelope{
		Type:      msgType,
		Timestamp: time.Now().UTC(),
		Payload:   raw,
	}, nil
}
