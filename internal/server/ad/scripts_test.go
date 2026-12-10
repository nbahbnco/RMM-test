package ad

import (
	"strings"
	"testing"
	"time"
)

func TestADPasswordAndSAMAndScriptSecurity(t *testing.T) {
	pw, err := GenerateComplexPassword(20)
	if err != nil {
		t.Fatalf("GenerateComplexPassword: %v", err)
	}
	if len(pw) != 20 {
		t.Fatalf("expected length 20, got %d", len(pw))
	}

	sam, err := GenerateSAMAccountName("rmm-jit-")
	if err != nil {
		t.Fatalf("GenerateSAMAccountName: %v", err)
	}
	if len(sam) > 20 || !strings.HasPrefix(sam, "rmm-jit-") {
		t.Fatalf("unexpected SAM account name: %q", sam)
	}

	if !IsTier0Groups([]string{"Remote Desktop Users", "Domain Admins"}) {
		t.Fatalf("expected Domain Admins to be flagged as Tier-0")
	}
	if IsTier0Groups([]string{"Remote Desktop Users", "Server Operators", "DNSAdmins"}) {
		t.Fatalf("expected Server Operators + DNSAdmins not to be flagged Tier-0")
	}

	// Valid script generation
	script, err := BuildProvisionJITUserScript(ProvisionSpec{
		SAMAccountName:    sam,
		UserPrincipalName: sam + "@corp.acme.local",
		DisplayName:       "RMM JIT (alice@acme.com)",
		Description:       "INC-1234: Configure DNS & Failover Cluster",
		DomainDN:          "DC=corp,DC=acme,DC=local",
		OUDN:              "OU=RMM-JIT-Users,DC=corp,DC=acme,DC=local",
		Groups:            []string{"Remote Desktop Users", "Server Operators", "DNSAdmins"},
		ExpiresAtUTC:      time.Now().UTC().Add(time.Hour),
		LogonWorkstations: []string{"srv-dns01.corp.acme.local", "SRV-APP02"},
	})
	if err != nil {
		t.Fatalf("BuildProvisionJITUserScript: %v", err)
	}
	if !strings.Contains(script, "$env:RMM_JIT_PASS") || !strings.Contains(script, "SRV-DNS01,SRV-APP02") {
		t.Fatalf("expected env var password and normalized NetBIOS workstations in script")
	}

	// Injection rejection tests
	if _, err := BuildProvisionJITUserScript(ProvisionSpec{
		SAMAccountName: "bad;whoami",
		Groups:         []string{"Server Operators"},
	}); err == nil {
		t.Fatalf("expected invalid SAM injection to fail")
	}
	if _, err := BuildProvisionJITUserScript(ProvisionSpec{
		SAMAccountName: sam,
		Groups:         []string{"Domain Admins'; Start-Process calc #"},
	}); err == nil {
		t.Fatalf("expected invalid group injection to fail")
	}
	if _, err := BuildProvisionJITUserScript(ProvisionSpec{
		SAMAccountName: sam,
		OUDN:           "OU=Bad$(calc),DC=local",
		Groups:         []string{"Server Operators"},
	}); err == nil {
		t.Fatalf("expected invalid OU DN injection to fail")
	}

	// Marked JSON parsing
	var out ProvisionOutput
	ok := ParseMarkedJSON("Creating account...\nRMM_JIT_RESULT_JSON={\"sam_account_name\":\"rmm-jit-123456\",\"distinguished_name\":\"CN=rmm-jit-123456,OU=RMM-JIT-Users,DC=corp,DC=local\",\"groups\":[\"Server Operators\"]}\nDone", "RMM_JIT_RESULT_JSON=", &out)
	if !ok || out.SAMAccountName != "rmm-jit-123456" || len(out.Groups) != 1 {
		t.Fatalf("ParseMarkedJSON failed: ok=%v out=%+v", ok, out)
	}
}
