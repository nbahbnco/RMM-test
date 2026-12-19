package admx

import (
	"strings"
	"testing"
)

// The common browser baseline ships universal policies that fan one setting
// out to every supported browser via <enabledList>/<disabledList>.

func loadCommon(t *testing.T) *TemplateDetail {
	t.Helper()
	td, found, err := ResolveOne("common-browser-baseline", nil)
	if err != nil || !found {
		t.Fatalf("resolve common-browser-baseline: found=%v err=%v", found, err)
	}
	return td
}

func TestCommonPasswordManagerFansOutToAllBrowsers(t *testing.T) {
	td := loadCommon(t)
	if len(td.Policies) != 6 {
		t.Fatalf("expected 6 universal policies, got %d", len(td.Policies))
	}
	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonPasswordManagerEnabled",
		State:        "enabled",
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(ops) != 4 {
		t.Fatalf("expected 4 set_value ops (Chrome/Edge/Brave/Firefox), got %d: %+v", len(ops), ops)
	}
	seen := map[string]bool{}
	for _, op := range ops {
		if op.Action != "set_value" || op.ValueName != "PasswordManagerEnabled" || op.Value != "1" {
			t.Fatalf("unexpected op: %+v", op)
		}
		seen[op.KeyPath] = true
	}
	for _, key := range []string{
		`Software\Policies\Google\Chrome`,
		`Software\Policies\Microsoft\Edge`,
		`Software\Policies\BraveSoftware\Brave`,
		`Software\Policies\Mozilla\Firefox`,
	} {
		if !seen[key] {
			t.Fatalf("missing fan-out target %q in %+v", key, ops)
		}
	}
}

func TestCommonHomepageInterpolatesElementIntoAllBrowsers(t *testing.T) {
	loadCommon(t)
	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonHomepageURL",
		State:        "enabled",
		Elements:     map[string]any{"HomepageURL": "https://intranet.corp.example.com"},
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// 1 element op (Chrome) + 3 interpolated list items (Edge/Brave/Firefox).
	if len(ops) != 4 {
		t.Fatalf("expected 4 ops, got %d: %+v", len(ops), ops)
	}
	for _, op := range ops {
		if op.Action != "set_value" || op.Value != "https://intranet.corp.example.com" {
			t.Fatalf("expected the same URL everywhere, got %+v", op)
		}
	}
	// Firefox uses its own value name (URL); the Chromium browsers share HomepageLocation.
	names := map[string]string{}
	for _, op := range ops {
		names[strings.ToLower(op.KeyPath)] = op.ValueName
	}
	if names[`software\policies\mozilla\firefox\homepage`] != "URL" {
		t.Fatalf("firefox should write URL, got %q", names[`software\policies\mozilla\firefox\homepage`])
	}
}

func TestCommonDohSkipsEmptyOptionalProviderURL(t *testing.T) {
	loadCommon(t)
	// No provider URL given: the optional Firefox ProviderURL item must be skipped.
	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonDnsOverHttps",
		State:        "enabled",
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, op := range ops {
		if op.ValueName == "ProviderURL" {
			t.Fatalf("empty optional provider URL should be skipped, got %+v", op)
		}
	}
	var chromeMode, firefoxEnabled bool
	for _, op := range ops {
		if op.ValueName == "DnsOverHttpsMode" && op.Value == "secure" {
			chromeMode = true
		}
		if op.ValueName == "Enabled" && op.Value == "1" {
			firefoxEnabled = true
		}
	}
	if !chromeMode || !firefoxEnabled {
		t.Fatalf("expected Chrome secure mode + Firefox Enabled=1, got %+v", ops)
	}

	// With a provider URL, the Firefox item appears with the interpolated value.
	ops, err = CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonDnsOverHttps",
		State:        "enabled",
		Elements:     map[string]any{"DohProviderURL": "https://dns.example/dns-query"},
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	var found bool
	for _, op := range ops {
		if op.ValueName == "ProviderURL" && op.Value == "https://dns.example/dns-query" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected interpolated ProviderURL, got %+v", ops)
	}
}

