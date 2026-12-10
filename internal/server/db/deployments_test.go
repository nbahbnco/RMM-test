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

func TestStatefulDeploymentStateMachine(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL state-machine test (DB unreachable): %v", err)
	}
	defer store.Close()

	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "stateful-test-token", 5, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}

	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname:  "TEST-STATEFUL-WIN",
		OS:        "windows",
		Arch:      "amd64",
		OSVersion: "Windows 11 Pro",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register test agent: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, agentID)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM enrollment_tokens WHERE id = $1`, tok.ID)
	}()

	pkg := Package{
		ID:             uuid.NewString(),
		OrgID:          org.ID,
		Name:           "Stateful Unit Test App",
		Version:        "1.0.0",
		InstallerType:  "msi",
		S3Key:          "packages/test/app.msi",
		Filename:       "app.msi",
		SHA256:         "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		TimeoutSeconds: 300,
	}
	if err := store.CreatePackage(ctx, &pkg); err != nil {
		t.Fatalf("CreatePackage: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM packages WHERE id = $1`, pkg.ID)
	}()

	// 1. Mark endpoint for deployment while offline -> pending (0/3).
	dep, err := store.UpsertAgentDeployment(ctx, org.ID, agentID, pkg.ID, map[string]string{"KEY": "VAL"}, false, 3)
	if err != nil {
		t.Fatalf("UpsertAgentDeployment: %v", err)
	}
	if dep.Status != DeploymentStatusPending || dep.Attempts != 0 || dep.MaxAttempts != 3 || dep.TargetVersion != "1.0.0" {
		t.Fatalf("unexpected initial deployment state: %+v", dep)
	}

	// 2. Exhaust 3 failed attempts across reconnects -> pending (1/3) -> pending (2/3) -> failed (3/3).
	for wantAttempt := 1; wantAttempt <= 3; wantAttempt++ {
		if err := store.ClearRetryWaitForAgent(ctx, agentID); err != nil {
			t.Fatalf("ClearRetryWaitForAgent: %v", err)
		}
		elig, err := store.NextEligibleDeploymentForAgent(ctx, agentID)
		if err != nil || elig == nil || elig.ID != dep.ID {
			t.Fatalf("attempt %d: expected eligible deployment %s, got %+v (err=%v)", wantAttempt, dep.ID, elig, err)
		}

		j := Job{
			ID:      uuid.NewString(),
			OrgID:   org.ID,
			AgentID: agentID,
			Kind:    string(protocol.JobKindAppDeploy),
			Summary: "Test attempt",
			Payload: json.RawMessage(`{}`),
		}
		started, err := store.StartDeploymentAttemptTx(ctx, dep.ID, wantAttempt-1, &j)
		if err != nil || !started {
			t.Fatalf("attempt %d: StartDeploymentAttemptTx started=%v err=%v", wantAttempt, started, err)
		}

		updated, err := store.RecordDeploymentAttemptResult(ctx, j.ID, protocol.JobResultPayload{
			JobID:        j.ID,
			Status:       "failed",
			ExitCode:     1603,
			ErrorMessage: "msiexec failed with exit code 1603",
		})
		if err != nil || updated == nil {
			t.Fatalf("attempt %d: RecordDeploymentAttemptResult err=%v", wantAttempt, err)
		}
		if updated.Attempts != wantAttempt {
			t.Fatalf("attempt %d: expected attempts=%d, got %d", wantAttempt, wantAttempt, updated.Attempts)
		}
		if wantAttempt < 3 && updated.Status != DeploymentStatusPending {
			t.Fatalf("attempt %d: expected status=pending, got %s", wantAttempt, updated.Status)
		}
		if wantAttempt == 3 && updated.Status != DeploymentStatusFailed {
			t.Fatalf("attempt 3: expected status=failed, got %s", updated.Status)
		}
	}

	// 3. Verify 4th connection does NOT select the failed deployment.
	_ = store.ClearRetryWaitForAgent(ctx, agentID)
	afterFail, err := store.NextEligibleDeploymentForAgent(ctx, agentID)
	if err != nil {
		t.Fatalf("NextEligibleDeploymentForAgent after failure: %v", err)
	}
	if afterFail != nil {
		t.Fatalf("expected nil eligible deployment after 3 failed attempts, got %+v", afterFail)
	}

	// 4. Explicit /retry resets to pending (0/3) and succeeds -> installed (1/3).
	reset, err := store.ResetAgentDeploymentForRetry(ctx, dep.ID, true)
	if err != nil {
		t.Fatalf("ResetAgentDeploymentForRetry: %v", err)
	}
	if reset.Status != DeploymentStatusPending || reset.Attempts != 0 || !reset.ForceInstall {
		t.Fatalf("unexpected reset state: %+v", reset)
	}

	jOK := Job{
		ID:      uuid.NewString(),
		OrgID:   org.ID,
		AgentID: agentID,
		Kind:    string(protocol.JobKindAppDeploy),
		Summary: "Success attempt",
		Payload: json.RawMessage(`{}`),
	}
	if started, err := store.StartDeploymentAttemptTx(ctx, dep.ID, 0, &jOK); err != nil || !started {
		t.Fatalf("StartDeploymentAttemptTx after reset: started=%v err=%v", started, err)
	}
	installed, err := store.RecordDeploymentAttemptResult(ctx, jOK.ID, protocol.JobResultPayload{
		JobID:    jOK.ID,
		Status:   "succeeded",
		ExitCode: 0,
	})
	if err != nil || installed == nil {
		t.Fatalf("RecordDeploymentAttemptResult success: %v", err)
	}
	if installed.Status != DeploymentStatusInstalled || installed.Attempts != 1 || installed.InstalledAt == nil || installed.InstalledVersion != "1.0.0" {
		t.Fatalf("expected installed state (1/3) at v1.0.0, got %+v", installed)
	}
}

