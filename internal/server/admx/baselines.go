package admx

import (
	"fmt"
	"strings"

	"github.com/ivan/rmm/pkg/protocol"
)

// BaselineRole describes a recommended starting profile for a Windows machine role.
type BaselineRole struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Badge             string          `json:"badge"`
	Summary           string          `json:"summary"`
	RecommendedFor    string          `json:"recommended_for"`
	DefaultPillars    []string        `json:"default_pillars"`
	DefaultExceptions map[string]bool `json:"default_exceptions"`
}

// BaselinePillarControl provides a human-readable bullet inside a protection pillar.
type BaselinePillarControl struct {
	Title        string `json:"title"`
	Detail       string `json:"detail"`
	TemplateSlug string `json:"template_slug"`
	PolicyName   string `json:"policy_name"`
}

// BaselinePillar groups related Windows/Browser security controls under a clear, outcome-focused toggle.
type BaselinePillar struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Impact      string                  `json:"impact"` // low | balanced | strict
	ImpactLabel string                  `json:"impact_label"`
	Summary     string                  `json:"summary"`
	Highlights  []string                `json:"highlights"`
	Controls    []BaselinePillarControl `json:"controls"`
}

// BaselineException represents a safe compatibility switch that relaxes a specific high-friction control.
type BaselineException struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	ShortImpact string `json:"short_impact"`
	Description string `json:"description"`
	PillarID    string `json:"pillar_id"`
}

// BaselineCatalog is returned by GET /api/v1/baselines/catalog to drive the guided Security Baselines UI.
type BaselineCatalog struct {
	Roles      []BaselineRole      `json:"roles"`
	Pillars    []BaselinePillar    `json:"pillars"`
	Exceptions []BaselineException `json:"exceptions"`
}

// BaselineConfig captures an administrator's guided Security Baseline selections.
type BaselineConfig struct {
	RoleID         string          `json:"role_id"`
	EnabledPillars []string        `json:"enabled_pillars"`
	Exceptions     map[string]bool `json:"exceptions"`
}

// BaselineCompileResult contains compiled ADMX selections, Win32 registry operations, and summary stats.
type BaselineCompileResult struct {
	Config              BaselineConfig               `json:"config"`
	RoleName            string                       `json:"role_name"`
	EnabledPillarCount  int                          `json:"enabled_pillar_count"`
	ActiveExceptionCnt  int                          `json:"active_exception_count"`
	PolicyCount         int                          `json:"policy_count"`
	OperationCount      int                          `json:"operation_count"`
	ADMXSelections      []PolicySelection            `json:"admx_selections"`
	Operations          []protocol.RegistryOperation `json:"operations"`
	RegFile             string                       `json:"reg_file"`
	ActiveExceptionTags []string                     `json:"active_exception_tags"`
}

const (
	PillarCredentials = "credentials"
	PillarRansomware  = "ransomware_asr"
	PillarNetwork     = "network_smb"
	PillarUACAccounts = "uac_accounts"
	PillarRemovable   = "removable_media"
	PillarAuditing    = "auditing_ps"
	PillarPrivacy     = "privacy_os"
	PillarBrowsers    = "browser_guard"

	ExcAllowRDP          = "allow_rdp"
	ExcAllowUSBWrite     = "allow_usb_write"
	ExcASRAuditOnly      = "asr_audit_only"
	ExcAllowBrowserPwMgr = "allow_browser_passwords"
	ExcLegacySMBCompat   = "legacy_smb_compat"
	ExcAllowWinRM        = "allow_winrm"
	RoleWorkstation      = "workstation"
	RoleServer           = "server"
	RoleHighSecurity     = "high_security"
	chromeSlug           = "google-chrome"
	edgeSlug             = "microsoft-edge"
)

// GetBaselineCatalog returns the complete guided Security Baselines model (roles, pillars, and exceptions).
func GetBaselineCatalog() BaselineCatalog {
	return BaselineCatalog{
		Roles:      builtinBaselineRoles(),
		Pillars:    builtinBaselinePillars(),
		Exceptions: builtinBaselineExceptions(),
	}
}

