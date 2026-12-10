package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPhase5AuthOIDCApprovalsAndAudit(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL Phase 5 auth test (DB unreachable): %v", err)
	}
	defer store.Close()

	org, _, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultOrgAndToken: %v", err)
	}

	// 1. Auth settings read/update/restore
	origSettings, err := store.GetAuthSettings(ctx)
	if err != nil {
		t.Fatalf("GetAuthSettings: %v", err)
	}
	defer func() {
		_, _ = store.UpdateAuthSettings(context.Background(), *origSettings)
	}()
	updated, err := store.UpdateAuthSettings(ctx, AuthSettings{
		EnforceAuth:              false,
		AllowLocalLogin:          true,
		RequireScriptApproval:    true,
		ScriptApprovalMinTargets: 2,
		SessionTTLHours:          24,
	})
	if err != nil || !updated.RequireScriptApproval || updated.SessionTTLHours != 24 {
		t.Fatalf("UpdateAuthSettings failed: %+v err=%v", updated, err)
	}

	// 2. OIDC provider CRUD + secret preservation
	slug := "test-oidc-" + uuid.NewString()[:8]
	prov, err := store.CreateOIDCProvider(ctx, &OIDCProvider{
		Name:           "Test Authentik",
		Slug:           slug,
		IssuerURL:      "https://auth.example.local/application/o/rmm/",
		ClientID:       "rmm-client",
		ClientSecret:   "super-secret-1",
		Scopes:         "openid profile email groups",
		GroupClaim:     "groups",
		AdminGroups:    []string{"rmm-admins"},
		OperatorGroups: []string{"rmm-ops"},
		ViewerGroups:   []string{"rmm-viewers"},
		DefaultRole:    "viewer",
		AutoProvision:  true,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("CreateOIDCProvider: %v", err)
	}
	defer func() {
		_ = store.DeleteOIDCProvider(context.Background(), prov.ID)
	}()
	if !prov.HasClientSecret || prov.IssuerURL != "https://auth.example.local/application/o/rmm" {
		t.Fatalf("unexpected provider normalization: %+v", prov)
	}

	// Update without replacing secret -> secret must be retained
	prov.Name = "Test Authentik Updated"
	prov.ClientSecret = ""
	prov2, err := store.UpdateOIDCProvider(ctx, prov, false)
	if err != nil {
		t.Fatalf("UpdateOIDCProvider: %v", err)
	}
	if prov2.ClientSecret != "super-secret-1" || !prov2.HasClientSecret {
		t.Fatalf("expected existing client secret to be preserved")
	}

	// 3. Local user & OIDC JIT user provisioning
	localEmail := "local-" + uuid.NewString()[:8] + "@rmm.test"
	localUser, err := store.CreateLocalUser(ctx, localEmail, "Local Admin", "admin", "pbkdf2_sha256$210000$abc$def", nil)
	if err != nil {
		t.Fatalf("CreateLocalUser: %v", err)
	}
	defer func() {
		_ = store.DeleteUser(context.Background(), localUser.ID)
	}()

	oidcEmail := "sso-" + uuid.NewString()[:8] + "@corp.test"
	oidcSub := "sub-" + uuid.NewString()[:8]
	ssoUser, err := store.UpsertOIDCUser(ctx, prov.ID, oidcSub, oidcEmail, "SSO Operator", "operator", true)
	if err != nil {
		t.Fatalf("UpsertOIDCUser: %v", err)
	}
	defer func() {
		_ = store.DeleteUser(context.Background(), ssoUser.ID)
	}()
	if ssoUser.AuthSource != "oidc" || ssoUser.Role != "operator" || ssoUser.OIDCProviderID != prov.ID {
		t.Fatalf("unexpected OIDC user: %+v", ssoUser)
	}

	// Role promotion on subsequent OIDC login
	ssoUser2, err := store.UpsertOIDCUser(ctx, prov.ID, oidcSub, oidcEmail, "SSO Admin", "admin", true)
	if err != nil || ssoUser2.ID != ssoUser.ID || ssoUser2.Role != "admin" {
		t.Fatalf("expected same user promoted to admin, got %+v err=%v", ssoUser2, err)
	}

	// 4. Two-Person Script Approval Queue
	appr, err := store.CreateScriptApproval(ctx, &ScriptApprovalRequest{
		OrgID:          org.ID,
		RequesterID:    ssoUser.ID,
		RequesterActor: ssoUser.Email,
		ScriptName:     "Global Cache Purge",
		Shell:          "powershell",
		RunAs:          "system",
		ScriptBody:     "Write-Output 'ok'",
		ScriptSHA256:   "deadbeef",
		TimeoutSeconds: 60,
		TargetSummary:  "All endpoints (2)",
		TargetAgentIDs: []string{uuid.NewString(), uuid.NewString()},
	})
	if err != nil {
		t.Fatalf("CreateScriptApproval: %v", err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM script_approval_requests WHERE id = $1`, appr.ID)
	}()

	decided, err := store.DecideScriptApproval(ctx, appr.ID, "approved", localUser.ID, localUser.Email, "LGTM", []string{"job-1"})
	if err != nil || decided.Status != "approved" || len(decided.DispatchedJobIDs) != 1 {
		t.Fatalf("DecideScriptApproval: %+v err=%v", decided, err)
	}
	// Second decision must fail atomically
	if _, err := store.DecideScriptApproval(ctx, appr.ID, "rejected", localUser.ID, localUser.Email, "too late", nil); err == nil {
		t.Fatalf("expected atomic rejection when deciding an already-decided approval")
	}

	// 5. Audit log query
	actionTag := "test.phase5." + uuid.NewString()[:8]
	store.WriteAudit(ctx, org.ID, localUser.Email, actionTag, "user", ssoUser.ID, map[string]any{"ok": true})
	logs, err := store.ListAuditLogs(ctx, AuditLogFilter{Action: actionTag, Limit: 10})
	if err != nil || len(logs) != 1 || logs[0].Actor != localUser.Email {
		t.Fatalf("ListAuditLogs: %+v err=%v", logs, err)
	}
	_, _ = store.pool.Exec(context.Background(), `DELETE FROM audit_logs WHERE action = $1`, actionTag)
}