func TestCommonPrivateBrowsingDisabledFansOut(t *testing.T) {
	loadCommon(t)
	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonPrivateBrowsingDisabled",
		State:        "enabled",
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	want := map[string]string{
		`Software\Policies\Google\Chrome`:       "IncognitoModeAvailability",
		`Software\Policies\Microsoft\Edge`:      "InPrivateModeAvailability",
		`Software\Policies\BraveSoftware\Brave`: "IncognitoModeAvailability",
		`Software\Policies\Mozilla\Firefox`:     "DisablePrivateBrowsing",
	}
	if len(ops) != len(want) {
		t.Fatalf("expected %d ops, got %d: %+v", len(want), len(ops), ops)
	}
	for _, op := range ops {
		name, ok := want[op.KeyPath]
		if !ok || op.ValueName != name || op.Value != "1" {
			t.Fatalf("unexpected op: %+v", op)
		}
		delete(want, op.KeyPath)
	}
	if len(want) != 0 {
		t.Fatalf("missing targets: %v", want)
	}

	// Disabled restores availability (0) everywhere.
	ops, err = CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonPrivateBrowsingDisabled",
		State:        "disabled",
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, op := range ops {
		if op.Value != "0" {
			t.Fatalf("disabled state should write 0 everywhere, got %+v", op)
		}
	}
}

func TestCommonURLListFanoutNumberedValues(t *testing.T) {
	loadCommon(t)
	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonURLBlocklist",
		State:        "enabled",
		Elements:     map[string]any{"URLBlockList": "https://evil.example\nhttps://ads.example"},
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// 4 subkeys x (1 create_key + 2 numbered values) = 12 ops.
	if len(ops) != 12 {
		t.Fatalf("expected 12 ops, got %d: %+v", len(ops), ops)
	}
	subkeys := map[string]bool{}
	for _, op := range ops {
		subkeys[op.KeyPath] = true
		if op.Action == "set_value" && op.ValueType != "REG_SZ" {
			t.Fatalf("list values must be REG_SZ: %+v", op)
		}
	}
	for _, k := range []string{
		`Software\Policies\Google\Chrome\URLBlocklist`,
		`Software\Policies\Microsoft\Edge\URLBlocklist`,
		`Software\Policies\BraveSoftware\Brave\URLBlocklist`,
		`Software\Policies\Mozilla\Firefox\WebsiteFilter\Block`,
	} {
		if !subkeys[k] {
			t.Fatalf("missing fan-out subkey %q", k)
		}
	}

	// Allowlist: Chromium browsers only (Firefox has no equivalent).
	ops, err = CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonURLAllowlist",
		State:        "enabled",
		Elements:     map[string]any{"URLAllowList": "https://intranet.corp"},
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, op := range ops {
		if strings.Contains(strings.ToLower(op.KeyPath), "firefox") {
			t.Fatalf("allowlist must not target Firefox: %+v", op)
		}
	}

	// Not Configured cleans up every fan-out subkey.
	ops, err = CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonURLBlocklist",
		State:        "not_configured",
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	deletions := 0
	for _, op := range ops {
		if op.Action == "delete_key" {
			deletions++
		}
	}
	if deletions != 4 {
		t.Fatalf("expected 4 delete_key ops (one per subkey), got %d: %+v", deletions, ops)
	}
}

func TestCommonDohDisabledMeansUnavailable(t *testing.T) {
	loadCommon(t)
	ops, err := CompileBundle([]PolicySelection{{
		TemplateSlug: "common-browser-baseline",
		PolicyName:   "CommonDnsOverHttps",
		State:        "disabled",
	}}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	var chromeOff, firefoxZero bool
	for _, op := range ops {
		// delete_value is fine only for the optional template/provider URL;
		// the mode itself must be forced off.
		if op.Action == "delete_value" && op.ValueName != "DnsOverHttpsTemplates" && op.ValueName != "ProviderURL" {
			t.Fatalf("disabled state must force values off, not just delete: %+v", op)
		}
		if op.ValueName == "DnsOverHttpsMode" && op.Value == "off" {
			chromeOff = true
		}
		if op.ValueName == "Enabled" && op.Value == "0" {
			firefoxZero = true
		}
	}
	if !chromeOff || !firefoxZero {
		t.Fatalf("expected Chrome mode=off + Firefox Enabled=0, got %+v", ops)
	}
}

func TestCommonBaselineCompilesFirstSoVendorOverrides(t *testing.T) {
	// Vendor selection listed first; the common baseline must still compile
	// first so the vendor operation wins when applied sequentially.
	ops, err := CompileBundle([]PolicySelection{
		{TemplateSlug: "google-chrome", PolicyName: "PasswordManagerEnabled", State: "disabled"},
		{TemplateSlug: "common-browser-baseline", PolicyName: "CommonPasswordManagerEnabled", State: "enabled"},
	}, nil, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// 4 common ops (first) + 1 vendor op (last).
	if len(ops) != 5 {
		t.Fatalf("expected 5 ops, got %d", len(ops))
	}
	last := ops[len(ops)-1]
	if last.SourceLabel != "admx:google-chrome/PasswordManagerEnabled" || last.Value != "0" {
		t.Fatalf("vendor override should be applied last, got %+v", last)
	}
}
