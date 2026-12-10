package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestPhase5BTenantADAndJITSessions(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL Phase 5B test (DB unreachable): %v", err)
	}
	defer store.Close()

	// Create isolated test organization
	org, err := store.CreateOrganization(ctx, "AD-Test-Tenant-"+uuid.NewString()[:6], "", "test", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID)
	}()

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "ad-dc-tok", 2, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}
	dcID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, dcID, protocol.EnrollRequest{
		Hostname: "DC01-ACME", OS: "windows", Arch: "amd64", OSVersion: "Windows Server 2022",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register DC agent: %v", err)
	}

	// 1. Report DC inventory -> auto-detects Tenant Active Directory!
	if err := store.UpsertAgentInventory(ctx, dcID, protocol.InventoryReportPayload{
		CollectedAt: time.Now().UTC(),
		Hardware: protocol.HardwareInfo{
			DomainOrWorkgroup:  "corp.acme.local",
			DomainJoined:       true,
			DomainRole:         "primary_dc",
			IsDomainController: true,
			ADForestName:       "corp.acme.local",
			ADDomainDN:         "DC=corp,DC=acme,DC=local",
			ADSiteName:         "Default-First-Site-Name",
		},
	}); err != nil {
		t.Fatalf("UpsertAgentInventory: %v", err)
	}

	cfg, err := store.GetTenantADConfig(ctx, org.ID)
	if err != nil {
		t.Fatalf("GetTenantADConfig: %v", err)
	}
	if cfg.ADStatus != "detected" || cfg.ConnectorAgentID != dcID || cfg.DomainDN != "DC=corp,DC=acme,DC=local" {
		t.Fatalf("expected auto-detected DC config, got %+v", cfg)
	}
	if len(cfg.Candidates) != 1 || !cfg.Candidates[0].IsDomainController {
		t.Fatalf("expected 1 DC candidate, got %+v", cfg.Candidates)
	}

	// 2. Complete AD Discovery Job
	discJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: dcID, Kind: "script", Summary: "AD Discovery", Payload: []byte(`{}`)}
	if err := store.CreateJob(ctx, &discJob); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := store.SetADDiscoveryJob(ctx, org.ID, dcID, discJob.ID); err != nil {
		t.Fatalf("SetADDiscoveryJob: %v", err)
	}
	gotOrg, matched, err := store.CompleteADDiscoveryJob(ctx, discJob.ID, true, "corp.acme.local", "corp.acme.local", "DC=corp,DC=acme,DC=local", "HQ", []string{"DC01-ACME.corp.acme.local"}, []string{"OU=Servers,DC=corp,DC=acme,DC=local"}, []string{"Domain Admins", "Server Operators", "Remote Desktop Users"}, "")
	if err != nil || !matched || gotOrg != org.ID {
		t.Fatalf("CompleteADDiscoveryJob: org=%s matched=%v err=%v", gotOrg, matched, err)
	}
	cfg2, _ := store.GetTenantADConfig(ctx, org.ID)
	if cfg2.ADStatus != "connected" || len(cfg2.DiscoveredGroups) != 3 {
		t.Fatalf("expected connected AD with 3 groups, got %+v", cfg2)
	}

	// 3. Create JIT AD session -> Provision complete -> Expired detection -> Revoke complete
	provJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: dcID, Kind: "script", Summary: "JIT Provision", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &provJob)
	sess, err := store.CreateJITADSession(ctx, &JITADSession{
		OrgID:             org.ID,
		ConnectorAgentID:  dcID,
		RequesterActor:    "alice@msp.local",
		Reason:            "INC-42: DNS & RDP role update",
		SAMAccountName:    "rmm-jit-test1",
		UserPrincipalName: "rmm-jit-test1@corp.acme.local",
		DomainName:        "corp.acme.local",
		OUDN:              "OU=RMM-JIT-Users,DC=corp,DC=acme,DC=local",
		RolePreset:        "server_admin_rdp_rpc",
		Groups:            []string{"Remote Desktop Users", "Server Operators"},
		ExpiryAction:      "delete",
		Status:            "provisioning",
		TTLMinutes:        60,
		ExpiresAt:         time.Now().UTC().Add(-1 * time.Minute), // already expired for reconciler test
		ProvisionJobID:    provJob.ID,
	})
	if err != nil {
		t.Fatalf("CreateJITADSession: %v", err)
	}
	activeSess, matched, err := store.CompleteJITADProvisionJob(ctx, provJob.ID, true, "CN=rmm-jit-test1,OU=RMM-JIT-Users,DC=corp,DC=acme,DC=local", "guid-123", "S-1-5-21-1", "", "")
	if err != nil || !matched || activeSess.Status != "active" {
		t.Fatalf("CompleteJITADProvisionJob: sess=%+v matched=%v err=%v", activeSess, matched, err)
	}

	expired, err := store.ListExpiredActiveJITADSessions(ctx)
	if err != nil || len(expired) == 0 {
		t.Fatalf("expected expired active JIT session to be detected, got %d err=%v", len(expired), err)
	}

	revJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: dcID, Kind: "script", Summary: "JIT Revoke", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &revJob)
	if _, err := store.MarkJITADSessionRevoking(ctx, sess.ID, "system:ttl_expired", revJob.ID); err != nil {
		t.Fatalf("MarkJITADSessionRevoking: %v", err)
	}
	doneSess, matched, err := store.CompleteJITADRevokeJob(ctx, revJob.ID, true, "")
	if err != nil || !matched || doneSess.Status != "expired" {
		t.Fatalf("CompleteJITADRevokeJob: sess=%+v matched=%v err=%v", doneSess, matched, err)
	}
}
