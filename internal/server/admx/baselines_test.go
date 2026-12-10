package admx

import (
	"strings"
	"testing"
)

func TestCompileAllBaselineRoles(t *testing.T) {
	cat := GetBaselineCatalog()
	if len(cat.Roles) != 3 {
		t.Fatalf("expected 3 baseline roles, got %d", len(cat.Roles))
	}
	if len(cat.Pillars) != 8 {
		t.Fatalf("expected 8 protection pillars, got %d", len(cat.Pillars))
	}
	if len(cat.Exceptions) != 6 {
		t.Fatalf("expected 6 compatibility exceptions, got %d", len(cat.Exceptions))
	}

	for _, role := range cat.Roles {
		res, err := CompileBaseline(BaselineConfig{
			RoleID:         role.ID,
			EnabledPillars: role.DefaultPillars,
			Exceptions:     role.DefaultExceptions,
		}, nil)
		if err != nil {
			t.Fatalf("role %q failed to compile: %v", role.ID, err)
		}
		if res.PolicyCount == 0 || res.OperationCount == 0 {
			t.Fatalf("role %q compiled zero policies/operations", role.ID)
		}
		if !strings.Contains(res.RegFile, "Windows Registry Editor Version 5.00") {
			t.Fatalf("role %q did not generate valid .reg preview", role.ID)
		}
	}
}

func TestBaselineExceptionsBehavior(t *testing.T) {
	allPillars := []string{
		PillarCredentials, PillarRansomware, PillarNetwork, PillarUACAccounts,
		PillarRemovable, PillarAuditing, PillarPrivacy, PillarBrowsers,
	}

	// 1. High-security without exceptions: blocks RDP, blocks USB write, blocks ASR (=1), disables password manager
	strictRes, err := CompileBaseline(BaselineConfig{
		RoleID:         RoleHighSecurity,
		EnabledPillars: allPillars,
		Exceptions:     map[string]bool{},
	}, nil)
	if err != nil {
		t.Fatalf("strict compile failed: %v", err)
	}

	var foundRDPDeny, foundUSBWriteDeny, foundASRBlock, foundPwMgrDisabled, foundSMBClientSign, foundWinRM bool
	for _, op := range strictRes.Operations {
		if op.ValueName == "fDenyTSConnections" && op.Value == "1" {
			foundRDPDeny = true
		}
		if op.ValueName == "Deny_Write" && op.Value == "1" {
			foundUSBWriteDeny = true
		}
		if strings.Contains(op.KeyPath, `ASR\Rules`) && op.Value == "1" {
			foundASRBlock = true
		}
		if op.ValueName == "PasswordManagerEnabled" && op.Value == "0" {
			foundPwMgrDisabled = true
		}
		if strings.Contains(op.KeyPath, `LanmanWorkstation\Parameters`) && op.ValueName == "RequireSecuritySignature" {
			foundSMBClientSign = true
		}
		if strings.Contains(op.KeyPath, `WinRM\Service`) {
			foundWinRM = true
		}
	}
	if !foundRDPDeny || !foundUSBWriteDeny || !foundASRBlock || !foundPwMgrDisabled || !foundSMBClientSign || !foundWinRM {
		t.Fatalf("strict baseline missing expected controls: rdp=%v usb=%v asr=%v pwmgr=%v smb=%v winrm=%v",
			foundRDPDeny, foundUSBWriteDeny, foundASRBlock, foundPwMgrDisabled, foundSMBClientSign, foundWinRM)
	}

	// 2. All exceptions enabled: allows RDP (fDenyTSConnections=0) while preserving NLA, allows USB write, ASR in audit (=2), allows browser pw mgr, omits outbound SMB client signing & WinRM lockdown
	excRes, err := CompileBaseline(BaselineConfig{
		RoleID:         RoleHighSecurity,
		EnabledPillars: allPillars,
		Exceptions: map[string]bool{
			ExcAllowRDP:          true,
			ExcAllowUSBWrite:     true,
			ExcASRAuditOnly:      true,
			ExcAllowBrowserPwMgr: true,
			ExcLegacySMBCompat:   true,
			ExcAllowWinRM:        true,
		},
	}, nil)
	if err != nil {
		t.Fatalf("exceptions compile failed: %v", err)
	}
	if excRes.ActiveExceptionCnt != 6 {
		t.Fatalf("expected 6 active exceptions, got %d", excRes.ActiveExceptionCnt)
	}

	var foundRDPAllow, foundNLA, foundASRAudit bool
	for _, op := range excRes.Operations {
		if op.ValueName == "fDenyTSConnections" && op.Value == "0" {
			foundRDPAllow = true
		}
		if op.ValueName == "UserAuthentication" && op.Value == "1" {
			foundNLA = true
		}
		if op.ValueName == "Deny_Write" {
			t.Fatalf("expected Deny_Write to be omitted when allow_usb_write is enabled")
		}
		if op.Action == "set_value" && strings.Contains(op.KeyPath, `ASR\Rules`) {
			if op.Value != "2" {
				t.Fatalf("expected ASR rule in audit mode (=2), got %q", op.Value)
			}
			foundASRAudit = true
		}
		if op.ValueName == "PasswordManagerEnabled" {
			t.Fatalf("expected browser PasswordManagerEnabled to be omitted when allow_browser_passwords is enabled")
		}
		if strings.Contains(op.KeyPath, `LanmanWorkstation\Parameters`) && op.ValueName == "RequireSecuritySignature" {
			t.Fatalf("expected outbound SMB client signing to be omitted when legacy_smb_compat is enabled")
		}
		if strings.Contains(op.KeyPath, `WinRM\Service`) {
			t.Fatalf("expected WinRM hardening to be omitted when allow_winrm is enabled")
		}
	}
	if !foundRDPAllow || !foundNLA || !foundASRAudit {
		t.Fatalf("exceptions compile missing expected overrides: rdpAllow=%v nla=%v asrAudit=%v", foundRDPAllow, foundNLA, foundASRAudit)
	}
}
