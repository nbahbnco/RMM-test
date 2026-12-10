package catalog

import (
	"reflect"
	"strings"
	"testing"
)

func TestAllBuiltinTemplatesValidAndComplete(t *testing.T) {
	all, err := ResolveAll(nil)
	if err != nil {
		t.Fatalf("ResolveAll failed: %v", err)
	}
	var pkgCount, instCount int
	instBySlug := make(map[string]Template)
	for _, tmpl := range all {
		if !tmpl.Builtin || !tmpl.ReadOnly {
			t.Fatalf("template %q must be builtin and read_only", tmpl.Slug)
		}
		switch tmpl.Kind {
		case KindInstaller:
			instCount++
			instBySlug[tmpl.Slug] = tmpl
		case KindPackage:
			pkgCount++
			if tmpl.DetectionRule == nil {
				t.Errorf("package template %q is missing detection_rule", tmpl.Slug)
			}
			if tmpl.InstallerType != "winget" && tmpl.DownloadURL == "" {
				t.Errorf("package template %q is missing download_url", tmpl.Slug)
			}
		default:
			t.Fatalf("unexpected kind %q on %q", tmpl.Kind, tmpl.Slug)
		}
	}
	wantInstallers := []string{
		"advanced-installer",
		"clickonce",
		"cpack",
		"electron-builder",
		"innosetup",
		"install4j",
		"installaware",
		"installbuilder",
		"installshield",
		"izpack",
		"jpackage",
		"msi",
		"msix",
		"nsis",
		"qt-ifw",
		"tauri",
		"velopack",
		"winget",
		"wix",
		"zip",
	}
	if instCount != len(wantInstallers) {
		t.Fatalf("expected %d built-in installer profiles, got %d", len(wantInstallers), instCount)
	}
	for _, slug := range wantInstallers {
		if _, ok := instBySlug[slug]; !ok {
			t.Errorf("expected built-in installer profile %q to exist", slug)
		}
	}
	if pkgCount < 20 {
		t.Fatalf("expected at least 20 built-in package templates, got %d", pkgCount)
	}

	// Verify NSIS trailing /D= argument placement on notepadplusplus
	npp, ok := Get("notepadplusplus")
	if !ok {
		t.Fatal("notepadplusplus template missing")
	}
	nppArgs, _, err := ResolveArgs(npp.SilentArgs, npp.Parameters, map[string]string{
		"NO_UPDATER": "--noUpdater",
		"INSTALLDIR": `C:\Program Files\Notepad++`,
	}, DeviceContext{Hostname: "WIN11"})
	if err != nil {
		t.Fatalf("notepadplusplus ResolveArgs: %v", err)
	}
	wantNPP := []string{"/S", "--noUpdater", `/D=C:\Program Files\Notepad++`}
	if !reflect.DeepEqual(nppArgs, wantNPP) {
		t.Fatalf("got npp args %v, want %v", nppArgs, wantNPP)
	}
}