func TestPackagePinningAndUpgradeDeployments(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL upgrade test (DB unreachable): %v", err)
	}
	defer store.Close()

	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}
	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "upgrade-test-token", 5, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}
	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname:  "TEST-UPGRADE-WIN",
		OS:        "windows",
		Arch:      "amd64",
		OSVersion: "Windows 11 Pro",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register test agent: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, agentID)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM enrollment_tokens WHERE id = $1`, tok.ID)
	}()

	now := time.Now().UTC()
	pkg := Package{
		ID:                    uuid.NewString(),
		OrgID:                 org.ID,
		TemplateSlug:          "7zip",
		Name:                  "7-Zip",
		Version:               "24.09",
		VersionMode:           "pinned",
		PinnedVersion:         "24.09",
		SourceURL:             "https://www.7-zip.org/a/7z2409-x64.msi",
		UpstreamLatestVersion: "24.09",
		UpstreamCheckedAt:     &now,
		InstallerType:         "msi",
		S3Key:                 "packages/test/24.09/7z2409-x64.msi",
		Filename:              "7z2409-x64.msi",
		SHA256:                "1111111111111111111111111111111111111111111111111111111111111111",
		TimeoutSeconds:        300,
	}
	if err := store.CreatePackage(ctx, &pkg); err != nil {
		t.Fatalf("CreatePackage: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM packages WHERE id = $1`, pkg.ID)
	}()
	if pkg.UpdateAvailable {
		t.Fatal("expected UpdateAvailable=false when upstream equals version")
	}

	// Deploy pinned 24.09 with custom per-endpoint params and mark installed
	dep, err := store.UpsertAgentDeployment(ctx, org.ID, agentID, pkg.ID, map[string]string{"INSTALLDIR": `C:\Tools\7Zip`}, false, 3)
	if err != nil {
		t.Fatalf("UpsertAgentDeployment: %v", err)
	}
	j1 := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: string(protocol.JobKindAppDeploy), Summary: "Install 24.09", Payload: json.RawMessage(`{}`)}
	if started, err := store.StartDeploymentAttemptTx(ctx, dep.ID, 0, &j1); err != nil || !started {
		t.Fatalf("StartDeploymentAttemptTx v24.09: %v", err)
	}
	if dep, err = store.RecordDeploymentAttemptResult(ctx, j1.ID, protocol.JobResultPayload{JobID: j1.ID, Status: "succeeded", ExitCode: 0}); err != nil {
		t.Fatalf("RecordDeploymentAttemptResult v24.09: %v", err)
	}
	if dep.InstalledVersion != "24.09" || dep.TargetVersion != "24.09" {
		t.Fatalf("expected installed/target 24.09, got %+v", dep)
	}

	// Upstream check finds 26.06 -> UpdateAvailable becomes true!
	checkedPkg, err := store.UpdatePackageUpstreamStatus(ctx, pkg.ID, "26.06")
	if err != nil {
		t.Fatalf("UpdatePackageUpstreamStatus: %v", err)
	}
	if !checkedPkg.UpdateAvailable || checkedPkg.UpstreamLatestVersion != "26.06" {
		t.Fatalf("expected UpdateAvailable=true with upstream 26.06, got %+v", checkedPkg)
	}

	// Upgrade package to upstream latest 26.06 and roll out upgrade to existing endpoints
	checkedPkg.Version = "26.06"
	checkedPkg.VersionMode = "latest"
	checkedPkg.PinnedVersion = ""
	checkedPkg.S3Key = "packages/test/26.06/7z2606-x64.msi"
	checkedPkg.Filename = "7z2606-x64.msi"
	checkedPkg.SHA256 = "2222222222222222222222222222222222222222222222222222222222222222"
	upgradedPkg, err := store.UpdatePackageRelease(ctx, checkedPkg)
	if err != nil {
		t.Fatalf("UpdatePackageRelease: %v", err)
	}
	if upgradedPkg.UpdateAvailable || upgradedPkg.VersionMode != "latest" || upgradedPkg.Version != "26.06" {
		t.Fatalf("unexpected upgraded package state: %+v", upgradedPkg)
	}

	queued, err := store.QueuePackageUpgradeDeployments(ctx, upgradedPkg, true, nil, false, 3)
	if err != nil || len(queued) != 1 {
		t.Fatalf("QueuePackageUpgradeDeployments: queued=%+v err=%v", queued, err)
	}
	q := queued[0]
	if q.Status != DeploymentStatusPending || q.Attempts != 0 || q.InstalledVersion != "24.09" || q.TargetVersion != "26.06" {
		t.Fatalf("expected pending upgrade 24.09 -> 26.06, got %+v", q)
	}
	if q.Params["INSTALLDIR"] != `C:\Tools\7Zip` {
		t.Fatalf("expected endpoint custom INSTALLDIR param to be preserved across upgrade, got %+v", q.Params)
	}

	// Complete the upgrade attempt -> installed_version advances to 26.06
	j2 := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: string(protocol.JobKindAppDeploy), Summary: "Upgrade 26.06", Payload: json.RawMessage(`{}`)}
	if started, err := store.StartDeploymentAttemptTx(ctx, q.ID, 0, &j2); err != nil || !started {
		t.Fatalf("StartDeploymentAttemptTx v26.06: %v", err)
	}
	finalDep, err := store.RecordDeploymentAttemptResult(ctx, j2.ID, protocol.JobResultPayload{JobID: j2.ID, Status: "succeeded", ExitCode: 0})
	if err != nil {
		t.Fatalf("RecordDeploymentAttemptResult v26.06: %v", err)
	}
	if finalDep.Status != DeploymentStatusInstalled || finalDep.InstalledVersion != "26.06" || finalDep.TargetVersion != "26.06" {
		t.Fatalf("expected final installed_version=26.06, got %+v", finalDep)
	}
}