func builtinBaselineRoles() []BaselineRole {
	return []BaselineRole{
		{
			ID:             RoleWorkstation,
			Name:           "Standard Workstation",
			Badge:          "Recommended",
			Summary:        "Balanced Microsoft Security Baseline hardening for daily-use Windows 10 & 11 laptops and desktops without breaking normal office workflows.",
			RecommendedFor: "Corporate laptops, desktops & remote workers",
			DefaultPillars: []string{
				PillarCredentials,
				PillarRansomware,
				PillarNetwork,
				PillarUACAccounts,
				PillarRemovable,
				PillarAuditing,
				PillarPrivacy,
				PillarBrowsers,
			},
			DefaultExceptions: map[string]bool{
				ExcAllowRDP:          false,
				ExcAllowUSBWrite:     true,
				ExcASRAuditOnly:      true,
				ExcAllowBrowserPwMgr: false,
				ExcLegacySMBCompat:   false,
				ExcAllowWinRM:        false,
			},
		},
		{
			ID:             RoleServer,
			Name:           "Member Server",
			Badge:          "Server 2019–2025",
			Summary:        "Hardened Windows Server baseline with zero cached domain credentials, hidden last username, SMB signing, and NLA-encrypted administrative RDP enabled.",
			RecommendedFor: "Application servers, file servers & jump hosts",
			DefaultPillars: []string{
				PillarCredentials,
				PillarRansomware,
				PillarNetwork,
				PillarUACAccounts,
				PillarRemovable,
				PillarAuditing,
				PillarPrivacy,
			},
			DefaultExceptions: map[string]bool{
				ExcAllowRDP:          true,
				ExcAllowUSBWrite:     true,
				ExcASRAuditOnly:      true,
				ExcAllowBrowserPwMgr: true,
				ExcLegacySMBCompat:   false,
				ExcAllowWinRM:        true,
			},
		},
		{
			ID:             RoleHighSecurity,
			Name:           "High-Security / Zero-Trust",
			Badge:          "Strict Lockdown",
			Summary:        "Maximum ransomware and credential-theft defense with Attack Surface Reduction in Block mode, Controlled Folder Access, USB write blocking, and strict browser enforcement.",
			RecommendedFor: "Finance, executive endpoints & regulated workloads",
			DefaultPillars: []string{
				PillarCredentials,
				PillarRansomware,
				PillarNetwork,
				PillarUACAccounts,
				PillarRemovable,
				PillarAuditing,
				PillarPrivacy,
				PillarBrowsers,
			},
			DefaultExceptions: map[string]bool{
				ExcAllowRDP:          false,
				ExcAllowUSBWrite:     false,
				ExcASRAuditOnly:      false,
				ExcAllowBrowserPwMgr: false,
				ExcLegacySMBCompat:   false,
				ExcAllowWinRM:        false,
			},
		},
	}
}

func builtinBaselineExceptions() []BaselineException {
	return []BaselineException{
		{
			ID:          ExcAllowRDP,
			Label:       "Allow Remote Desktop (RDP)",
			ShortImpact: "Allows incoming RDP with NLA + High Encryption",
			Description: "Permits incoming Remote Desktop connections while keeping Network Level Authentication (NLA), High Encryption, and disabled drive redirection enforced.",
			PillarID:    PillarNetwork,
		},
		{
			ID:          ExcAllowUSBWrite,
			Label:       "Allow Writing to USB Drives",
			ShortImpact: "Keeps AutoPlay blocked, permits USB file writes",
			Description: "Blocks AutoRun/AutoPlay malware execution on removable drives while still letting users copy files to USB flash drives and external disks.",
			PillarID:    PillarRemovable,
		},
		{
			ID:          ExcASRAuditOnly,
			Label:       "ASR Rules in Audit-Only Mode",
			ShortImpact: "Logs Office/script blocks instead of stopping them",
			Description: "Runs Defender Attack Surface Reduction and Controlled Folder Access in Audit mode so you can test compatibility with Office macros and LOB scripts before blocking.",
			PillarID:    PillarRansomware,
		},
		{
			ID:          ExcAllowBrowserPwMgr,
			Label:       "Allow Browser Password Manager",
			ShortImpact: "Permits saving passwords in Chrome & Edge",
			Description: "Allows users to save credentials in Chrome and Edge when your organization does not deploy a dedicated enterprise password vault.",
			PillarID:    PillarBrowsers,
		},
		{
			ID:          ExcLegacySMBCompat,
			Label:       "Legacy Printer / NAS SMB Compatibility",
			ShortImpact: "Relaxes mandatory outbound SMB signing",
			Description: "Keeps SMBv1 disabled for ransomware safety, but relaxes mandatory outbound client SMB signing so older network scanners and NAS shares remain reachable.",
			PillarID:    PillarNetwork,
		},
		{
			ID:          ExcAllowWinRM,
			Label:       "Allow WinRM Automation",
			ShortImpact: "Omits strict WinRM Basic/RunAs lockdown",
			Description: "Avoids restricting WinRM service/client settings when legacy PowerShell Remoting or automation tooling relies on existing WinRM configurations.",
			PillarID:    PillarAuditing,
		},
	}
}

