package bitlocker

import (
	"strings"
	"testing"
)

func TestBitLockerScriptsAndParsing(t *testing.T) {
	mp, err := NormalizeMountPoint("c")
	if err != nil || mp != "C:" {
		t.Fatalf("expected C:, got %q err=%v", mp, err)
	}
	if _, err := NormalizeMountPoint("C:;whoami"); err == nil {
		t.Fatalf("expected injection mount point to fail")
	}

	scan := BuildScanBitLockerScript()
	if !strings.Contains(scan, ScanMarker) || !strings.Contains(scan, "Get-BitLockerVolume") {
		t.Fatalf("unexpected scan script")
	}

	setup, err := BuildSetupBitLockerScript(SetupSpec{
		MountPoint:         "C:",
		ApplyFVEADPolicy:   true,
		EncryptionMethod:   "XtsAes256",
		RequireADBackup:    true,
		BackupToADIfJoined: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(setup, "Backup-BitLockerKeyProtector") || !strings.Contains(setup, "OSRequireActiveDirectoryBackup") {
		t.Fatalf("setup script missing AD backup calls")
	}

	bkp, err := BuildBackupBitLockerToADScript("C:")
	if err != nil || !strings.Contains(bkp, "Backup-BitLockerKeyProtector") {
		t.Fatalf("backup script error: %v", err)
	}

	rot, err := BuildRotateRecoveryKeyScript("C:", true)
	if err != nil || !strings.Contains(rot, "Remove-BitLockerKeyProtector") {
		t.Fatalf("rotate script error: %v", err)
	}

	sample := ScanMarker + `{"computer_name":"PC1","domain_joined":true,"domain_name":"corp.local","tpm_present":true,"tpm_ready":true,"ad_backup_policy_compliant":true,"volumes":[{"mount_point":"C:","volume_status":"FullyEncrypted","protection_status":"On","encryption_method":"XtsAes256","encryption_percentage":100,"key_protectors":[{"id":"{AAA}","type":"Tpm"},{"id":"{BBB}","type":"RecoveryPassword"}]}]}`
	parsed, ok := ParseScanOutput(sample)
	if !ok || !parsed.TPMReady || !parsed.ADBackupPolicyCompliant || len(parsed.Volumes) != 1 || len(parsed.Volumes[0].KeyProtectors) != 2 {
		t.Fatalf("failed to parse scan output: ok=%v parsed=%+v", ok, parsed)
	}
}
