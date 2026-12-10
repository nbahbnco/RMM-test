package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/ad"
	"github.com/ivan/rmm/internal/server/bitlocker"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestPhase6ADDirectoryCorrelationBitLockerAndDrift(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	defer store.Close()

	org, err := store.CreateOrganization(ctx, "Phase6-AD-BL-"+uuid.NewString()[:6], "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID)
	}()

	tok, _ := store.CreateEnrollmentToken(ctx, org.ID, "p6-tok", 2, nil)
	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname: "WS-FIN-01", OS: "windows", Arch: "amd64", OSVersion: "Windows 11 Pro",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}

	// 1. Agent reports BitLocker encrypted on domain-joined endpoint (no AD escrow yet -> encrypted_missing_ad_key)
	blJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "bl scan", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &blJob)
	_ = store.SetAgentBitLockerJob(ctx, agentID, org.ID, "scan", blJob.ID)
	_, _, _, matched, err := store.CompleteAgentBitLockerJob(ctx, blJob.ID, true, &bitlocker.ScanOutput{
		ComputerName:            "WS-FIN-01",
		DomainJoined:            true,
		DomainName:              "corp.local",
		TPMPresent:              true,
		TPMReady:                true,
		ADBackupPolicyCompliant: true,
		Volumes: []bitlocker.VolumeInfo{
			{
				MountPoint: "C:", VolumeType: "OperatingSystem", VolumeStatus: "FullyEncrypted",
				ProtectionStatus: "On", EncryptionMethod: "XtsAes256", EncryptionPercentage: 100,
				KeyProtectors: []bitlocker.KeyProtectorInfo{{ID: "{111}", Type: "Tpm"}, {ID: "{222}", Type: "RecoveryPassword"}},
			},
		},
	}, "")
	if err != nil || !matched {
		t.Fatalf("CompleteAgentBitLockerJob failed: matched=%v err=%v", matched, err)
	}
	st, err := store.GetAgentBitLockerState(ctx, agentID)
	if err != nil || st.ComplianceState != "encrypted_missing_ad_key" {
		t.Fatalf("expected encrypted_missing_ad_key before AD escrow sync, got %+v err=%v", st, err)
	}

	// 2. Sync AD msFVE-RecoveryInformation metadata -> compliance transitions to encrypted_escrowed!
	adBLJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "ad bl sync", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &adBLJob)
	_ = store.SetADBitLockerSyncJob(ctx, org.ID, adBLJob.ID)
	_, matched, err = store.CompleteADBitLockerSyncJob(ctx, adBLJob.ID, true, &ad.ADBitLockerMetaOutput{
		DomainDN: "DC=corp,DC=local",
		Items: []ad.ADBitLockerMetaItem{
			{
				ObjectGUID:    "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
				ComputerName:  "WS-FIN-01",
				ComputerDN:    "CN=WS-FIN-01,OU=Workstations,DC=corp,DC=local",
				RecoveryKeyID: "{222}",
				VolumeGUID:    "11111111-2222-3333-4444-555555555555",
				CreatedAtAD:   "2026-11-29T20:00:00Z",
			},
		},
	}, "")
	if err != nil || !matched {
		t.Fatalf("CompleteADBitLockerSyncJob failed: matched=%v err=%v", matched, err)
	}
	st2, err := store.GetAgentBitLockerState(ctx, agentID)
	if err != nil || st2.ComplianceState != "encrypted_escrowed" || st2.ADEscrowCount != 1 {
		t.Fatalf("expected encrypted_escrowed with 1 key, got %+v err=%v", st2, err)
	}

	// 3. Sync AD Directory (2 computers: WS-FIN-01 enrolled + SRV-SQL-02 missing RMM agent; Tier-0 drift detection!)
	dirJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "ad sync", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &dirJob)
	_ = store.SetADDirectorySyncJob(ctx, org.ID, dirJob.ID)
	_, matched, err = store.CompleteADDirectorySyncJob(ctx, dirJob.ID, true, &ad.DirectorySyncOutput{
		DomainName: "corp.local",
		ForestName: "corp.local",
		DomainDN:   "DC=corp,DC=local",
		Users:      []ad.ADUserEntry{{SAMAccountName: "jdoe", Enabled: true, Stale90d: true}},
		Groups: []ad.ADGroupEntry{
			{Name: "Domain Admins", IsTier0: true, Members: []string{"Administrator", "rogue_admin"}},
		},
		OUs: []string{"OU=Workstations,DC=corp,DC=local"},
		Computers: []ad.ADComputerEntry{
			{Name: "WS-FIN-01", DistinguishedName: "CN=WS-FIN-01,OU=Workstations,DC=corp,DC=local", Enabled: true},
			{Name: "SRV-SQL-02", DistinguishedName: "CN=SRV-SQL-02,OU=Servers,DC=corp,DC=local", Enabled: true},
		},
		Health: ad.ADHealthSummary{PDCEmulator: "DC01.corp.local", SYSVOLShared: true, DFSRServiceRunning: true},
	}, "")
	if err != nil || !matched {
		t.Fatalf("CompleteADDirectorySyncJob failed: matched=%v err=%v", matched, err)
	}
	_ = store.SaveADPrivilegedBaseline(ctx, org.ID, map[string][]string{
		"Domain Admins": {"Administrator"},
	})

	snap, err := store.GetADDirectorySnapshot(ctx, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.MissingAgentCount != 1 || len(snap.Computers) != 2 || snap.BitLockerEscrowCnt != 1 {
		t.Fatalf("unexpected directory correlation: missing=%d comps=%d escrow=%d", snap.MissingAgentCount, len(snap.Computers), snap.BitLockerEscrowCnt)
	}
	if len(snap.PrivilegedDrift) != 1 || len(snap.PrivilegedDrift[0].UnexpectedMembers) != 1 || snap.PrivilegedDrift[0].UnexpectedMembers[0] != "rogue_admin" {
		t.Fatalf("expected Tier-0 drift detecting rogue_admin, got %+v", snap.PrivilegedDrift)
	}
}
