package admx

// BaselinePreset represents a curated, one-click Microsoft Security Compliance Toolkit (SCT)
// or enterprise hardening profile composed of ADMX PolicySelections.
type BaselinePreset struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Badge       string            `json:"badge"`
	TargetRole  string            `json:"target_role"` // workstation | server | high_security
	Description string            `json:"description"`
	Selections  []PolicySelection `json:"selections"`
}

const winSecSlug = "windows-security-baseline"

// BuiltinPresets returns curated one-click security baseline presets ready to load in the GUI or deploy via API.
func BuiltinPresets() []BaselinePreset {
	return []BaselinePreset{
		{
			ID:          "win11-workstation-baseline",
			Name:        "Windows 11 Enterprise Workstation Baseline",
			Badge:       "Microsoft SCT",
			TargetRole:  "workstation",
			Description: "Microsoft Security Compliance Toolkit recommended hardening for Windows 10/11 domain & Entra-joined workstations: LSASS PPL, Credential Guard, NTLMv2-only, UAC Secure Desktop, Defender Cloud/PUA/Network Protection, SmartScreen, SMBv1/LLMNR/WPAD disabled, Hardened UNC paths, Firewall On, PowerShell ScriptBlock & 4688 auditing, RDP disabled, and BitLocker XTS-AES-256.",
			Selections:  workstationBaselineSelections(),
		},
		{
			ID:          "windows-server-member-baseline",
			Name:        "Windows Server Member Baseline",
			Badge:       "Server 2022 / 2025",
			TargetRole:  "server",
			Description: "Hardened baseline for Windows Server 2019/2022/2025 member servers: 0 cached domain logons, interactive username hidden, PrintNightmare remote spooler RPC disabled, NLA-enforced High-Encryption RDP (no drive redirection or saved credentials), SMB client & server signing required, and full PowerShell + process command-line auditing.",
			Selections:  serverBaselineSelections(),
		},
		{
			ID:          "strict-ransomware-asr-baseline",
			Name:        "High-Security Ransomware, ASR & Browser Hardening",
			Badge:       "Zero-Trust / ASR",
			TargetRole:  "high_security",
			Description: "Aggressive ransomware and credential-theft defense combining Windows Security Baseline controls with 11 Microsoft Defender Attack Surface Reduction (ASR) rules in Block mode, Controlled Folder Access, Removable USB Write Block, PowerShell Transcription, and Chrome + Edge enterprise SafeBrowsing/SmartScreen & password-store hardening.",
			Selections:  strictRansomwareASRSelections(),
		},
	}
}

