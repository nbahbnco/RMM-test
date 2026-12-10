package admx

import (
	"strings"
	"testing"
	"time"

	"github.com/ivan/rmm/pkg/protocol"
)

func TestBuiltinBrowserAndWindowsSecurityADMX(t *testing.T) {
	all, err := LoadAll(nil)
	if err != nil {
		t.Fatalf("LoadAll built-ins: %v", err)
	}
	if len(all) < 5 {
		t.Fatalf("expected at least 5 built-in ADMX bundles (Windows Security Baseline + 4 browsers), got %d", len(all))
	}
	if all[0].Slug != "windows-security-baseline" {
		t.Fatalf("expected windows-security-baseline first in LoadAll order, got %q", all[0].Slug)
	}
	if all[0].Group != "windows" {
		t.Fatalf("expected windows-security-baseline group='windows', got %q", all[0].Group)
	}
	if all[0].PolicyCount < 45 {
		t.Fatalf("expected >=45 policies in windows-security-baseline, got %d", all[0].PolicyCount)
	}

	recCount := 0
	for _, p := range all[0].Policies {
		if p.RecommendedState == "enabled" || p.RecommendedState == "disabled" {
			recCount++
		}
	}
	if recCount < 40 {
		t.Fatalf("expected most Windows Security Baseline policies to carry RecommendedState, got %d/%d", recCount, all[0].PolicyCount)
	}

	wantSlugs := map[string]bool{
		"windows-security-baseline": false,
		"google-chrome":             false,
		"microsoft-edge":            false,
		"mozilla-firefox":           false,
		"brave-browser":             false,
	}
	for _, td := range all {
		if !td.ReadOnly {
			t.Fatalf("expected built-in ADMX %s to be ReadOnly", td.Slug)
		}
		if td.PolicyCount == 0 {
			t.Fatalf("expected policies in %s", td.Slug)
		}
		wantSlugs[td.Slug] = true
	}
	for s, seen := range wantSlugs {
		if !seen {
			t.Fatalf("missing built-in ADMX bundle %q", s)
		}
	}

	// Compile Chrome Incognito disabled + ExtensionInstallForcelist + Firefox ImportEnterpriseRoots + Custom arbitrary registry keys.
	ops, err := CompileBundle(
		[]PolicySelection{
			{
				TemplateSlug: "google-chrome",
				PolicyName:   "IncognitoModeAvailability",
				Scope:        "Machine",
				State:        "enabled",
				Elements: map[string]any{
					"IncognitoModeAvailability": "1",
				},
			},
			{
				TemplateSlug: "google-chrome",
				PolicyName:   "ExtensionInstallForcelist",
				Scope:        "Machine",
				State:        "enabled",
				Elements: map[string]any{
					"ExtensionInstallForcelistDesc": []string{
						"cjpalhdlnbpafiamejdnhcphjbkeiagm;https://clients2.google.com/service/update2/crx",
						"ddkjiahejlhfcafbddmgiahcphecmpfh;https://clients2.google.com/service/update2/crx",
					},
				},
			},
			{
				TemplateSlug: "mozilla-firefox",
				PolicyName:   "ImportEnterpriseRoots",
				Scope:        "Machine",
				State:        "enabled",
			},
			{
				TemplateSlug: "brave-browser",
				PolicyName:   "TorDisabled",
				Scope:        "Machine",
				State:        "not_configured",
			},
		},
		[]protocol.RegistryOperation{
			{
				Action:    "set_value",
				Hive:      "HKLM",
				KeyPath:   `SOFTWARE\RMM\CustomPolicy`,
				ValueName: "Environment",
				ValueType: "REG_SZ",
				Value:     "Production",
			},
			{
				Action:    "set_value",
				Hive:      "HKLM",
				KeyPath:   `SOFTWARE\RMM\CustomPolicy`,
				ValueName: "MaxSessions",
				ValueType: "REG_DWORD",
				Value:     "0x10",
			},
		},
		nil,
	)
	if err != nil {
		t.Fatalf("CompileBundle: %v", err)
	}
	if len(ops) != 8 {
		t.Fatalf("expected 8 compiled registry operations, got %d: %+v", len(ops), ops)
	}

	regFile := RenderRegFile(ops)
	for _, snippet := range []string{
		"Windows Registry Editor Version 5.00",
		`[HKEY_LOCAL_MACHINE\Software\Policies\Google\Chrome]`,
		`"IncognitoModeAvailability"=dword:00000001`,
		`[HKEY_LOCAL_MACHINE\Software\Policies\Google\Chrome\ExtensionInstallForcelist]`,
		`"1"="cjpalhdlnbpafiamejdnhcphjbkeiagm;https://clients2.google.com/service/update2/crx"`,
		`[HKEY_LOCAL_MACHINE\Software\Policies\Mozilla\Firefox\Certificates]`,
		`"ImportEnterpriseRoots"=dword:00000001`,
		`"TorDisabled"=-`,
		`"MaxSessions"=dword:00000010`,
	} {
		if !strings.Contains(regFile, snippet) {
			t.Fatalf("expected .reg output to contain %q, got:\n%s", snippet, regFile)
		}
	}
}

