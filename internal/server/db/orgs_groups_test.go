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

func TestOrganizationsGroupsAndOrgGroups(t *testing.T) {
	dsn := os.Getenv("RMM_TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	store, err := New(ctx, dsn)
	if err != nil {
		t.Skipf("skipping PostgreSQL organizations/groups test (DB unreachable): %v", err)
	}
	defer store.Close()

	suffix := uuid.NewString()[:8]

	// 1. Create two distinct Organizations (businesses).
	orgA, err := store.CreateOrganization(ctx, "Acme Test "+suffix, "", "Acme Corp test tenant", "ops@acme.test")
	if err != nil {
		t.Fatalf("CreateOrganization A: %v", err)
	}
	orgB, err := store.CreateOrganization(ctx, "Globex Test "+suffix, "", "Globex Corp test tenant", "it@globex.test")
	if err != nil {
		t.Fatalf("CreateOrganization B: %v", err)
	}

	// 2. Create two Global Computer Groups (types of computer).
	grpServer, err := store.CreateComputerGroup(ctx, "Test Servers "+suffix, "", "Server class", "#f85149")
	if err != nil {
		t.Fatalf("CreateComputerGroup Server: %v", err)
	}
	grpWorkstation, err := store.CreateComputerGroup(ctx, "Test Workstations "+suffix, "", "Desktop class", "#2f81f7")
	if err != nil {
		t.Fatalf("CreateComputerGroup Workstation: %v", err)
	}

	// 3. Create Org Groups with the SAME name inside two different organizations (must both succeed!).
	orgAGroup, err := store.CreateOrgGroup(ctx, orgA.ID, "Finance PCs "+suffix, "", "Acme finance workstations", "#3fb950")
	if err != nil {
		t.Fatalf("CreateOrgGroup A: %v", err)
	}
	orgBGroup, err := store.CreateOrgGroup(ctx, orgB.ID, "Finance PCs "+suffix, "", "Globex finance workstations", "#d29922")
	if err != nil {
		t.Fatalf("CreateOrgGroup B (same name in different org): %v", err)
	}

	var createdAgentIDs []string
	var createdTokenIDs []string
	var createdPkgIDs []string
	defer func() {
		bg := context.Background()
		for _, aid := range createdAgentIDs {
			_, _ = store.pool.Exec(bg, `DELETE FROM agents WHERE id = $1`, aid)
		}
		for _, pid := range createdPkgIDs {
			_, _ = store.pool.Exec(bg, `DELETE FROM packages WHERE id = $1`, pid)
		}
		for _, tid := range createdTokenIDs {
			_, _ = store.pool.Exec(bg, `DELETE FROM enrollment_tokens WHERE id = $1`, tid)
		}
		_, _ = store.DeleteComputerGroup(bg, grpServer.ID)
		_, _ = store.DeleteComputerGroup(bg, grpWorkstation.ID)
		_ = store.DeleteOrganization(bg, orgA.ID)
		_ = store.DeleteOrganization(bg, orgB.ID)
	}()

	// 4. Token creation must reject cross-org default_org_group_ids.
	if _, err := store.CreateEnrollmentTokenWithGroups(ctx, orgA.ID, "bad-cross-org", 1, nil, []string{grpWorkstation.ID}, []string{orgBGroup.ID}); err == nil {
		t.Fatal("expected error creating Org A token with Org B's org_group_id")
	}

	// 5. Token with default Global Group + Org Group auto-assigns memberships on enrollment.
	tokA, err := store.CreateEnrollmentTokenWithGroups(ctx, orgA.ID, "acme-finance-"+suffix, 5, nil, []string{grpWorkstation.ID}, []string{orgAGroup.ID})
	if err != nil {
		t.Fatalf("CreateEnrollmentTokenWithGroups A: %v", err)
	}
	createdTokenIDs = append(createdTokenIDs, tokA.ID)

	tokB, err := store.CreateEnrollmentTokenWithGroups(ctx, orgB.ID, "globex-srv-"+suffix, 5, nil, []string{grpServer.ID}, []string{orgBGroup.ID})
	if err != nil {
		t.Fatalf("CreateEnrollmentTokenWithGroups B: %v", err)
	}
	createdTokenIDs = append(createdTokenIDs, tokB.ID)

	agentA1 := uuid.NewString()
	createdAgentIDs = append(createdAgentIDs, agentA1)
	if _, err := store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tokA.Token, agentA1, protocol.EnrollRequest{
		Hostname: "ACME-FIN-01",
		OS:       "windows",
		Arch:     "amd64",
	}, "fp-"+agentA1); err != nil {
		t.Fatalf("enroll agentA1: %v", err)
	}

	agentA2 := uuid.NewString()
	createdAgentIDs = append(createdAgentIDs, agentA2)
	if _, err := store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tokA.Token, agentA2, protocol.EnrollRequest{
		Hostname: "ACME-SRV-01",
		OS:       "windows",
		Arch:     "amd64",
	}, "fp-"+agentA2); err != nil {
		t.Fatalf("enroll agentA2: %v", err)
	}
	// Reclassify agentA2 to be a Server (global) with no org groups.
	srvOnly := []string{grpServer.ID}
	emptyOG := []string{}
	if _, err := store.UpdateAgentClassification(ctx, agentA2, nil, &srvOnly, &emptyOG); err != nil {
		t.Fatalf("reclassify agentA2: %v", err)
	}

	agentB1 := uuid.NewString()
	createdAgentIDs = append(createdAgentIDs, agentB1)
	if _, err := store.ConsumeEnrollmentTokenAndRegisterAgent(ctx, tokB.Token, agentB1, protocol.EnrollRequest{
		Hostname: "GLOBEX-SRV-01",
		OS:       "windows",
		Arch:     "amd64",
	}, "fp-"+agentB1); err != nil {
		t.Fatalf("enroll agentB1: %v", err)
	}

	// Verify agentA1 hydrated org_name, global group, and org group.
	gotA1, err := store.GetAgent(ctx, agentA1)
	if err != nil {
		t.Fatalf("GetAgent A1: %v", err)
	}
	if gotA1.OrgID != orgA.ID || gotA1.OrgName != orgA.Name {
		t.Fatalf("unexpected org on A1: %+v", gotA1)
	}
	if len(gotA1.Groups) != 1 || gotA1.Groups[0].ID != grpWorkstation.ID {
		t.Fatalf("expected workstation group on A1, got %+v", gotA1.Groups)
	}
	if len(gotA1.OrgGroups) != 1 || gotA1.OrgGroups[0].ID != orgAGroup.ID {
		t.Fatalf("expected orgAGroup on A1, got %+v", gotA1.OrgGroups)
	}

	// 6. Cross-org org_group assignment must be rejected both in Go and directly in PostgreSQL!
	badOG := []string{orgBGroup.ID}
	if _, err := store.UpdateAgentClassification(ctx, agentA1, nil, nil, &badOG); err == nil {
		t.Fatal("expected error assigning Org B's org group to an Org A agent")
	}
	if _, err := store.pool.Exec(ctx, `
		INSERT INTO agent_org_group_memberships (agent_id, org_id, org_group_id)
		VALUES ($1, $2, $3)
	`, agentA1, orgA.ID, orgBGroup.ID); err == nil {
		t.Fatal("expected PostgreSQL composite FK to reject cross-tenant agent_org_group_memberships insert")
	}
	if _, err := store.pool.Exec(ctx, `
		INSERT INTO jobs (id, org_id, agent_id, kind, summary, status, payload)
		VALUES ($1, $2, $3, 'script', 'bad org', 'queued', '{}'::jsonb)
	`, uuid.NewString(), orgB.ID, agentA1); err == nil {
		t.Fatal("expected PostgreSQL composite FK fk_jobs_agent_org to reject mismatched job org_id")
	}

	// 7. Deleting an organization with enrolled agents must be refused.
	if err := store.DeleteOrganization(ctx, orgA.ID); err == nil {
		t.Fatal("expected DeleteOrganization to fail while agents remain assigned")
	}

	// 8. Verify TargetSelector resolution semantics:
	// 8a. All agents in Org A -> {agentA1, agentA2}
	byOrgA, err := store.ResolveTargetAgents(ctx, TargetSelector{OrgIDs: []string{orgA.ID}})
	if err != nil || len(byOrgA) != 2 {
		t.Fatalf("expected 2 agents in Org A, got %d (err=%v)", len(byOrgA), err)
	}
	// 8b. All Servers globally -> {agentA2, agentB1}
	byServers, err := store.ResolveTargetAgents(ctx, TargetSelector{GroupIDs: []string{grpServer.ID}})
	if err != nil || len(byServers) != 2 {
		t.Fatalf("expected 2 server agents globally, got %d (err=%v)", len(byServers), err)
	}
	// 8c. Intersection: Servers inside Org A -> {agentA2} only!
	byOrgAServers, err := store.ResolveTargetAgents(ctx, TargetSelector{
		OrgIDs:   []string{orgA.ID},
		GroupIDs: []string{grpServer.ID},
	})
	if err != nil || len(byOrgAServers) != 1 || byOrgAServers[0].ID != agentA2 {
		t.Fatalf("expected only agentA2 for Org A + Servers intersection, got %+v (err=%v)", byOrgAServers, err)
	}
	// 8d. Org Group target -> {agentA1} only!
	byOrgAGrp, err := store.ResolveTargetAgents(ctx, TargetSelector{OrgGroupIDs: []string{orgAGroup.ID}})
	if err != nil || len(byOrgAGrp) != 1 || byOrgAGrp[0].ID != agentA1 {
		t.Fatalf("expected only agentA1 for orgAGroup, got %+v (err=%v)", byOrgAGrp, err)
	}

	// 9. Attach child records (job, app deployment, WU state, WU deployment, registry deployment) to agentA1 in Org A,
	//    verify the exclusive-arc CHECK on jobs, then move agentA1 to Org B and verify ON UPDATE CASCADE!
	pkg := Package{
		ID:             uuid.NewString(),
		OrgID:          "", // MSP-global package (NULL org_id)
		Name:           "ER Cascade Test App " + suffix,
		Version:        "1.0.0",
		InstallerType:  "msi",
		TimeoutSeconds: 300,
	}
	if err := store.CreatePackage(ctx, &pkg); err != nil {
		t.Fatalf("CreatePackage (MSP-global): %v", err)
	}
	createdPkgIDs = append(createdPkgIDs, pkg.ID)

	appDep, err := store.UpsertAgentDeployment(ctx, orgA.ID, agentA1, pkg.ID, nil, false, 3)
	if err != nil {
		t.Fatalf("UpsertAgentDeployment: %v", err)
	}
	wuDep, err := store.CreateWinUpdateDeployment(ctx, orgA.ID, agentA1, "Security Rollup", protocol.WinUpdateJobPayload{Action: "install"}, 3)
	if err != nil {
		t.Fatalf("CreateWinUpdateDeployment: %v", err)
	}
	regDep, err := store.CreateRegistryDeployment(ctx, orgA.ID, agentA1, "", "Chrome Policy", []protocol.RegistryOperation{}, 3)
	if err != nil {
		t.Fatalf("CreateRegistryDeployment: %v", err)
	}
	if err := store.UpsertAgentUpdateReport(ctx, agentA1, protocol.WinUpdateReportPayload{ScannedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("UpsertAgentUpdateReport: %v", err)
	}
	job := Job{
		ID:      uuid.NewString(),
		OrgID:   orgA.ID,
		AgentID: agentA1,
		Kind:    "script",
		Summary: "Test cascade job",
		Payload: json.RawMessage(`{}`),
	}
	if err := store.CreateJob(ctx, &job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// Exclusive-arc CHECK: a job cannot link to both deployment_id and wu_deployment_id simultaneously.
	if _, err := store.pool.Exec(ctx, `
		INSERT INTO jobs (id, org_id, agent_id, deployment_id, wu_deployment_id, kind, summary, status, payload)
		VALUES ($1, $2, $3, $4, $5, 'app_deploy', 'exclusive arc violation', 'queued', '{}'::jsonb)
	`, uuid.NewString(), orgA.ID, agentA1, appDep.ID, wuDep.ID); err == nil {
		t.Fatal("expected chk_jobs_single_parent_deployment to reject multiple deployment parent FKs on jobs")
	}

	// Move agentA1 from Org A to Org B -> clears Org A's org_groups, keeps global groups, AND cascades org_id across all 5 child tables!
	moved, err := store.UpdateAgentClassification(ctx, agentA1, &orgB.ID, nil, nil)
	if err != nil {
		t.Fatalf("move agentA1 to Org B: %v", err)
	}
	if moved.OrgID != orgB.ID || moved.OrgName != orgB.Name {
		t.Fatalf("expected agentA1 in Org B, got %+v", moved)
	}
	if len(moved.Groups) != 1 || moved.Groups[0].ID != grpWorkstation.ID {
		t.Fatalf("expected global group preserved on org transfer, got %+v", moved.Groups)
	}
	if len(moved.OrgGroups) != 0 {
		t.Fatalf("expected old org groups cleared on org transfer, got %+v", moved.OrgGroups)
	}

	for _, tblCheck := range []struct {
		name string
		sql  string
		id   string
	}{
		{"jobs", `SELECT org_id::text FROM jobs WHERE id = $1`, job.ID},
		{"agent_deployments", `SELECT org_id::text FROM agent_deployments WHERE id = $1`, appDep.ID},
		{"agent_update_states", `SELECT org_id::text FROM agent_update_states WHERE agent_id = $1`, agentA1},
		{"windows_update_deployments", `SELECT org_id::text FROM windows_update_deployments WHERE id = $1`, wuDep.ID},
		{"registry_deployments", `SELECT org_id::text FROM registry_deployments WHERE id = $1`, regDep.ID},
	} {
		var childOrg string
		if err := store.pool.QueryRow(ctx, tblCheck.sql, tblCheck.id).Scan(&childOrg); err != nil {
			t.Fatalf("query %s org_id after transfer: %v", tblCheck.name, err)
		}
		if childOrg != orgB.ID {
			t.Fatalf("expected %s.org_id to cascade to %s on agent transfer, got %s", tblCheck.name, orgB.ID, childOrg)
		}
	}

	// 10. Deleting orgAGroup must cascade out of enrollment_token_org_groups (leaving zero dangling IDs on tokA).
	if deleted, err := store.DeleteOrgGroup(ctx, orgAGroup.ID); err != nil || !deleted {
		t.Fatalf("DeleteOrgGroup A: deleted=%v err=%v", deleted, err)
	}
	tokens, err := store.ListEnrollmentTokens(ctx)
	if err != nil {
		t.Fatalf("ListEnrollmentTokens: %v", err)
	}
	var foundTokA *EnrollmentToken
	for i := range tokens {
		if tokens[i].ID == tokA.ID {
			foundTokA = &tokens[i]
			break
		}
	}
	if foundTokA == nil {
		t.Fatal("tokA not found in ListEnrollmentTokens")
	}
	if len(foundTokA.DefaultOrgGroupIDs) != 0 {
		t.Fatalf("expected deleted orgAGroup to cascade out of tokA.DefaultOrgGroupIDs, got %+v", foundTokA.DefaultOrgGroupIDs)
	}
	if len(foundTokA.DefaultGroupIDs) != 1 || foundTokA.DefaultGroupIDs[0] != grpWorkstation.ID {
		t.Fatalf("expected tokA.DefaultGroupIDs to retain grpWorkstation, got %+v", foundTokA.DefaultGroupIDs)
	}
}