func workstationBaselineSelections() []PolicySelection {
	return []PolicySelection{
		// 1. Account, Credential Protection & LSASS
		{TemplateSlug: winSecSlug, PolicyName: "LsaRunAsPPL", Scope: "Machine", State: "enabled", Elements: map[string]any{"RunAsPPL": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "WDigestAuthentication", Scope: "Machine", State: "disabled"},
		{TemplateSlug: winSecSlug, PolicyName: "DeviceGuardVirtualizationBasedSecurity", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"RequirePlatformSecurityFeatures": "0",
			"LsaCfgFlags":                     "0",
		}},
		{TemplateSlug: winSecSlug, PolicyName: "DisableDomainCreds", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "NoLMHash", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "LmCompatibilityLevel", Scope: "Machine", State: "enabled", Elements: map[string]any{"LmCompatibilityLevel": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "CachedLogonsCount", Scope: "Machine", State: "enabled", Elements: map[string]any{"CachedLogonsCount": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "LocalAccountTokenFilterPolicy", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "RestrictAnonymousSAMAndShares", Scope: "Machine", State: "enabled"},

		// 2. UAC & Logon Security
		{TemplateSlug: winSecSlug, PolicyName: "EnableLUA", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "ConsentPromptBehaviorAdmin", Scope: "Machine", State: "enabled", Elements: map[string]any{"ConsentPromptBehaviorAdmin": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "ConsentPromptBehaviorUser", Scope: "Machine", State: "enabled", Elements: map[string]any{"ConsentPromptBehaviorUser": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "PromptOnSecureDesktop", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "FilterAdministratorToken", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "InactivityTimeoutSecs", Scope: "Machine", State: "enabled", Elements: map[string]any{"InactivityTimeoutSecs": "900"}},

		// 3. Windows LAPS
		{TemplateSlug: winSecSlug, PolicyName: "LapsPasswordSettings", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"PasswordComplexity": "0",
			"PasswordLength":     "16",
			"PasswordAgeDays":    "30",
		}},
		{TemplateSlug: winSecSlug, PolicyName: "LapsPostAuthenticationActions", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"PostAuthenticationResetDelay": "8",
			"PostAuthenticationActions":    "0",
		}},

		// 4. Microsoft Defender Antivirus & Exploit Guard
		{TemplateSlug: winSecSlug, PolicyName: "DefenderDisableAntiSpyware", Scope: "Machine", State: "disabled"},
		{TemplateSlug: winSecSlug, PolicyName: "DefenderRealTimeProtection", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "DefenderPUAProtection", Scope: "Machine", State: "enabled", Elements: map[string]any{"PUAProtection": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "DefenderCloudProtection", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"SpynetReporting":      "0",
			"SubmitSamplesConsent": "0",
			"BlockAtFirstSight":    true,
		}},
		{TemplateSlug: winSecSlug, PolicyName: "DefenderNetworkProtection", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableNetworkProtection": "0"}},

		// 5. SmartScreen, CredSSP, RPC & SEHOP
		{TemplateSlug: winSecSlug, PolicyName: "EnableSmartScreen", Scope: "Machine", State: "enabled", Elements: map[string]any{"ShellSmartScreenLevel": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "EncryptionOracleRemediation", Scope: "Machine", State: "enabled", Elements: map[string]any{"AllowEncryptionOracle": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "RestrictRemoteClients", Scope: "Machine", State: "enabled", Elements: map[string]any{"RestrictRemoteClients": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "SEHOPProtection", Scope: "Machine", State: "enabled"},

		// 6. Network, SMB, DNS & Name Resolution Hardening
		{TemplateSlug: winSecSlug, PolicyName: "TurnOffMulticastNameResolution", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "ConfigureNetbiosOptions", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableNetbios": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "DisableSMBv1Protocol", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "SMBServerRequireSecuritySignature", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "SMBClientRequireSecuritySignature", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "EnableInsecureGuestLogons", Scope: "Machine", State: "disabled"},
		{TemplateSlug: winSecSlug, PolicyName: "HardenedUNCPaths", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"HardenedPathsList": []string{
				`\\*\NETLOGON=RequireMutualAuthentication=1, RequireIntegrity=1, RequirePrivacy=1`,
				`\\*\SYSVOL=RequireMutualAuthentication=1, RequireIntegrity=1, RequirePrivacy=1`,
			},
		}},
		{TemplateSlug: winSecSlug, PolicyName: "DisableWPAD", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "DisableIPSourceRouting", Scope: "Machine", State: "enabled", Elements: map[string]any{"DisableIPSourceRouting": "0"}},

		// 7. Windows Defender Firewall
		{TemplateSlug: winSecSlug, PolicyName: "FirewallDomainProfile", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "FirewallPrivateProfile", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "FirewallPublicProfile", Scope: "Machine", State: "enabled"},

		// 8. PowerShell, WinRM & Command-Line Auditing
		{TemplateSlug: winSecSlug, PolicyName: "EnableScriptBlockLogging", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableScriptBlockInvocationLogging": false}},
		{TemplateSlug: winSecSlug, PolicyName: "ProcessCreationIncludeCmdLine", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "WinRMClientHardening", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "WinRMServiceHardening", Scope: "Machine", State: "enabled"},

		// 9. Remote Desktop Services (Disabled on workstations by default, hardened if enabled)
		{TemplateSlug: winSecSlug, PolicyName: "AllowRemoteDesktopConnections", Scope: "Machine", State: "disabled"},
		{TemplateSlug: winSecSlug, PolicyName: "RequireRDPNetworkLevelAuth", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "RDPMinEncryptionLevel", Scope: "Machine", State: "enabled", Elements: map[string]any{"MinEncryptionLevel": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "RDPDisablePasswordSaving", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "RDPDisableDriveRedirection", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "RDPPromptForPassword", Scope: "Machine", State: "enabled"},

		// 10. BitLocker, AutoPlay & OS Hardening
		{TemplateSlug: winSecSlug, PolicyName: "TurnOffAutoplay", Scope: "Machine", State: "enabled", Elements: map[string]any{"NoDriveTypeAutoRun": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "DefaultAutoRunBehavior", Scope: "Machine", State: "enabled", Elements: map[string]any{"NoAutorun": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "BitLockerEncryptionMethod", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"EncryptionMethodWithXtsOs":  "0",
			"EncryptionMethodWithXtsFdv": "0",
			"EncryptionMethodWithXtsRdv": "0",
		}},
		{TemplateSlug: winSecSlug, PolicyName: "BitLockerRequireStartupAuth", Scope: "Machine", State: "enabled", Elements: map[string]any{"EnableBDEWithNoTPM": false}},
		{TemplateSlug: winSecSlug, PolicyName: "BitLockerOSRecoveryADBackup", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"OSRecoveryPassword":             "0",
			"OSActiveDirectoryBackup":        true,
			"OSActiveDirectoryInfoToStore":   "0",
			"OSRequireActiveDirectoryBackup": true,
			"OSHideRecoveryPage":             false,
		}},
		{TemplateSlug: winSecSlug, PolicyName: "BitLockerFDVRecoveryADBackup", Scope: "Machine", State: "enabled", Elements: map[string]any{
			"FDVRecoveryPassword":             "0",
			"FDVActiveDirectoryBackup":        true,
			"FDVActiveDirectoryInfoToStore":   "0",
			"FDVRequireActiveDirectoryBackup": true,
		}},
		{TemplateSlug: winSecSlug, PolicyName: "AllowTelemetry", Scope: "Machine", State: "enabled", Elements: map[string]any{"AllowTelemetry": "0"}},
		{TemplateSlug: winSecSlug, PolicyName: "DisableConsumerFeatures", Scope: "Machine", State: "enabled"},
		{TemplateSlug: winSecSlug, PolicyName: "AllowPrintSpoolerRemoteConnections", Scope: "Machine", State: "disabled"},
	}
}

func serverBaselineSelections() []PolicySelection {
	base := workstationBaselineSelections()
	out := make([]PolicySelection, 0, len(base)+2)
	for _, s := range base {
		switch s.PolicyName {
		case "CachedLogonsCount":
			// Option index 2 -> "0" cached logons on member servers to prevent cached domain credential dumping
			s.Elements = map[string]any{"CachedLogonsCount": "2"}
		case "AllowRemoteDesktopConnections":
			// Member servers typically allow administrative RDP strictly gated by NLA + High Encryption + No Drive Redir
			s.State = "enabled"
		case "AllowTelemetry":
			// Option index 1 -> Security Only (0) on Windows Server / Enterprise
			s.Elements = map[string]any{"AllowTelemetry": "1"}
		case "InactivityTimeoutSecs":
			s.Elements = map[string]any{"InactivityTimeoutSecs": "600"}
		}
		out = append(out, s)
	}
	out = append(out, PolicySelection{
		TemplateSlug: winSecSlug,
		PolicyName:   "DontDisplayLastUserName",
		Scope:        "Machine",
		State:        "enabled",
	})
	return out
}

func strictRansomwareASRSelections() []PolicySelection {
	out := workstationBaselineSelections()
	out = append(out,
		// Microsoft Defender Attack Surface Reduction (ASR) rules in Block mode (=1)
		PolicySelection{
			TemplateSlug: winSecSlug,
			PolicyName:   "DefenderAttackSurfaceReductionRules",
			Scope:        "Machine",
			State:        "enabled",
			Elements: map[string]any{
				"ASRRulesList": []string{
					"9e6c4e1f-7d60-472f-ba1a-a39ef669e4b2=1", // Block credential stealing from lsass.exe
					"be9ba2d9-53ea-4cdc-84e5-9b1eeee46550=1", // Block executable content from email client and webmail
					"d4f940ab-401b-4efc-aadc-ad5f3c50688a=1", // Block all Office applications from creating child processes
					"3b576869-a4ec-4529-8536-b80a7769e899=1", // Block Office applications from creating executable content
					"75668c1f-73b5-4cf0-bb93-3ecf5cb7cc84=1", // Block Office applications from injecting code into other processes
					"d3e037e1-3eb8-44c8-a917-57927947596d=1", // Block JavaScript or VBScript from launching downloaded executable content
					"5beb7efe-fd9a-4556-801d-275e5ffc04cc=1", // Block execution of potentially obfuscated scripts
					"92e97fa1-2edf-4476-bdd6-9dd0b4dddc7b=1", // Block Win32 API calls from Office macros
					"c1db55ab-c21a-4637-bb3f-a12568109d35=1", // Use advanced protection against ransomware
					"b2b3f03d-6a65-4f7b-a9c7-1c7ef74a9ba4=1", // Block untrusted and unsigned processes that run from USB
					"e6db77e5-3df2-4cf1-b95a-636979351e5b=1", // Block persistence through WMI event subscription
				},
			},
		},
		PolicySelection{
			TemplateSlug: winSecSlug,
			PolicyName:   "DefenderControlledFolderAccess",
			Scope:        "Machine",
			State:        "enabled",
			Elements:     map[string]any{"EnableControlledFolderAccess": "0"},
		},
		PolicySelection{
			TemplateSlug: winSecSlug,
			PolicyName:   "DenyRemovableStorageWrite",
			Scope:        "Machine",
			State:        "enabled",
		},
		PolicySelection{
			TemplateSlug: winSecSlug,
			PolicyName:   "EnablePowerShellTranscription",
			Scope:        "Machine",
			State:        "enabled",
			Elements: map[string]any{
				"OutputDirectory":        `C:\ProgramData\RMM\PSTranscripts`,
				"EnableInvocationHeader": true,
			},
		},
		// Enterprise Browser Hardening (Google Chrome + Microsoft Edge)
		PolicySelection{
			TemplateSlug: "google-chrome",
			PolicyName:   "SafeBrowsingProtectionLevel",
			Scope:        "Machine",
			State:        "enabled",
			Elements:     map[string]any{"SafeBrowsingProtectionLevel": "2"}, // Enhanced Safe Browsing
		},
		PolicySelection{
			TemplateSlug: "google-chrome",
			PolicyName:   "PasswordManagerEnabled",
			Scope:        "Machine",
			State:        "disabled",
		},
		PolicySelection{
			TemplateSlug: "google-chrome",
			PolicyName:   "BrowserGuestModeEnabled",
			Scope:        "Machine",
			State:        "disabled",
		},
		PolicySelection{
			TemplateSlug: "microsoft-edge",
			PolicyName:   "SmartScreenEnabled",
			Scope:        "Machine",
			State:        "enabled",
		},
		PolicySelection{
			TemplateSlug: "microsoft-edge",
			PolicyName:   "SmartScreenPuaEnabled",
			Scope:        "Machine",
			State:        "enabled",
		},
		PolicySelection{
			TemplateSlug: "microsoft-edge",
			PolicyName:   "PreventSmartScreenPromptOverride",
			Scope:        "Machine",
			State:        "enabled",
		},
		PolicySelection{
			TemplateSlug: "microsoft-edge",
			PolicyName:   "PasswordManagerEnabled",
			Scope:        "Machine",
			State:        "disabled",
		},
	)
	return out
}
