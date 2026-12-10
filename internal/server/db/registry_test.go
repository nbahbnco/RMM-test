package db

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/admx"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestADMXAndStatefulRegistryDeployment(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL Registry/ADMX test (DB unreachable): %v", err)
	}
	defer store.Close()

	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "registry-test-token", 5, nil)
	if err != nil {
		t.Fatalf("CreateEnrollmentToken: %v", err)
	}

	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname:  "TEST-REG-WIN11",
		OS:        "windows",
		Arch:      "amd64",
		OSVersion: "Windows 11 Pro 24H2",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatalf("register test agent: %v", err)
	}

	customSlug := "test-vivaldi-" + uuid.NewString()[:8]
	var savedPolicyID string

	defer func() {
		_, _ = store.DeleteCustomADMXTemplate(context.Background(), customSlug)
		if savedPolicyID != "" {
			_, _ = store.DeleteRegistryPolicy(context.Background(), savedPolicyID)
		}
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, agentID)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM enrollment_tokens WHERE id = $1`, tok.ID)
	}()

	// 1. Custom ADMX Template CRUD.
	admxXML := `<?xml version="1.0" encoding="utf-8"?>
<policyDefinitions revision="1.0" schemaVersion="1.0">
  <policyNamespaces><target prefix="vivaldi" namespace="Vivaldi.Policies" /></policyNamespaces>
  <categories><category name="VivaldiRoot" displayName="$(string.VivaldiRoot)" /></categories>
  <policies>
    <policy name="SyncDisabled" class="Both" displayName="$(string.SyncDisabled)" key="Software\Policies\Vivaldi" valueName="SyncDisabled">
      <parentCategory ref="VivaldiRoot" />
      <enabledValue><decimal value="1" /></enabledValue>
      <disabledValue><decimal value="0" /></disabledValue>
    </policy>
  </policies>
</policyDefinitions>`
	admlXML := `<?xml version="1.0" encoding="utf-8"?>
<policyDefinitionResources revision="1.0" schemaVersion="1.0">
  <displayName>Vivaldi Browser</displayName>
  <resources><stringTable>
    <string id="VivaldiRoot">Vivaldi</string>
    <string id="SyncDisabled">Disable Vivaldi Sync</string>
  </stringTable></resources>
