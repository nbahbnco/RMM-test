package db

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/localusers"
	"github.com/ivan/rmm/pkg/protocol"
)

func TestLocalUsersAndLAPSLifecycle(t *testing.T) {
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

	org, err := store.CreateOrganization(ctx, "LAPS Test Org "+uuid.NewString()[:8], "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID)
	}()

	tok, err := store.CreateEnrollmentToken(ctx, org.ID, "laps-tok", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	agentID := uuid.NewString()
	_, err = store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tok.Token, agentID, protocol.EnrollRequest{
		Hostname: "WKSTN-LAPS-01", OS: "windows", Arch: "amd64", OSVersion: "Windows 11 Pro",
	}, "fp-"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}

	// 1. Local User Scan lifecycle
	scanJob := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "scan local users", Payload: []byte(`{}`)}
	if err := store.CreateJob(ctx, &scanJob); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLocalUserScanJob(ctx, agentID, org.ID, scanJob.ID); err != nil {
		t.Fatal(err)
	}
	gotAgent, gotOrg, matched, err := store.CompleteLocalUserScanJob(ctx, scanJob.ID, true, &localusers.ScanOutput{
		ComputerName: "WKSTN-LAPS-01",
		DomainJoined: false,
		Users: []localusers.LocalUserRecord{
			{Username: "Administrator", SID: "S-1-5-21-1-500", Enabled: true, IsBuiltin: true, IsAdmin: true, Groups: []string{"Administrators"}},
			{Username: "alice", SID: "S-1-5-21-1-1001", Enabled: true, IsAdmin: false, Groups: []string{"Users"}},
		},
		Groups: []localusers.LocalGroupRecord{
			{Name: "Administrators", SID: "S-1-5-32-544", Members: []string{"WKSTN-LAPS-01\\Administrator"}},
		},
	}, "")
	if err != nil || !matched || gotAgent != agentID || gotOrg != org.ID {
		t.Fatalf("complete scan failed: matched=%v err=%v", matched, err)
	}
	snap, err := store.GetLocalUserSnapshot(ctx, agentID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.ScanStatus != "ready" || snap.UserCount != 2 || snap.AdminCount != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// 2. Local LAPS Policy & Rotation lifecycle (preserving old password on failure!)
	pol, err := store.UpsertLocalLAPSPolicy(ctx, LocalLAPSPolicy{
		OrgID:           org.ID,
		Enabled:         true,
		ManagedUsername: "rmm-laps-admin",
		CreateIfMissing: true,
		PasswordLength:  22,
		RotationDays:    15,
		AutoRotate:      true,
	})
	if err != nil || !pol.Enabled || pol.RotationDays != 15 {
		t.Fatalf("upsert policy failed: %+v err=%v", pol, err)
	}

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	aesKey := localusers.DeriveLAPSKey(priv)
	enc1, err := localusers.SealSecret(aesKey, "FirstSecret!2026#Aa")
	if err != nil {
		t.Fatal(err)
	}
	rotJob1 := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "laps rotate 1", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &rotJob1)
	if err := store.BeginLocalLAPSRotation(ctx, agentID, org.ID, "rmm-laps-admin", enc1, rotJob1.ID, "admin@rmm.local"); err != nil {
		t.Fatal(err)
	}
	st, matched, err := store.CompleteLocalLAPSRotationJob(ctx, rotJob1.ID, true, &localusers.LAPSOutput{
		ComputerName: "WKSTN-LAPS-01",
		Username:     "rmm-laps-admin",
		SID:          "S-1-5-21-1-1002",
		Created:      true,
	}, "")
	if err != nil || !matched || st.Status != "active" || !st.HasPassword {
		t.Fatalf("complete LAPS 1 failed: st=%+v matched=%v err=%v", st, matched, err)
	}
	pt1, err := localusers.OpenSecret(aesKey, st.PasswordEnc)
	if err != nil || pt1 != "FirstSecret!2026#Aa" {
		t.Fatalf("decrypt LAPS 1 failed: %q err=%v", pt1, err)
	}

	// Failed rotation #2 MUST preserve PasswordEnc from #1!
	enc2, _ := localusers.SealSecret(aesKey, "SecondSecret!2026#Bb")
	rotJob2 := Job{ID: uuid.NewString(), OrgID: org.ID, AgentID: agentID, Kind: "script", Summary: "laps rotate 2", Payload: []byte(`{}`)}
	_ = store.CreateJob(ctx, &rotJob2)
	_ = store.BeginLocalLAPSRotation(ctx, agentID, org.ID, "rmm-laps-admin", enc2, rotJob2.ID, "admin@rmm.local")
	st2, matched, err := store.CompleteLocalLAPSRotationJob(ctx, rotJob2.ID, false, nil, "access denied")
	if err != nil || !matched || st2.Status != "active" || st2.LastError != "access denied" {
		t.Fatalf("expected failed rotation to preserve active state: %+v err=%v", st2, err)
	}
	ptAfterFail, _ := localusers.OpenSecret(aesKey, st2.PasswordEnc)
	if ptAfterFail != "FirstSecret!2026#Aa" {
		t.Fatalf("failed rotation overwrote working LAPS password! got %q", ptAfterFail)
	}

	if err := store.RecordLocalLAPSReveal(ctx, agentID, "admin@rmm.local"); err != nil {
		t.Fatal(err)
	}
	st3, _ := store.GetAgentLocalLAPS(ctx, agentID)
	if st3.RevealCount != 1 {
		t.Fatalf("expected reveal_count=1, got %d", st3.RevealCount)
	}
}