func builtinBaselinePillars() []BaselinePillar {
	return []BaselinePillar{
		{
			ID:          PillarCredentials,
			Name:        "Credential & Identity Protection",
			Impact:      "low",
			ImpactLabel: "Low Risk",
			Summary:     "Stops credential dumping tools (Mimikatz, LSASS reads) and eliminates legacy NTLMv1/LM authentication.",
			Highlights: []string{
				"Protect LSASS memory (RunAsPPL) & disable cleartext WDigest passwords",
				"Enable VBS / Credential Guard & enforce NTLMv2-only authentication",
				"Configure Windows LAPS password complexity & post-auth reset",
			},
			Controls: []BaselinePillarControl{
				{Title: "LSASS Protected Process Light (RunAsPPL)", Detail: "Blocks unsigned code from reading credentials in lsass.exe memory.", TemplateSlug: winSecSlug, PolicyName: "LsaRunAsPPL"},
				{Title: "Disable WDigest Cleartext Passwords", Detail: "Prevents Windows from caching plaintext passwords in memory.", TemplateSlug: winSecSlug, PolicyName: "WDigestAuthentication"},
				{Title: "Credential Guard & VBS", Detail: "Isolates domain secrets in virtualization-based security.", TemplateSlug: winSecSlug, PolicyName: "DeviceGuardVirtualizationBasedSecurity"},
				{Title: "Disable Domain Credential Storage & LM Hash", Detail: "Blocks legacy LM password hashes and stored network credentials.", TemplateSlug: winSecSlug, PolicyName: "NoLMHash"},
				{Title: "Enforce NTLMv2-Only Authentication", Detail: "Refuses LM and NTLMv1 responses across the network.", TemplateSlug: winSecSlug, PolicyName: "LmCompatibilityLevel"},
				{Title: "Limit Cached Domain Logons", Detail: "Caps offline cached credentials (0 on Member Servers).", TemplateSlug: winSecSlug, PolicyName: "CachedLogonsCount"},
				{Title: "Windows LAPS Password Standards", Detail: "Requires 16-char complex LAPS passwords rotated every 30 days.", TemplateSlug: winSecSlug, PolicyName: "LapsPasswordSettings"},
			},
		},
		{
			ID:          PillarRansomware,
			Name:        "Ransomware & Attack Surface Reduction",
			Impact:      "balanced",
			ImpactLabel: "Balanced",
			Summary:     "Locks Microsoft Defender real-time, cloud, network protection, SmartScreen, and 11 anti-ransomware ASR rules.",
			Highlights: []string{
				"Enforce Microsoft Defender Real-Time, Cloud, PUA & Network Protection",
				"Apply 11 Microsoft Defender Attack Surface Reduction (ASR) rules",
				"Enable Windows SmartScreen & SEHOP exploit mitigation",
			},
			Controls: []BaselinePillarControl{
				{Title: "Microsoft Defender Real-Time & Cloud Protection", Detail: "Ensures Defender cannot be disabled and uses cloud-delivered protection.", TemplateSlug: winSecSlug, PolicyName: "DefenderRealTimeProtection"},
				{Title: "Block Potentially Unwanted Apps (PUA)", Detail: "Blocks adware, bundlers, and grayware automatically.", TemplateSlug: winSecSlug, PolicyName: "DefenderPUAProtection"},
				{Title: "Defender Network Protection", Detail: "Blocks outbound connections to known phishing and C2 domains.", TemplateSlug: winSecSlug, PolicyName: "DefenderNetworkProtection"},
				{Title: "11 Attack Surface Reduction (ASR) Rules", Detail: "Stops LSASS theft, malicious Office macros, obfuscated scripts, and ransomware.", TemplateSlug: winSecSlug, PolicyName: "DefenderAttackSurfaceReductionRules"},
				{Title: "Controlled Folder Access", Detail: "Protects user documents from unauthorized ransomware encryption.", TemplateSlug: winSecSlug, PolicyName: "DefenderControlledFolderAccess"},
				{Title: "Windows Defender SmartScreen & SEHOP", Detail: "Warns/blocks unrecognized downloads and structured exception overwrites.", TemplateSlug: winSecSlug, PolicyName: "EnableSmartScreen"},
			},
		},
		{
			ID:          PillarNetwork,
			Name:        "Network, Firewall, SMB & RDP Hardening",
			Impact:      "balanced",
			ImpactLabel: "Balanced",
			Summary:     "Eliminates lateral-movement protocols (SMBv1, LLMNR, WPAD, PrintNightmare) and enforces Firewall, SMB signing, and NLA.",
			Highlights: []string{
				"Enable Windows Defender Firewall across Domain, Private & Public profiles",
				"Disable SMBv1, insecure guest logons, LLMNR, NetBIOS & WPAD spoofing",
				"Harden RDP with NLA, High Encryption & no drive redirection; block PrintNightmare RPC",
			},
			Controls: []BaselinePillarControl{
				{Title: "Windows Defender Firewall (All Profiles)", Detail: "Ensures Domain, Private, and Public firewalls remain enabled.", TemplateSlug: winSecSlug, PolicyName: "FirewallDomainProfile"},
				{Title: "Disable SMBv1 & Insecure Guest Logons", Detail: "Prevents WannaCry-class exploits and unauthenticated SMB shares.", TemplateSlug: winSecSlug, PolicyName: "DisableSMBv1Protocol"},
				{Title: "Require SMB Signing & Hardened UNC Paths", Detail: "Protects SYSVOL/NETLOGON and file shares against MITM tampering.", TemplateSlug: winSecSlug, PolicyName: "SMBServerRequireSecuritySignature"},
				{Title: "Disable LLMNR, NetBIOS & WPAD", Detail: "Stops Responder-style internal credential relay attacks.", TemplateSlug: winSecSlug, PolicyName: "TurnOffMulticastNameResolution"},
				{Title: "CredSSP & Remote RPC Hardening", Detail: "Enforces patched CredSSP oracle remediation and authenticated RPC.", TemplateSlug: winSecSlug, PolicyName: "EncryptionOracleRemediation"},
				{Title: "Remote Desktop Services Hardening", Detail: "Requires NLA, High Encryption, no saved passwords or local drive mapping.", TemplateSlug: winSecSlug, PolicyName: "RequireRDPNetworkLevelAuth"},
				{Title: "Disable Remote Print Spooler Connections", Detail: "Mitigates PrintNightmare remote spooler attack surface.", TemplateSlug: winSecSlug, PolicyName: "AllowPrintSpoolerRemoteConnections"},
			},
		},
		{
			ID:          PillarUACAccounts,
			Name:        "Admin Elevation & Local Account Security",
			Impact:      "low",
			ImpactLabel: "Low Risk",
			Summary:     "Enforces User Account Control on the Secure Desktop, restricts anonymous enumeration, and locks idle screens.",
			Highlights: []string{
				"Require UAC Secure Desktop prompt for administrators & built-in Admin approval",
				"Block remote local-admin lateral movement (LocalAccountTokenFilterPolicy)",
				"Block anonymous SAM/share enumeration & enforce 15-min screen inactivity lock",
			},
			Controls: []BaselinePillarControl{
				{Title: "User Account Control (UAC) on Secure Desktop", Detail: "Prompts admins on the isolated Secure Desktop to block UI spoofing.", TemplateSlug: winSecSlug, PolicyName: "PromptOnSecureDesktop"},
				{Title: "Admin Approval Mode for Built-in Administrator", Detail: "Requires explicit elevation even for the built-in Administrator account.", TemplateSlug: winSecSlug, PolicyName: "FilterAdministratorToken"},
				{Title: "Restrict Remote Local Admin Tokens", Detail: "Blocks pass-the-hash lateral movement using local administrator accounts.", TemplateSlug: winSecSlug, PolicyName: "LocalAccountTokenFilterPolicy"},
				{Title: "Block Anonymous SAM & Share Enumeration", Detail: "Prevents unauthenticated network discovery of local accounts and shares.", TemplateSlug: winSecSlug, PolicyName: "RestrictAnonymousSAMAndShares"},
				{Title: "Screen Inactivity Auto-Lock", Detail: "Locks unattended workstations after 15 minutes (10 minutes on servers).", TemplateSlug: winSecSlug, PolicyName: "InactivityTimeoutSecs"},
			},
		},
		{
			ID:          PillarRemovable,
			Name:        "Removable Media, AutoPlay & BitLocker Standards",
			Impact:      "balanced",
			ImpactLabel: "Balanced",
			Summary:     "Stops USB AutoRun infections, configures BitLocker XTS-AES-256 + AD recovery backup, and optionally blocks USB writes.",
			Highlights: []string{
				"Disable AutoPlay & AutoRun on all drive types",
				"Enforce BitLocker XTS-AES-256 encryption & mandatory AD recovery key escrow",
				"Optionally block writing files to removable USB storage (strict mode)",
			},
			Controls: []BaselinePillarControl{
				{Title: "Disable AutoPlay & AutoRun", Detail: "Prevents automatic malware execution when USB or optical media is inserted.", TemplateSlug: winSecSlug, PolicyName: "TurnOffAutoplay"},
				{Title: "BitLocker XTS-AES-256 Cipher Standard", Detail: "Enforces strong 256-bit XTS-AES encryption for OS, fixed, and removable drives.", TemplateSlug: winSecSlug, PolicyName: "BitLockerEncryptionMethod"},
				{Title: "BitLocker TPM & AD Recovery Key Backup", Detail: "Requires TPM startup auth and escrows recovery passwords to Active Directory.", TemplateSlug: winSecSlug, PolicyName: "BitLockerOSRecoveryADBackup"},
				{Title: "Removable USB Write Protection", Detail: "Blocks copying corporate data to removable USB disks unless excepted.", TemplateSlug: winSecSlug, PolicyName: "DenyRemovableStorageWrite"},
			},
		},
		{
			ID:          PillarAuditing,
			Name:        "PowerShell & Security Event Auditing",
			Impact:      "low",
			ImpactLabel: "Low Risk",
			Summary:     "Captures attacker command lines, de-obfuscated PowerShell script blocks, and locks down WinRM plaintext authentication.",
			Highlights: []string{
				"Enable PowerShell Script Block Logging (Event 4104)",
				"Include full command lines in Windows Process Creation events (Event 4688)",
				"Disable WinRM Basic Auth & unencrypted traffic (unless excepted)",
			},
			Controls: []BaselinePillarControl{
				{Title: "PowerShell Script Block Logging", Detail: "Records decoded PowerShell payloads even when scripts are obfuscated.", TemplateSlug: winSecSlug, PolicyName: "EnableScriptBlockLogging"},
				{Title: "Process Creation Command-Line Logging", Detail: "Logs full command-line arguments in Security Event ID 4688.", TemplateSlug: winSecSlug, PolicyName: "ProcessCreationIncludeCmdLine"},
				{Title: "PowerShell Transcription (High-Security)", Detail: "Writes full session transcripts to C:\\ProgramData\\RMM\\PSTranscripts.", TemplateSlug: winSecSlug, PolicyName: "EnablePowerShellTranscription"},
				{Title: "WinRM Client & Service Hardening", Detail: "Blocks unencrypted WinRM traffic and cleartext Basic authentication.", TemplateSlug: winSecSlug, PolicyName: "WinRMServiceHardening"},
			},
		},
		{
			ID:          PillarPrivacy,
			Name:        "OS Privacy & Consumer Experience Reduction",
			Impact:      "low",
			ImpactLabel: "Low Risk",
			Summary:     "Minimizes Windows telemetry to required/security level and turns off Microsoft consumer app suggestions.",
			Highlights: []string{
				"Set Windows diagnostic telemetry to Security / Required minimum",
				"Disable Microsoft consumer experiences & suggested Store apps",
			},
			Controls: []BaselinePillarControl{
				{Title: "Minimize Diagnostic Telemetry", Detail: "Restricts Windows diagnostic data to the minimum required tier.", TemplateSlug: winSecSlug, PolicyName: "AllowTelemetry"},
				{Title: "Disable Microsoft Consumer Experiences", Detail: "Stops automatic installation of consumer promotional apps.", TemplateSlug: winSecSlug, PolicyName: "DisableConsumerFeatures"},
			},
		},
		{
			ID:          PillarBrowsers,
			Name:        "Browser Phishing & Download Guard",
			Impact:      "low",
			ImpactLabel: "Low Risk",
			Summary:     "Hardens Google Chrome and Microsoft Edge against phishing sites, malicious downloads, guest bypass, and unsafe password storage.",
			Highlights: []string{
				"Enforce Chrome Enhanced Safe Browsing & Edge SmartScreen + PUA blocking",
				"Prevent users from bypassing Edge SmartScreen malicious download warnings",
				"Disable Chrome Guest Mode and built-in browser password saving (unless excepted)",
			},
			Controls: []BaselinePillarControl{
				{Title: "Chrome Enhanced Safe Browsing", Detail: "Enforces real-time phishing and malware URL protection in Chrome.", TemplateSlug: chromeSlug, PolicyName: "SafeBrowsingProtectionLevel"},
				{Title: "Chrome Guest Mode & Password Manager", Detail: "Prevents unmanaged Guest sessions and unencrypted browser credential storage.", TemplateSlug: chromeSlug, PolicyName: "PasswordManagerEnabled"},
				{Title: "Edge SmartScreen & PUA Protection", Detail: "Enforces Defender SmartScreen and prevents users from overriding warnings.", TemplateSlug: edgeSlug, PolicyName: "SmartScreenEnabled"},
				{Title: "Edge Password Manager Control", Detail: "Disables built-in Edge password saving unless exempted above.", TemplateSlug: edgeSlug, PolicyName: "PasswordManagerEnabled"},
			},
		},
	}
}

