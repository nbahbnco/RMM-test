package db

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestWindowsUpdateMonitoringAndStatefulDeployment(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL Windows Update test (DB unreachable): %v", err)
	}
	defer store.Close()

	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "winupdate-test-token", 5, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}

	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname:  "TEST-WU-WIN11",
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
	}()

	// 1. Initial unscanned state.
	initial, err := store.GetAgentUpdateState(ctx, agentID)
	if err != nil {
		t.Fatalf("GetAgentUpdateState initial: %v", err)
	}
	if initial.HasScanned || initial.ComplianceStatus != "unscanned" {
		t.Fatalf("expected initial unscanned state, got %+v", initial)
	}

	// 2. Upsert WUA scan report with pending security update -> security_pending.
	now := time.Now().UTC().Truncate(time.Second)
	histTime := now.Add(-24 * time.Hour)
	err = store.UpsertAgentUpdateReport(ctx, agentID, protocol.WinUpdateReportPayload{
		ScannedAt:       now,
		WUServiceStatus: "Running",
		AUOptions:       "NotifyBeforeDownload (2)",
		RebootPending:   false,
		PendingCount:    2,
		SecurityCount:   1,
		CriticalCount:   0,
		DriverCount:     1,
		PendingUpdates: []protocol.WinUpdateItem{
			{
				UpdateID:     "11111111-2222-3333-4444-555555555555",
				Title:        "2026-11 Cumulative Security Update for Windows 11 (KB5099999)",
				KBIDs:        []string{"KB5099999"},
				Categories:   []string{"Security Updates"},
				MsrcSeverity: "Important",
			},
			{
				UpdateID:   "66666666-7777-8888-9999-000000000000",
				Title:      "Intel - Net - 22.100.0.1",
				Categories: []string{"Drivers"},
				IsDriver:   true,
			},
		},
		RecentHistory: []protocol.WinUpdateHistoryItem{
			{
				Title:       "Security Intelligence Update for Microsoft Defender Antivirus - KB2267602",
				KBID:        "KB2267602",
				Operation:   "Installation",
				ResultCode:  "Succeeded",
				InstalledAt: &histTime,
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertAgentUpdateReport (security_pending): %v", err)
	}

	st, err := store.GetAgentUpdateState(ctx, agentID)
	if err != nil {
		t.Fatalf("GetAgentUpdateState after scan: %v", err)
	}
	if !st.HasScanned || st.ComplianceStatus != "security_pending" || len(st.PendingUpdates) != 2 || len(st.RecentHistory) != 1 {
		t.Fatalf("unexpected scanned state: %+v", st)
	}

	// Verify fleet summary includes our Windows endpoint.
	fleet, err := store.ListWindowsUpdateFleetSummary(ctx)
	if err != nil {
		t.Fatalf("ListWindowsUpdateFleetSummary: %v", err)
	}
	foundInFleet := false
	for _, item := range fleet {
		if item.AgentID == agentID && item.ComplianceStatus == "security_pending" {
			foundInFleet = true
			break
		}
	}
	if !foundInFleet {
		t.Fatalf("expected agent %s in ListWindowsUpdateFleetSummary with security_pending", agentID)
	}

	// 3. Upsert post-install report with 0 pending updates + reboot_pending -> reboot_required -> compliant.
	err = store.UpsertAgentUpdateReport(ctx, agentID, protocol.WinUpdateReportPayload{
		ScannedAt:       now.Add(5 * time.Minute),
		WUServiceStatus: "Running",
		RebootPending:   true,
		PendingReasons:  []string{"WUA.RebootRequired", "CBS.RebootPending"},
		PendingCount:    0,
		SecurityCount:   0,
		CriticalCount:   0,
	})
	if err != nil {
		t.Fatalf("UpsertAgentUpdateReport (reboot_required): %v", err)
	}
	stReboot, err := store.GetAgentUpdateState(ctx, agentID)
	if err != nil || stReboot.ComplianceStatus != "reboot_required" || !stReboot.RebootPending {
		t.Fatalf("expected reboot_required state, got %+v (err=%v)", stReboot, err)
	}

	err = store.UpsertAgentUpdateReport(ctx, agentID, protocol.WinUpdateReportPayload{
		ScannedAt:       now.Add(10 * time.Minute),
		WUServiceStatus: "Running",
		RebootPending:   false,
		PendingCount:    0,
	})
	if err != nil {
		t.Fatalf("UpsertAgentUpdateReport (compliant): %v", err)
	}
	stComp, err := store.GetAgentUpdateState(ctx, agentID)
	if err != nil || stComp.ComplianceStatus != "compliant" {
		t.Fatalf("expected compliant state, got %+v (err=%v)", stComp, err)
	}

	// 4. Stateful Windows Update Deployment 3-attempt bounded state machine.
	dep, err := store.CreateWinUpdateDeployment(ctx, org.ID, agentID, "Approve KB5099999", protocol.WinUpdateJobPayload{
		Action:     "install",
		KBIDs:      []string{"KB5099999"},
		AutoReboot: false,
	}, 3)
	if err != nil {
		t.Fatalf("CreateWinUpdateDeployment: %v", err)
	}
	if dep.Status != WUStatusPending || dep.Attempts != 0 || dep.MaxAttempts != 3 {
		t.Fatalf("unexpected initial WU deployment: %+v", dep)
	}

	for wantAttempt := 1; wantAttempt <= 3; wantAttempt++ {
		if err := store.ClearWinUpdateRetryWaitForAgent(ctx, agentID); err != nil {
			t.Fatalf("ClearWinUpdateRetryWaitForAgent: %v", err)
		}
		elig, err := store.NextEligibleWinUpdateDeploymentForAgent(ctx, agentID)
		if err != nil || elig == nil || elig.ID != dep.ID {
			t.Fatalf("attempt %d: expected eligible WU deployment %s, got %+v (err=%v)", wantAttempt, dep.ID, elig, err)
		}

		j := Job{
			ID:      uuid.NewString(),
			OrgID:   org.ID,
			AgentID: agentID,
			Kind:    string(protocol.JobKindWinUpdate),
			Summary: "Windows Update attempt",
			Payload: json.RawMessage(`{"action":"install"}`),
		}
		started, err := store.StartWinUpdateAttemptTx(ctx, dep.ID, wantAttempt-1, &j)
		if err != nil || !started {
			t.Fatalf("attempt %d: StartWinUpdateAttemptTx started=%v err=%v", wantAttempt, started, err)
		}

		updated, err := store.RecordWinUpdateAttemptResult(ctx, j.ID, protocol.JobResultPayload{
			JobID:        j.ID,
			Status:       "failed",
			ExitCode:     1,
			FailedCount:  1,
			ErrorMessage: "WUA installer returned ResultCode=4 (Failed)",
		})
		if err != nil || updated == nil {
			t.Fatalf("attempt %d: RecordWinUpdateAttemptResult err=%v", wantAttempt, err)
		}
		if updated.Attempts != wantAttempt {
			t.Fatalf("attempt %d: expected attempts=%d, got %d", wantAttempt, wantAttempt, updated.Attempts)
		}
		if wantAttempt < 3 && updated.Status != WUStatusPending {
			t.Fatalf("attempt %d: expected status=pending, got %s", wantAttempt, updated.Status)
		}
		if wantAttempt == 3 && updated.Status != WUStatusFailed {
			t.Fatalf("attempt 3: expected status=failed, got %s", updated.Status)
		}
	}

	// 5. Ensure 4th reconnect does NOT dispatch after reaching 3/3 failed.
	_ = store.ClearWinUpdateRetryWaitForAgent(ctx, agentID)
	none, err := store.NextEligibleWinUpdateDeploymentForAgent(ctx, agentID)
	if err != nil || none != nil {
		t.Fatalf("expected nil eligible WU deployment after 3 failed attempts, got %+v (err=%v)", none, err)
	}

	// 6. Manual retry resets attempts to 0/3 and completes cleanly -> completed (1/3).
	reset, err := store.ResetWinUpdateDeploymentForRetry(ctx, dep.ID)
	if err != nil || reset.Status != WUStatusPending || reset.Attempts != 0 {
		t.Fatalf("ResetWinUpdateDeploymentForRetry: got %+v (err=%v)", reset, err)
	}

	jOK := Job{
		ID:      uuid.NewString(),
		OrgID:   org.ID,
		AgentID: agentID,
		Kind:    string(protocol.JobKindWinUpdate),
		Summary: "Windows Update success attempt",
		Payload: json.RawMessage(`{"action":"install"}`),
	}
	if started, err := store.StartWinUpdateAttemptTx(ctx, dep.ID, 0, &jOK); err != nil || !started {
		t.Fatalf("StartWinUpdateAttemptTx after reset: started=%v err=%v", started, err)
	}
	done, err := store.RecordWinUpdateAttemptResult(ctx, jOK.ID, protocol.JobResultPayload{
		JobID:          jOK.ID,
		Status:         "succeeded",
		ExitCode:       0,
		InstalledCount: 1,
		RebootRequired: true,
	})
	if err != nil || done == nil {
		t.Fatalf("RecordWinUpdateAttemptResult success: %v", err)
	}
	if done.Status != WUStatusCompleted || done.Attempts != 1 || done.InstalledCount != 1 || !done.RebootRequired || done.CompletedAt == nil {
		t.Fatalf("expected completed WU deployment (1/3, installed=1, reboot_required=true), got %+v", done)
	}
}
