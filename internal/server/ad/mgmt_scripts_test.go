package ad

import (
	"strings"
	"testing"
)

func TestPhase6ADManagementAndBitLockerScripts(t *testing.T) {
	syncScript := BuildSyncDirectoryScript()
	if !strings.Contains(syncScript, DirSyncMarker) || !strings.Contains(syncScript, "DirectorySearcher") {
		t.Fatalf("directory sync script missing marker or ADSI fallback")
	}

	metaScript := BuildSyncADBitLockerMetadataScript("DC=corp,DC=local")
	if !strings.Contains(metaScript, BitLockerMetaMarker) || strings.Contains(metaScript, "msFVE-RecoveryPassword") {
		t.Fatalf("BitLocker metadata sync script must NOT fetch plaintext msFVE-RecoveryPassword")
	}

	fetchScript, err := BuildFetchADBitLockerKeyScript("CN=PC01,OU=Workstations,DC=corp,DC=local", "", "{11111111-2222-3333-4444-555555555555}")
	if err != nil || !strings.Contains(fetchScript, BitLockerSecretMarker) || !strings.Contains(fetchScript, "msFVE-RecoveryPassword") {
		t.Fatalf("unexpected BitLocker fetch script: err=%v", err)
	}

	if _, err := BuildCreateADUserScript(CreateADUserSpec{SAMAccountName: "bad;whoami"}); err == nil {
		t.Fatalf("expected invalid SAM to fail")
	}
	createU, err := BuildCreateADUserScript(CreateADUserSpec{
		SAMAccountName: "jdoe",
		DisplayName:    "Jane Doe",
		OUDN:           "OU=Users,DC=corp,DC=local",
		Groups:         []string{"Finance"},
	})
	if err != nil || !strings.Contains(createU, "$env:RMM_AD_PASS") {
		t.Fatalf("create AD user script failed: err=%v", err)
	}

	offboard, err := BuildManageADUserScript(ManageADUserSpec{
		SAMAccountName: "jdoe",
		Action:         "offboard",
		TargetOUDN:     "OU=Disabled,DC=corp,DC=local",
	})
	if err != nil || !strings.Contains(offboard, "Remove-ADGroupMember") || !strings.Contains(offboard, "Move-ADObject") {
		t.Fatalf("offboard script unexpected: err=%v", err)
	}

	restore, err := BuildRestoreADObjectScript("11111111-2222-3333-4444-555555555555")
	if err != nil || !strings.Contains(restore, "Restore-ADObject") {
		t.Fatalf("restore script unexpected: err=%v", err)
	}

	gpoBkp, err := BuildBackupGPOScript("11111111-2222-3333-4444-555555555555", "http://127.0.0.1:18333/rmm-artifacts/gpo.zip?sig=1")
	if err != nil || !strings.Contains(gpoBkp, GPOBackupMarker) || !strings.Contains(gpoBkp, "Backup-GPO") {
		t.Fatalf("GPO backup script unexpected: err=%v", err)
	}
}