// CompileBaseline translates a high-level guided BaselineConfig into validated ADMX PolicySelections
// and Win32 RegistryOperations ready for preview, saving, or fleet deployment.
func CompileBaseline(cfg BaselineConfig, customTemplates []CustomTemplateSource) (*BaselineCompileResult, error) {
	roles := builtinBaselineRoles()
	roleID := strings.ToLower(strings.TrimSpace(cfg.RoleID))
	var selectedRole *BaselineRole
	for i := range roles {
		if roles[i].ID == roleID {
			selectedRole = &roles[i]
			break
		}
	}
	if selectedRole == nil {
		selectedRole = &roles[0]
		roleID = selectedRole.ID
	}

	// Build normalized pillar map
	enabledSet := map[string]bool{}
	for _, pid := range cfg.EnabledPillars {
		p := strings.ToLower(strings.TrimSpace(pid))
		if p != "" {
			enabledSet[p] = true
		}
	}

	exc := map[string]bool{}
	for k, v := range cfg.Exceptions {
		exc[strings.ToLower(strings.TrimSpace(k))] = v
	}

	isServer := roleID == RoleServer
	isStrict := roleID == RoleHighSecurity

	var sels []PolicySelection

	if enabledSet[PillarCredentials] {
		cachedOpt := "0"
		if isServer {
			cachedOpt = "2" // 0 cached domain logons on member servers
		}
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "LsaRunAsPPL", Scope: "Machine", State: "enabled", Elements: map[string]any{"RunAsPPL": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "WDigestAuthentication", Scope: "Machine", State: "disabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DeviceGuardVirtualizationBasedSecurity", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"RequirePlatformSecurityFeatures": "0",
				"LsaCfgFlags":                     "0",
			}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DisableDomainCreds", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "NoLMHash", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "LmCompatibilityLevel", Scope: "Machine", State: "enabled", Elements: map[string]any{"LmCompatibilityLevel": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "CachedLogonsCount", Scope: "Machine", State: "enabled", Elements: map[string]any{"CachedLogonsCount": cachedOpt}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "LapsPasswordSettings", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"PasswordComplexity": "0",
				"PasswordLength":     "16",
				"PasswordAgeDays":    "30",
			}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "LapsPostAuthenticationActions", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"PostAuthenticationResetDelay": "8",
				"PostAuthenticationActions":    "0",
			}},
		)
	}

	if enabledSet[PillarRansomware] {
		asrAction := "1" // Block
		cfaOpt := "0"    // Block
		if exc[ExcASRAuditOnly] {
			asrAction = "2" // Audit
			cfaOpt = "1"    // Audit
		}
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DefenderDisableAntiSpyware", Scope: "Machine", State: "disabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DefenderRealTimeProtection", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DefenderPUAProtection", Scope: "Machine", State: "enabled", Elements: map[string]any{"PUAProtection": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DefenderCloudProtection", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"SpynetReporting":      "0",
				"SubmitSamplesConsent": "0",
				"BlockAtFirstSight":    true,
			}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DefenderNetworkProtection", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableNetworkProtection": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "EnableSmartScreen", Scope: "Machine", State: "enabled", Elements: map[string]any{"ShellSmartScreenLevel": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "SEHOPProtection", Scope: "Machine", State: "enabled"},
			PolicySelection{
				TemplateSlug: winSecSlug,
				PolicyName:   "DefenderAttackSurfaceReductionRules",
				Scope:        "Machine",
				State:        "enabled",
				Elements: map[string]any{
					"ASRRulesList": []string{
						"9e6c4e1f-7d60-472f-ba1a-a39ef669e4b2=" + asrAction,
						"be9ba2d9-53ea-4cdc-84e5-9b1eeee46550=" + asrAction,
						"d4f940ab-401b-4efc-aadc-ad5f3c50688a=" + asrAction,
						"3b576869-a4ec-4529-8536-b80a7769e899=" + asrAction,
						"75668c1f-73b5-4cf0-bb93-3ecf5cb7cc84=" + asrAction,
						"d3e037e1-3eb8-44c8-a917-57927947596d=" + asrAction,
						"5beb7efe-fd9a-4556-801d-275e5ffc04cc=" + asrAction,
						"92e97fa1-2edf-4476-bdd6-9dd0b4dddc7b=" + asrAction,
						"c1db55ab-c21a-4637-bb3f-a12568109d35=" + asrAction,
						"b2b3f03d-6a65-4f7b-a9c7-1c7ef74a9ba4=" + asrAction,
						"e6db77e5-3df2-4cf1-b95a-636979351e5b=" + asrAction,
					},
				},
			},
		)
		if isStrict || exc[ExcASRAuditOnly] {
			sels = append(sels, PolicySelection{
				TemplateSlug: winSecSlug,
				PolicyName:   "DefenderControlledFolderAccess",
				Scope:        "Machine",
				State:        "enabled",
				Elements:     map[string]any{"EnableControlledFolderAccess": cfaOpt},
			})
		}
	}

	if enabledSet[PillarNetwork] {
		rdpState := "disabled"
		if exc[ExcAllowRDP] {
			rdpState = "enabled"
		}
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "FirewallDomainProfile", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "FirewallPrivateProfile", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "FirewallPublicProfile", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "TurnOffMulticastNameResolution", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "ConfigureNetbiosOptions", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableNetbios": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DisableSMBv1Protocol", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "SMBServerRequireSecuritySignature", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "EnableInsecureGuestLogons", Scope: "Machine", State: "disabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "HardenedUNCPaths", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"HardenedPathsList": []string{
					`\\*\NETLOGON=RequireMutualAuthentication=1, RequireIntegrity=1, RequirePrivacy=1`,
					`\\*\SYSVOL=RequireMutualAuthentication=1, RequireIntegrity=1, RequirePrivacy=1`,
				},
			}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DisableWPAD", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DisableIPSourceRouting", Scope: "Machine", State: "enabled", Elements: map[string]any{"DisableIPSourceRouting": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "EncryptionOracleRemediation", Scope: "Machine", State: "enabled", Elements: map[string]any{"AllowEncryptionOracle": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RestrictRemoteClients", Scope: "Machine", State: "enabled", Elements: map[string]any{"RestrictRemoteClients": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "AllowRemoteDesktopConnections", Scope: "Machine", State: rdpState},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RequireRDPNetworkLevelAuth", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RDPMinEncryptionLevel", Scope: "Machine", State: "enabled", Elements: map[string]any{"MinEncryptionLevel": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RDPDisablePasswordSaving", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RDPDisableDriveRedirection", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RDPPromptForPassword", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "AllowPrintSpoolerRemoteConnections", Scope: "Machine", State: "disabled"},
		)
		if !exc[ExcLegacySMBCompat] {
			sels = append(sels, PolicySelection{
				TemplateSlug: winSecSlug,
				PolicyName:   "SMBClientRequireSecuritySignature",
				Scope:        "Machine",
				State:        "enabled",
			})
		}
	}

	if enabledSet[PillarUACAccounts] {
		lockSecs := "900"
		if isServer {
			lockSecs = "600"
		}
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "LocalAccountTokenFilterPolicy", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "RestrictAnonymousSAMAndShares", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "EnableLUA", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "ConsentPromptBehaviorAdmin", Scope: "Machine", State: "enabled", Elements: map[string]any{"ConsentPromptBehaviorAdmin": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "ConsentPromptBehaviorUser", Scope: "Machine", State: "enabled", Elements: map[string]any{"ConsentPromptBehaviorUser": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "PromptOnSecureDesktop", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "FilterAdministratorToken", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "InactivityTimeoutSecs", Scope: "Machine", State: "enabled", Elements: map[string]any{"InactivityTimeoutSecs": lockSecs}},
		)
		if isServer || isStrict {
			sels = append(sels, PolicySelection{
				TemplateSlug: winSecSlug,
				PolicyName:   "DontDisplayLastUserName",
				Scope:        "Machine",
				State:        "enabled",
			})
		}
	}

	if enabledSet[PillarRemovable] {
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "TurnOffAutoplay", Scope: "Machine", State: "enabled", Elements: map[string]any{"NoDriveTypeAutoRun": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DefaultAutoRunBehavior", Scope: "Machine", State: "enabled", Elements: map[string]any{"NoAutorun": "0"}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "BitLockerEncryptionMethod", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"EncryptionMethodWithXtsOs":  "0",
				"EncryptionMethodWithXtsFdv": "0",
				"EncryptionMethodWithXtsRdv": "0",
			}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "BitLockerRequireStartupAuth", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableBDEWithNoTPM": false}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "BitLockerOSRecoveryADBackup", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"OSRecoveryPassword":             "0",
				"OSActiveDirectoryBackup":        true,
				"OSActiveDirectoryInfoToStore":   "0",
				"OSRequireActiveDirectoryBackup": true,
				"OSHideRecoveryPage":             false,
			}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "BitLockerFDVRecoveryADBackup", Scope: "Machine", State: "enabled", Elements: map[string]any{
				"FDVRecoveryPassword":             "0",
				"FDVActiveDirectoryBackup":        true,
				"FDVActiveDirectoryInfoToStore":   "0",
				"FDVRequireActiveDirectoryBackup": true,
			}},
		)
		if !exc[ExcAllowUSBWrite] {
			sels = append(sels, PolicySelection{
				TemplateSlug: winSecSlug,
				PolicyName:   "DenyRemovableStorageWrite",
				Scope:        "Machine",
				State:        "enabled",
			})
		}
	}

	if enabledSet[PillarAuditing] {
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "EnableScriptBlockLogging", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableScriptBlockInvocationLogging": false}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "ProcessCreationIncludeCmdLine", Scope: "Machine", State: "enabled"},
		)
		if isStrict {
			sels = append(sels, PolicySelection{
				TemplateSlug: winSecSlug,
				PolicyName:   "EnablePowerShellTranscription",
				Scope:        "Machine",
				State:        "enabled",
				Elements: map[string]any{
					"OutputDirectory":        `C:\ProgramData\RMM\PSTranscripts`,
					"EnableInvocationHeader": true,
				},
			})
		}
		if !exc[ExcAllowWinRM] {
			sels = append(sels,
				PolicySelection{TemplateSlug: winSecSlug, PolicyName: "WinRMClientHardening", Scope: "Machine", State: "enabled"},
				PolicySelection{TemplateSlug: winSecSlug, PolicyName: "WinRMServiceHardening", Scope: "Machine", State: "enabled"},
			)
		}
	}

	if enabledSet[PillarPrivacy] {
		telOpt := "0"
		if isServer {
			telOpt = "1"
		}
		sels = append(sels,
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "AllowTelemetry", Scope: "Machine", State: "enabled", Elements: map[string]any{"AllowTelemetry": telOpt}},
			PolicySelection{TemplateSlug: winSecSlug, PolicyName: "DisableConsumerFeatures", Scope: "Machine", State: "enabled"},
		)
	}

	if enabledSet[PillarBrowsers] {
		sels = append(sels,
			PolicySelection{TemplateSlug: chromeSlug, PolicyName: "SafeBrowsingProtectionLevel", Scope: "Machine", State: "enabled", Elements: map[string]any{"SafeBrowsingProtectionLevel": "2"}},
			PolicySelection{TemplateSlug: chromeSlug, PolicyName: "BrowserGuestModeEnabled", Scope: "Machine", State: "disabled"},
			PolicySelection{TemplateSlug: edgeSlug, PolicyName: "SmartScreenEnabled", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: edgeSlug, PolicyName: "SmartScreenPuaEnabled", Scope: "Machine", State: "enabled"},
			PolicySelection{TemplateSlug: edgeSlug, PolicyName: "PreventSmartScreenPromptOverride", Scope: "Machine", State: "enabled"},
		)
		if !exc[ExcAllowBrowserPwMgr] {
			sels = append(sels,
				PolicySelection{TemplateSlug: chromeSlug, PolicyName: "PasswordManagerEnabled", Scope: "Machine", State: "disabled"},
				PolicySelection{TemplateSlug: edgeSlug, PolicyName: "PasswordManagerEnabled", Scope: "Machine", State: "disabled"},
			)
		}
	}

	ops, err := CompileBundle(sels, nil, customTemplates)
	if err != nil {
		return nil, fmt.Errorf("compile security baseline: %w", err)
	}
	if ops == nil {
		ops = []protocol.RegistryOperation{}
	}

	// Collect human-readable active exception labels
	var activeExcTags []string
	for _, def := range builtinBaselineExceptions() {
		if exc[def.ID] {
			activeExcTags = append(activeExcTags, def.Label)
		}
	}

	enabledList := make([]string, 0, len(enabledSet))
	for _, p := range builtinBaselinePillars() {
		if enabledSet[p.ID] {
			enabledList = append(enabledList, p.ID)
		}
	}

	return &BaselineCompileResult{
		Config: BaselineConfig{
			RoleID:         roleID,
			EnabledPillars: enabledList,
			Exceptions:     exc,
		},
		RoleName:            selectedRole.Name,
		EnabledPillarCount:  len(enabledList),
		ActiveExceptionCnt:  len(activeExcTags),
		PolicyCount:         len(sels),
		OperationCount:      len(ops),
		ADMXSelections:      sels,
		Operations:          ops,
		RegFile:             RenderRegFile(ops),
		ActiveExceptionTags: activeExcTags,
	}, nil
}