func TestInstallerProfilesResolveArgsAndInheritance(t *testing.T) {
	dev := DeviceContext{Hostname: "WIN11-01"}

	cases := []struct {
		slug      string
		wantType  string
		overrides map[string]string
		wantArgs  []string
	}{
		{
			slug:     "wix",
			wantType: "exe",
			overrides: map[string]string{
				"INSTALLFOLDER": `C:\Program Files\MyApp`,
				"LOG_FILE":      `C:\Temp\wix.log`,
			},
			wantArgs: []string{"/install", "/quiet", "/norestart", `INSTALLFOLDER=C:\Program Files\MyApp`, "/log", `C:\Temp\wix.log`},
		},
		{
			slug:     "installshield",
			wantType: "exe",
			overrides: map[string]string{
				"LOG_FILE": `C:\Temp\is.log`,
			},
			wantArgs: []string{"/s", "/v/qn /norestart", `/f2C:\Temp\is.log`},
		},
		{
			slug:     "advanced-installer",
			wantType: "exe",
			overrides: map[string]string{
				"APPDIR": `C:\Apps\Adv`,
			},
			wantArgs: []string{"/exenoui", "/qn", "/norestart", `APPDIR=C:\Apps\Adv`, "ALLUSERS=1"},
		},
		{
			slug:     "installaware",
			wantType: "exe",
			overrides: map[string]string{
				"TARGETDIR": `C:\Apps\IA`,
				"LOG_FILE":  `C:\Temp\ia.log`,
			},
			wantArgs: []string{"/s", `TARGETDIR=C:\Apps\IA`, `/l=C:\Temp\ia.log`},
		},
		{
			slug:     "velopack",
			wantType: "exe",
			overrides: map[string]string{
				"INSTALL_TO": `C:\Program Files\VeloApp`,
			},
			wantArgs: []string{"--silent", "--installTo", `C:\Program Files\VeloApp`},
		},
		{
			slug:      "msix",
			wantType:  "msix",
			overrides: map[string]string{},
			wantArgs:  []string{"PROVISION=true"},
		},
		{
			slug:     "clickonce",
			wantType: "clickonce",
			overrides: map[string]string{
				"MANIFEST_URL": "https://apps.corp.local/Tool.application",
			},
			wantArgs: []string{"MANIFEST_URL=https://apps.corp.local/Tool.application", "RUN_AS=active_user"},
		},
		{
			slug:     "qt-ifw",
			wantType: "exe",
			overrides: map[string]string{
				"ROOT": `C:\Program Files\QtTool`,
			},
			wantArgs: []string{"--accept-licenses", "--default-answer", "--confirm-command", "install", "--root", `C:\Program Files\QtTool`},
		},
		{
			slug:     "install4j",
			wantType: "exe",
			overrides: map[string]string{
				"DIR":     `C:\Program Files\JavaTool`,
				"VARFILE": `C:\Temp\response.varfile`,
			},
			wantArgs: []string{"-q", "-overwrite", "-dir", `C:\Program Files\JavaTool`, "-varfile", `C:\Temp\response.varfile`},
		},
		{
			slug:     "installbuilder",
			wantType: "exe",
			overrides: map[string]string{
				"PREFIX": `C:\Program Files\BitRockApp`,
			},
			wantArgs: []string{"--mode", "unattended", "--unattendedmodeui", "none", "--prefix", `C:\Program Files\BitRockApp`},
		},
		{
			slug:     "izpack",
			wantType: "jar",
			overrides: map[string]string{
				"AUTO_XML": `C:\Temp\auto-install.xml`,
			},
			wantArgs: []string{"-options-system", "-auto", `C:\Temp\auto-install.xml`},
		},
		{
			slug:     "cpack",
			wantType: "exe",
			overrides: map[string]string{
				"INSTALLDIR": `C:\Program Files\CMakeApp`,
			},
			wantArgs: []string{"/S", `/D=C:\Program Files\CMakeApp`},
		},
		{
			slug:     "electron-builder",
			wantType: "exe",
			overrides: map[string]string{
				"INSTALLDIR": `C:\Program Files\ElectronApp`,
			},
			wantArgs: []string{"/S", "/allusers", `/D=C:\Program Files\ElectronApp`},
		},
		{
			slug:     "tauri",
			wantType: "exe",
			overrides: map[string]string{
				"INSTALLDIR": `C:\Program Files\TauriApp`,
			},
			wantArgs: []string{"/S", `/D=C:\Program Files\TauriApp`},
		},
		{
			slug:     "jpackage",
			wantType: "exe",
			overrides: map[string]string{
				"LOG_FILE": `C:\Temp\jpkg.log`,
			},
			wantArgs: []string{"/quiet", "/norestart", "/log", `C:\Temp\jpkg.log`},
		},
		{
			slug:     "winget",
			wantType: "winget",
			overrides: map[string]string{
				"LOCATION": `C:\Tools\App`,
			},
			wantArgs: []string{"--location", `C:\Tools\App`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			tmpl, ok := Get(tc.slug)
			if !ok {
				t.Fatalf("missing installer profile %q", tc.slug)
			}
			if tmpl.InstallerType != tc.wantType {
				t.Fatalf("installer_type=%q, want %q", tmpl.InstallerType, tc.wantType)
			}
			gotArgs, _, err := ResolveArgs(tmpl.SilentArgs, tmpl.Parameters, tc.overrides, dev)
			if err != nil {
				t.Fatalf("ResolveArgs(%s): %v", tc.slug, err)
			}
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Fatalf("got args %v, want %v", gotArgs, tc.wantArgs)
			}

			// Ensure a child package template extending this base profile validates cleanly
			var extraLine string
			if tc.wantType == "winget" {
				extraLine = "winget_id: Contoso.SampleApp\n"
			} else {
				extraLine = "download_url: https://example.com/setup.bin\n"
			}
			childYAML := "slug: test-" + tc.slug + "-pkg\nextends: " + tc.slug + "\nname: Sample " + tc.slug + "\n" + extraLine
			resolved, err := PreviewAndValidate(childYAML, nil, true)
			if err != nil {
				t.Fatalf("child extending %q failed validation: %v", tc.slug, err)
			}
			if resolved.InstallerType != tc.wantType {
				t.Fatalf("child inherited installer_type=%q, want %q", resolved.InstallerType, tc.wantType)
			}
		})
	}
}

