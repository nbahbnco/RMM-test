package localusers

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
)

func TestLocalUserValidationAndScripts(t *testing.T) {
	if err := ValidateLocalUsername("rmm-laps-admin"); err != nil {
		t.Fatalf("expected valid username, got %v", err)
	}
	if err := ValidateLocalUsername("bad;whoami"); err == nil {
		t.Fatalf("expected injection username to fail validation")
	}
	if !IsProtectedLocalAccount("Administrator") || !IsProtectedLocalAccount("guest") {
		t.Fatalf("expected built-in accounts to be protected")
	}

	scan := BuildScanLocalUsersScript()
	if !strings.Contains(scan, ScanMarker) || !strings.Contains(scan, "S-1-5-32-544") {
		t.Fatalf("scan script missing expected marker or Administrators SID")
	}

	create, err := BuildCreateLocalUserScript(CreateUserSpec{
		Username:    "helpdesk1",
		FullName:    "Helpdesk Tech",
		Description: "Local support",
		Groups:      []string{"Remote Desktop Users"},
	})
	if err != nil {
		t.Fatalf("create script error: %v", err)
	}
	if !strings.Contains(create, "$env:RMM_LOCAL_PASS") {
		t.Fatalf("create script must consume ephemeral env var")
	}

	if _, err := BuildManageLocalUserScript(ManageUserSpec{Username: "Administrator", Action: "delete"}); err == nil {
		t.Fatalf("expected delete of Administrator to be rejected")
	}
	rmScript, err := BuildManageLocalUserScript(ManageUserSpec{Username: "helpdesk1", Action: "delete"})
	if err != nil || !strings.Contains(rmScript, "-(500|501|503|504)$") {
		t.Fatalf("expected SID safeguard in delete script, err=%v", err)
	}

	lapsScript, err := BuildRotateLocalLAPSScript(RotateLAPSSpec{ManagedUsername: "rmm-laps-admin", CreateIfMissing: true})
	if err != nil || !strings.Contains(lapsScript, "$env:RMM_LAPS_PASS") || !strings.Contains(lapsScript, LAPSMarker) {
		t.Fatalf("unexpected LAPS script: err=%v", err)
	}
}

func TestSealAndOpenLAPSSecret(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := DeriveLAPSKey(priv)
	pw, err := GeneratePassword(22)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := SealSecret(key, pw)
	if err != nil {
		t.Fatal(err)
	}
	if ct == pw || strings.Contains(ct, pw) {
		t.Fatalf("ciphertext must not expose plaintext")
	}
	pt, err := OpenSecret(key, ct)
	if err != nil {
		t.Fatal(err)
	}
	if pt != pw {
		t.Fatalf("round-trip mismatch: got %q want %q", pt, pw)
	}
}

func TestParseScanAndLAPSOutput(t *testing.T) {
	stdout := "info line\n" + ScanMarker + `{"computer_name":"PC1","domain_joined":false,"users":[{"username":"Admin","sid":"S-1-5-21-1-500","enabled":true,"is_builtin":true,"is_admin":true}],"groups":[{"name":"Administrators","sid":"S-1-5-32-544","members":["PC1\\Admin"]}]}` + "\n"
	parsed, ok := ParseScanOutput(stdout)
	if !ok || parsed.ComputerName != "PC1" || len(parsed.Users) != 1 || len(parsed.Groups) != 1 {
		t.Fatalf("failed to parse scan output: ok=%v parsed=%+v", ok, parsed)
	}

	lapsOut := LAPSMarker + `{"computer_name":"PC1","username":"rmm-laps-admin","sid":"S-1-5-21-1-1002","created":true,"admin_group":"Administrators","rotated_at_utc":"2026-11-29T20:00:00Z"}`
	lp, ok := ParseLAPSOutput(lapsOut)
	if !ok || lp.Username != "rmm-laps-admin" || !lp.Created {
		t.Fatalf("failed to parse LAPS output: ok=%v lp=%+v", ok, lp)
	}
}