</policyDefinitionResources>`

	savedADMX, err := store.UpsertCustomADMXTemplate(ctx, org.ID, customSlug, "Vivaldi Browser", "Vivaldi Technologies", admxXML, admlXML)
	if err != nil {
		t.Fatalf("UpsertCustomADMXTemplate: %v", err)
	}
	if savedADMX.Slug != customSlug || savedADMX.Name != "Vivaldi Browser" {
		t.Fatalf("unexpected saved ADMX template: %+v", savedADMX)
	}

	customList, err := store.ListCustomADMXTemplates(ctx)
	if err != nil {
		t.Fatalf("ListCustomADMXTemplates: %v", err)
	}
	foundCustom := false
	for _, item := range customList {
		if item.Slug == customSlug {
			foundCustom = true
			break
		}
	}
	if !foundCustom {
		t.Fatalf("expected custom ADMX %q in ListCustomADMXTemplates", customSlug)
	}

	// 2. Reusable RegistryPolicy CRUD (combining Chrome ADMX + Custom Registry Key).
	sels := []admx.PolicySelection{
		{
			TemplateSlug: "google-chrome",
			PolicyName:   "IncognitoModeAvailability",
			Scope:        "Machine",
			State:        "enabled",
			Elements:     map[string]any{"IncognitoModeAvailability_Enum": "1"},
		},
	}
	custOps := []protocol.RegistryOperation{
		{
			Action:    "set_value",
			Hive:      "HKLM",
			KeyPath:   `SOFTWARE\RMM\TestSuite`,
			ValueName: "Environment",
			ValueType: "REG_SZ",
			Value:     "ci-test",
		},
	}
	compiledOps, err := admx.CompileBundle(sels, custOps, nil)
	if err != nil {
		t.Fatalf("CompileBundle: %v", err)
	}

	pol := &RegistryPolicy{
		OrgID:          org.ID,
		Name:           "Corporate Chrome Hardening + Asset Tag",
		Description:    "Disables Chrome Incognito and writes RMM asset registry tag",
		ADMXSelections: sels,
		CustomOps:      custOps,
		CompiledOps:    compiledOps,
	}
	if err := store.SaveRegistryPolicy(ctx, pol); err != nil {
		t.Fatalf("SaveRegistryPolicy: %v", err)
	}
	savedPolicyID = pol.ID

	fetchedPol, err := store.GetRegistryPolicy(ctx, pol.ID)
	if err != nil || len(fetchedPol.CompiledOps) != 2 {
		t.Fatalf("GetRegistryPolicy unexpected result: %+v (err=%v)", fetchedPol, err)
	}

	// 3. Stateful RegistryDeployment 3-attempt bounded state machine.
	dep, err := store.CreateRegistryDeployment(ctx, org.ID, agentID, pol.ID, pol.Name, compiledOps, 3)
	if err != nil {
		t.Fatalf("CreateRegistryDeployment: %v", err)
	}
	if dep.Status != RegStatusPending || dep.Attempts != 0 || dep.MaxAttempts != 3 {
		t.Fatalf("unexpected initial registry deployment: %+v", dep)
	}

	for wantAttempt := 1; wantAttempt <= 3; wantAttempt++ {
		if err := store.ClearRegistryRetryWaitForAgent(ctx, agentID); err != nil {
			t.Fatalf("ClearRegistryRetryWaitForAgent: %v", err)
		}
		elig, err := store.NextEligibleRegistryDeploymentForAgent(ctx, agentID)
		if err != nil || elig == nil || elig.ID != dep.ID {
			t.Fatalf("attempt %d: expected eligible registry deployment %s, got %+v (err=%v)", wantAttempt, dep.ID, elig, err)
		}

		j := Job{
			ID:      uuid.NewString(),
			OrgID:   org.ID,
			AgentID: agentID,
			Kind:    string(protocol.JobKindRegistry),
			Summary: "Registry/ADMX attempt",
			Payload: json.RawMessage(`{"policy_name":"test"}`),
		}
		started, err := store.StartRegistryAttemptTx(ctx, dep.ID, wantAttempt-1, &j)
		if err != nil || !started {
			t.Fatalf("attempt %d: StartRegistryAttemptTx started=%v err=%v", wantAttempt, started, err)
		}

		updated, err := store.RecordRegistryAttemptResult(ctx, j.ID, protocol.JobResultPayload{
			JobID:        j.ID,
			Status:       "failed",
			ExitCode:     1,
			FailedCount:  1,
			ErrorMessage: "access denied writing protected key",
		})
		if err != nil || updated == nil {
			t.Fatalf("attempt %d: RecordRegistryAttemptResult err=%v", wantAttempt, err)
		}
		if updated.Attempts != wantAttempt {
			t.Fatalf("attempt %d: expected attempts=%d, got %d", wantAttempt, wantAttempt, updated.Attempts)
		}
		if wantAttempt < 3 && updated.Status != RegStatusPending {
			t.Fatalf("attempt %d: expected status=pending, got %s", wantAttempt, updated.Status)
		}
		if wantAttempt == 3 && updated.Status != RegStatusFailed {
			t.Fatalf("attempt 3: expected status=failed, got %s", updated.Status)
		}
	}

	// 4. Verify 4th reconnect does NOT dispatch once failed at 3/3.
	_ = store.ClearRegistryRetryWaitForAgent(ctx, agentID)
	none, err := store.NextEligibleRegistryDeploymentForAgent(ctx, agentID)
	if err != nil || none != nil {
		t.Fatalf("expected nil eligible registry deployment after 3/3 failed, got %+v (err=%v)", none, err)
	}

	// 5. Manual retry resets attempts to 0/3 and applies cleanly -> applied.
	resetDep, err := store.ResetRegistryDeploymentForRetry(ctx, dep.ID)
	if err != nil || resetDep.Status != RegStatusPending || resetDep.Attempts != 0 {
		t.Fatalf("ResetRegistryDeploymentForRetry unexpected: %+v (err=%v)", resetDep, err)
	}

	jSuccess := Job{
		ID:      uuid.NewString(),
		OrgID:   org.ID,
		AgentID: agentID,
		Kind:    string(protocol.JobKindRegistry),
		Summary: "Registry/ADMX retry attempt",
		Payload: json.RawMessage(`{"policy_name":"test"}`),
	}
	started, err := store.StartRegistryAttemptTx(ctx, dep.ID, 0, &jSuccess)
	if err != nil || !started {
		t.Fatalf("StartRegistryAttemptTx after reset: started=%v err=%v", started, err)
	}

	applied, err := store.RecordRegistryAttemptResult(ctx, jSuccess.ID, protocol.JobResultPayload{
		JobID:          jSuccess.ID,
		Status:         "succeeded",
		ExitCode:       0,
		InstalledCount: 2,
	})
	if err != nil || applied == nil || applied.Status != RegStatusApplied || applied.AppliedCount != 2 || applied.AppliedAt == nil {
		t.Fatalf("expected applied status with AppliedCount=2, got %+v (err=%v)", applied, err)
	}
}