func TestZabbixAndGLPITemplateResolution(t *testing.T) {
	zbx, ok := Get("zabbix-agent2")
	if !ok {
		t.Fatal("zabbix-agent2 template missing")
	}
	if !zbx.Builtin || !zbx.ReadOnly {
		t.Fatal("expected zabbix-agent2 to be built-in and read-only")
	}
	if zbx.InstallerType != "msi" {
		t.Fatalf("expected inherited installer_type=msi, got %q", zbx.InstallerType)
	}
	if !reflect.DeepEqual(zbx.InheritanceChain, []string{"zabbix-agent2", "msi"}) {
		t.Fatalf("unexpected inheritance chain: %v", zbx.InheritanceChain)
	}

	dev := DeviceContext{
		ID:        "agent-uuid-1",
		OrgID:     "org-uuid-1",
		OrgName:   "Acme Iberia",
		Hostname:  "DESKTOP-B9G14B3",
		OS:        "windows",
		Arch:      "amd64",
		Groups:    "workstations,laptops",
		OrgGroups: "finance-desktops",
	}

	if _, _, err := ResolveArgs(zbx.SilentArgs, zbx.Parameters, map[string]string{}, dev); err == nil {
		t.Fatal("expected error when required SERVER parameter is empty")
	}

	args, _, err := ResolveArgs(zbx.SilentArgs, zbx.Parameters, map[string]string{
		"SERVER":       "192.168.100.100",
		"SERVERACTIVE": "192.168.100.100:10051",
		"INSTALLDIR":   `C:\Program Files\Zabbix2`,
	}, dev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{
		"SERVER=192.168.100.100",
		"SERVERACTIVE=192.168.100.100:10051",
		"HOSTNAME=DESKTOP-B9G14B3",
		"LISTENPORT=10050",
		"HOSTMETADATA=Windows",
		"ENABLEPATH=1",
		`INSTALLDIR=C:\Program Files\Zabbix2`,
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("got args %v, want %v", args, want)
	}

	glpi, ok := Get("glpi-agent")
	if !ok {
		t.Fatal("glpi-agent template missing")
	}
	glpiArgs, _, err := ResolveArgs(glpi.SilentArgs, glpi.Parameters, map[string]string{
		"SERVER": "https://glpi.internal/front/inventory.php",
		"TAG":    "{{org.name}} | {{device.groups}} | {{device.org_groups}}",
		"RUNNOW": "0",
	}, dev)
	if err != nil {
		t.Fatalf("unexpected glpi error: %v", err)
	}
	wantGLPI := []string{
		"SERVER=https://glpi.internal/front/inventory.php",
		"TAG=Acme Iberia | workstations,laptops | finance-desktops",
		"EXECMODE=1",
		"RUNNOW=0",
		"ADD_FIREWALL_EXCEPTION=1",
		"NO_SSL_CHECK=0",
		"HTTPD_TRUST=127.0.0.1/32",
	}
	if !reflect.DeepEqual(glpiArgs, wantGLPI) {
		t.Fatalf("got glpi args %v, want %v", glpiArgs, wantGLPI)
	}
}

func TestInnoSetupInheritanceAndCustomYAMLTemplates(t *testing.T) {
	gs, ok := Get("greenshot")
	if !ok {
		t.Fatal("greenshot template missing")
	}
	if gs.InstallerType != "exe" {
		t.Fatalf("expected greenshot to inherit installer_type=exe from innosetup, got %q", gs.InstallerType)
	}
	wantSilent := []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-"}
	if !reflect.DeepEqual(gs.SilentArgs, wantSilent) {
		t.Fatalf("got silent_args %v, want %v", gs.SilentArgs, wantSilent)
	}

	args, _, err := ResolveArgs(gs.SilentArgs, gs.Parameters, map[string]string{
		"DIR": `C:\Tools\Greenshot`,
	}, DeviceContext{Hostname: "WIN11"})
	if err != nil {
		t.Fatalf("ResolveArgs failed: %v", err)
	}
	wantArgs := []string{
		"/VERYSILENT",
		"/SUPPRESSMSGBOXES",
		"/NORESTART",
		"/SP-",
		"/MERGETASKS=!startup",
		`/DIR=C:\Tools\Greenshot`,
	}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("got %v, want %v", args, wantArgs)
	}

	// Attempt to overwrite built-in slug must fail when requireWritable=true
	_, err = PreviewAndValidate("slug: msi\nname: Hacked MSI\ninstaller_type: msi\n", nil, true)
	if err == nil || !strings.Contains(err.Error(), "read-only built-in") {
		t.Fatalf("expected built-in read-only guard error, got %v", err)
	}

	// Multi-level custom YAML template inheriting from zabbix-agent2 -> msi
	customYAML := `# Client HQ Zabbix Profile
slug: zabbix-client-hq
extends: zabbix-agent2
name: Zabbix Agent 2 (Client HQ Profile)
parameters:
  - key: SERVER
    default: "10.20.30.40"
`
	resolved, err := PreviewAndValidate(customYAML, nil, true)
	if err != nil {
		t.Fatalf("custom preview failed: %v", err)
	}
	if resolved.ReadOnly || resolved.Builtin {
		t.Fatal("custom template should be writable")
	}
	if !reflect.DeepEqual(resolved.InheritanceChain, []string{"zabbix-client-hq", "zabbix-agent2", "msi"}) {
		t.Fatalf("unexpected chain: %v", resolved.InheritanceChain)
	}

	// Cycle detection
	customPool := []CustomSource{
		{Slug: "alpha", YAML: "slug: alpha\nextends: beta\nname: Alpha\n"},
	}
	_, err = PreviewAndValidate("slug: beta\nextends: alpha\nname: Beta\n", customPool, true)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}