func TestBuiltinSecurityBaselinePresetsCompile(t *testing.T) {
	presets := BuiltinPresets()
	if len(presets) < 3 {
		t.Fatalf("expected at least 3 built-in security baseline presets, got %d", len(presets))
	}
	for _, pr := range presets {
		if pr.ID == "" || pr.Name == "" || len(pr.Selections) == 0 {
			t.Fatalf("invalid preset metadata: %+v", pr)
		}
		ops, err := CompileBundle(pr.Selections, nil, nil)
		if err != nil {
			t.Fatalf("CompileBundle preset %s: %v", pr.ID, err)
		}
		if len(ops) < 50 {
			t.Fatalf("expected preset %s to compile >=50 registry operations, got %d", pr.ID, len(ops))
		}
		reg := RenderRegFile(ops)
		for _, mustHave := range []string{
			`"RunAsPPL"=dword:00000001`,
			`"UseLogonCredential"=dword:00000000`,
			`"LmCompatibilityLevel"=dword:00000005`,
			`"EnableScriptBlockLogging"=dword:00000001`,
			`"\\\\*\\NETLOGON"="RequireMutualAuthentication=1, RequireIntegrity=1, RequirePrivacy=1"`,
			`"RegisterSpoolerRemoteRpcEndPoint"=dword:00000002`,
		} {
			if !strings.Contains(reg, mustHave) {
				t.Fatalf("preset %s .reg missing %q:\n%s", pr.ID, mustHave, reg)
			}
		}
		if pr.ID == "strict-ransomware-asr-baseline" {
			if !strings.Contains(reg, `"9e6c4e1f-7d60-472f-ba1a-a39ef669e4b2"="1"`) {
				t.Fatalf("expected ASR LSASS rule in strict-ransomware-asr-baseline .reg:\n%s", reg)
			}
		}
	}
}

func TestCustomUploadedADMXXML(t *testing.T) {
	customADMX := `<?xml version="1.0" encoding="utf-8"?>
<policyDefinitions revision="1.0" schemaVersion="1.0">
  <policyNamespaces><target prefix="vivaldi" namespace="Vivaldi.Policies" /></policyNamespaces>
  <categories><category name="vivaldi_cat" displayName="$(string.Cat_Vivaldi)" /></categories>
  <policies>
    <policy name="SyncDisabled" class="Both" displayName="$(string.SyncDisabled)" key="Software\Policies\Vivaldi" valueName="SyncDisabled">
      <parentCategory ref="vivaldi_cat" />
      <enabledValue><decimal value="1"/></enabledValue>
      <disabledValue><decimal value="0"/></disabledValue>
    </policy>
  </policies>
</policyDefinitions>`
	customADML := `<?xml version="1.0" encoding="utf-8"?>
<policyDefinitionResources revision="1.0" schemaVersion="1.0">
  <displayName>Vivaldi Enterprise</displayName>
  <resources>
    <stringTable>
      <string id="Cat_Vivaldi">Vivaldi Browser</string>
      <string id="SyncDisabled">Disable Vivaldi Sync</string>
    </stringTable>
  </resources>
</policyDefinitionResources>`

	src := []CustomTemplateSource{{
		Slug:      "vivaldi-browser",
		Vendor:    "Vivaldi",
		ADMXXML:   customADMX,
		ADMLXML:   customADML,
		UpdatedAt: time.Now().UTC(),
	}}

	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "vivaldi-browser",
		PolicyName:   "SyncDisabled",
		Scope:        "User",
		State:        "enabled",
	}}, nil, src)
	if err != nil {
		t.Fatalf("CompileBundle custom ADMX: %v", err)
	}
	if len(ops) != 1 || ops[0].Hive != "HKCU" || ops[0].KeyPath != `Software\Policies\Vivaldi` || ops[0].Value != "1" {
		t.Fatalf("unexpected custom ADMX compiled op: %+v", ops)
	}
}
