package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestAssetInventoryMonitoringAndAlerts(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL monitoring test (DB unreachable): %v", err)
	}
	defer store.Close()

	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "monitor-test-token", 5, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}

	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname:  "TEST-MON-WIN11",
		OS:        "windows",
		Arch:      "amd64",
		OSVersion: "Windows 11 Pro 24H2",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register test agent: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, agentID)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM enrollment_tokens WHERE id = $1`, tok.ID)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM tenant_ad_configs WHERE org_id = $1 AND domain_name = 'corp.example.local'`, org.ID)
	}()

	// 1. Upsert full asset inventory report
	rep := protocol.InventoryReportPayload{
		CollectedAt: time.Now().UTC(),
		Hardware: protocol.HardwareInfo{
			Manufacturer:      "Dell Inc.",
			Model:             "OptiPlex 7010",
			SerialNumber:      "SN-TEST-9988",
			BIOSVersion:       "1.18.0",
			CPUName:           "Intel Core i7-13700",
			CPUCores:          16,
			CPULogical:        24,
			TotalRAMMB:        32768,
			IPAddresses:       []string{"192.168.100.55"},
			MACAddresses:      []string{"aa:bb:cc:dd:ee:ff"},
			DomainOrWorkgroup: "corp.example.local",
			DomainJoined:      true,
			EntraJoined:       true,
			OSName:            "Microsoft Windows 11 Pro",
			OSBuild:           "10.0.26100",
		},
		Disks: []protocol.DiskInventory{
			{DeviceID: "C:", VolumeName: "OS", FileSystem: "NTFS", TotalGB: 500, FreeGB: 40, UsedPercent: 92, FreePercent: 8, BitLockerStatus: "FullyEncrypted", BitLockerProtection: "On"},
		},
		Security: protocol.SecurityPosture{
			DefenderEnabled:    true,
			RealTimeProtection: true,
			AntivirusProduct:   "Microsoft Defender Antivirus",
			AntivirusUpdated:   true,
			FirewallDomain:     true,
			FirewallPrivate:    true,
			FirewallPublic:     true,
			TPMReady:           true,
			SecureBoot:         true,
			BitLockerOSStatus:  "FullyEncrypted (On)",
			UACEnabled:         true,
			LocalAdmins:        []string{`TEST-MON-WIN11\Administrator`, `CORP\Domain Admins`},
		},
		Software: []protocol.InstalledSoftware{
			{Name: "7-Zip 24.09 (x64)", Version: "24.09", Publisher: "Igor Pavlov", Architecture: "x64"},
		},
		Services: []protocol.ServiceInfo{
			{Name: "Spooler", DisplayName: "Print Spooler", Status: "stopped", StartType: "automatic"},
		},
	}
	if err := store.UpsertAgentInventory(ctx, agentID, rep); err != nil {
		t.Fatalf("UpsertAgentInventory: %v", err)
	}

	got, err := store.GetAgentInventory(ctx, agentID)
	if err != nil {
		t.Fatalf("GetAgentInventory: %v", err)
	}
	if !got.HasInventory || got.SerialNumber != "SN-TEST-9988" || !got.BitLockerEnc || !got.DefenderEnabled || got.SoftwareCount != 1 || got.LowestDiskFreePct != 8 {
		t.Fatalf("unexpected inventory detail: %+v", got)
	}

	// 2. Create a monitor rule with auto-remediation and test cooldown + auto-resolve
	rule, err := store.CreateMonitorRule(ctx, MonitorRule{
		Name:              "Test Spooler Stopped",
		Description:       "Restart Print Spooler if stopped",
		Enabled:           true,
		MetricType:        "service_stopped",
		Operator:          "contains",
		TargetMatch:       "Spooler",
		Severity:          "critical",
		CooldownSeconds:   600,
		RemediationType:   "restart_service",
		RemediationTarget: "Spooler",
	})
	if err != nil {
		t.Fatalf("CreateMonitorRule: %v", err)
	}
	defer func() { _ = store.DeleteMonitorRule(context.Background(), rule.ID) }()

	alert, shouldRem, err := store.OpenOrUpdateAlert(ctx, agentID, org.ID, *rule, "Spooler", "Print Spooler is stopped", map[string]string{"svc": "Spooler"})
	if err != nil {
		t.Fatalf("OpenOrUpdateAlert first: %v", err)
	}
	if alert.Status != "open" || !shouldRem {
		t.Fatalf("expected open alert with shouldRem=true, got status=%s shouldRem=%v", alert.Status, shouldRem)
	}

	if err := store.MarkAlertRemediationDispatched(ctx, alert.ID, ""); err != nil {
		t.Fatalf("MarkAlertRemediationDispatched: %v", err)
	}

	// Second breach within cooldown should NOT re-trigger remediation
	_, shouldRem2, err := store.OpenOrUpdateAlert(ctx, agentID, org.ID, *rule, "Spooler", "Print Spooler still stopped", nil)
	if err != nil {
		t.Fatalf("OpenOrUpdateAlert second: %v", err)
	}
	if shouldRem2 {
		t.Fatalf("expected cooldown to suppress duplicate remediation")
	}

	// Acknowledge then Auto-Resolve when healthy
	acked, err := store.AcknowledgeAlert(ctx, alert.ID)
	if err != nil || acked.Status != "acknowledged" {
		t.Fatalf("AcknowledgeAlert failed: err=%v status=%v", err, acked)
	}

	resolvedCount, err := store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
	if err != nil || resolvedCount != 1 {
		t.Fatalf("expected 1 auto-resolved alert, got count=%d err=%v", resolvedCount, err)
	}

	finalAlert, err := store.GetMonitorAlert(ctx, alert.ID)
	if err != nil || finalAlert.Status != "resolved" || finalAlert.ResolvedAt == nil {
		t.Fatalf("expected resolved alert with timestamp, got %+v err=%v", finalAlert, err)
	}
}
