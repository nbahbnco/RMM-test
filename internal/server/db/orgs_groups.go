package db

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// ComputerGroup represents a global computer type (e.g., Workstations, Laptops, Servers)
// that can be assigned to endpoints across all organizations.
type ComputerGroup struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	Color       string    `json:"color"`
	AgentCount  int       `json:"agent_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// OrgGroup represents an organization-scoped computer type (e.g., Finance Workstations,
// Branch Servers) that belongs to a single Organization and can only contain endpoints
// enrolled in that same Organization.
type OrgGroup struct {
	ID          string    `json:"id"`
	OrgID       string    `json:"org_id"`
	OrgName     string    `json:"org_name,omitempty"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	Color       string    `json:"color"`
	AgentCount  int       `json:"agent_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AgentFilter filters ListAgentsFiltered by organization, global computer group, and/or org group.
type AgentFilter struct {
	OrgID      string
	GroupID    string
	OrgGroupID string
}

// TargetSelector resolves endpoints across explicit agents, organizations, global computer groups,
// and organization-scoped computer groups.
// When both OrgIDs and GroupIDs are specified, endpoints matching (org_id IN OrgIDs AND group_id IN GroupIDs)
// are selected (e.g., "Servers inside Acme Corp"), unioned with any explicit AgentIDs and OrgGroupIDs.
type TargetSelector struct {
	AgentIDs    []string `json:"agent_ids,omitempty"`
	OrgIDs      []string `json:"org_ids,omitempty"`
	GroupIDs    []string `json:"group_ids,omitempty"`
	OrgGroupIDs []string `json:"org_group_ids,omitempty"`
}

func (ts TargetSelector) Empty() bool {
	return len(dedupeTrimmedStrings(ts.AgentIDs)) == 0 &&
		len(dedupeTrimmedStrings(ts.OrgIDs)) == 0 &&
		len(dedupeTrimmedStrings(ts.GroupIDs)) == 0 &&
		len(dedupeTrimmedStrings(ts.OrgGroupIDs)) == 0
}

func slugify(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugChars.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func sanitizeHexColor(raw, fallback string) string {
	c := strings.TrimSpace(raw)
	if len(c) == 7 && c[0] == '#' {
		valid := true
		for i := 1; i < 7; i++ {
			ch := c[i]
			isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
			if !isHex {
				valid = false
				break
			}
		}
		if valid {
			return strings.ToLower(c)
		}
	}
	return fallback
}

func dedupeTrimmedStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// EnsureDefaultComputerGroups seeds standard global computer types on initial bootstrap
// when no global computer groups exist yet.
func (s *Store) EnsureDefaultComputerGroups(ctx context.Context) error {
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM computer_groups`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	defaults := []struct {
		name, slug, desc, color string
	}{
		{"Workstations", "workstations", "Desktop workstations and primary office PCs", "#2f81f7"},
		{"Laptops", "laptops", "Portable laptops and mobile endpoints", "#a371f7"},
		{"Servers", "servers", "Windows and Linux infrastructure servers", "#f85149"},
		{"Virtual Machines", "virtual-machines", "Hyper-V, VMware, Proxmox, and cloud VMs", "#3fb950"},
		{"Kiosks & POS", "kiosks-pos", "Point-of-sale terminals and single-purpose kiosks", "#d29922"},
	}
	for _, d := range defaults {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO computer_groups (id, name, slug, description, color)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT DO NOTHING
		`, uuid.NewString(), d.name, d.slug, d.desc, d.color)
		if err != nil {
			return err
		}
	}
	return nil
}

// ---- Organizations (Businesses) ----

func (s *Store) ListOrganizations(ctx context.Context) ([]Organization, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT o.id::text, o.name, o.slug, o.description, o.contact_email,
		       COALESCE(ac.cnt, 0) AS agent_count,
		       COALESCE(ogc.cnt, 0) AS org_group_count,
		       COALESCE(tc.cnt, 0) AS token_count,
		       o.created_at, o.updated_at
		FROM organizations o
		LEFT JOIN (SELECT org_id, COUNT(*)::int AS cnt FROM agents GROUP BY org_id) ac ON ac.org_id = o.id
		LEFT JOIN (SELECT org_id, COUNT(*)::int AS cnt FROM org_groups GROUP BY org_id) ogc ON ogc.org_id = o.id
		LEFT JOIN (SELECT org_id, COUNT(*)::int AS cnt FROM enrollment_tokens WHERE NOT revoked GROUP BY org_id) tc ON tc.org_id = o.id
		ORDER BY o.created_at ASC, o.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Organization{}
	for rows.Next() {
		var o Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.Description, &o.ContactEmail,
			&o.AgentCount, &o.OrgGroupCount, &o.TokenCount, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) GetOrganization(ctx context.Context, id string) (*Organization, error) {
	var o Organization
	err := s.pool.QueryRow(ctx, `
		SELECT o.id::text, o.name, o.slug, o.description, o.contact_email,
		       (SELECT COUNT(*) FROM agents a WHERE a.org_id = o.id) AS agent_count,
		       (SELECT COUNT(*) FROM org_groups og WHERE og.org_id = o.id) AS org_group_count,
		       (SELECT COUNT(*) FROM enrollment_tokens t WHERE t.org_id = o.id AND NOT t.revoked) AS token_count,
		       o.created_at, o.updated_at
		FROM organizations o
		WHERE o.id = $1
	`, id).Scan(&o.ID, &o.Name, &o.Slug, &o.Description, &o.ContactEmail,
		&o.AgentCount, &o.OrgGroupCount, &o.TokenCount, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (s *Store) CreateOrganization(ctx context.Context, name, slug, description, contactEmail string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("organization name is required")
	}
	slug = slugify(slug)
	if slug == "" {
		slug = slugify(name)
	}
	if slug == "" {
		return nil, errors.New("organization slug could not be derived from name")
	}

	o := &Organization{
		ID:           uuid.NewString(),
		Name:         name,
		Slug:         slug,
		Description:  strings.TrimSpace(description),
		ContactEmail: strings.TrimSpace(contactEmail),
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO organizations (id, name, slug, description, contact_email)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, updated_at
	`, o.ID, o.Name, o.Slug, o.Description, o.ContactEmail).Scan(&o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return o, nil
}

func (s *Store) UpdateOrganization(ctx context.Context, id, name, slug, description, contactEmail string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("organization name is required")
	}
	slug = slugify(slug)
	if slug == "" {
		slug = slugify(name)
	}
	if slug == "" {
		return nil, errors.New("organization slug could not be derived from name")
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE organizations
		SET name = $2, slug = $3, description = $4, contact_email = $5, updated_at = NOW()
		WHERE id = $1
	`, id, name, slug, strings.TrimSpace(description), strings.TrimSpace(contactEmail))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetOrganization(ctx, id)
}

func (s *Store) DeleteOrganization(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var totalOrgs int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM organizations`).Scan(&totalOrgs); err != nil {
		return err
	}
	if totalOrgs <= 1 {
		return errors.New("cannot delete the last remaining organization")
	}

	var agentCount int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM agents WHERE org_id = $1`, id).Scan(&agentCount); err != nil {
		return err
	}
	if agentCount > 0 {
		return fmt.Errorf("cannot delete organization while %d endpoint(s) are still assigned to it; reassign endpoints first", agentCount)
	}

	tag, err := tx.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

// ---- Global Computer Groups (Types of Computer) ----

func (s *Store) ListComputerGroups(ctx context.Context) ([]ComputerGroup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id::text, g.name, g.slug, g.description, g.color,
		       (SELECT COUNT(*) FROM agent_group_memberships m WHERE m.group_id = g.id) AS agent_count,
		       g.created_at, g.updated_at
		FROM computer_groups g
		ORDER BY g.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ComputerGroup{}
	for rows.Next() {
		var g ComputerGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Slug, &g.Description, &g.Color, &g.AgentCount, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) GetComputerGroup(ctx context.Context, id string) (*ComputerGroup, error) {
	var g ComputerGroup
	err := s.pool.QueryRow(ctx, `
		SELECT g.id::text, g.name, g.slug, g.description, g.color,
		       (SELECT COUNT(*) FROM agent_group_memberships m WHERE m.group_id = g.id) AS agent_count,
		       g.created_at, g.updated_at
		FROM computer_groups g
		WHERE g.id = $1
	`, id).Scan(&g.ID, &g.Name, &g.Slug, &g.Description, &g.Color, &g.AgentCount, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (s *Store) CreateComputerGroup(ctx context.Context, name, slug, description, color string) (*ComputerGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("group name is required")
	}
	slug = slugify(slug)
	if slug == "" {
		slug = slugify(name)
	}
	if slug == "" {
		return nil, errors.New("group slug could not be derived from name")
	}

	g := &ComputerGroup{
		ID:          uuid.NewString(),
		Name:        name,
		Slug:        slug,
		Description: strings.TrimSpace(description),
		Color:       sanitizeHexColor(color, "#2f81f7"),
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO computer_groups (id, name, slug, description, color)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, updated_at
	`, g.ID, g.Name, g.Slug, g.Description, g.Color).Scan(&g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return g, nil
}

func (s *Store) UpdateComputerGroup(ctx context.Context, id, name, slug, description, color string) (*ComputerGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("group name is required")
	}
	slug = slugify(slug)
	if slug == "" {
		slug = slugify(name)
	}
	if slug == "" {
		return nil, errors.New("group slug could not be derived from name")
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE computer_groups
		SET name = $2, slug = $3, description = $4, color = $5, updated_at = NOW()
		WHERE id = $1
	`, id, name, slug, strings.TrimSpace(description), sanitizeHexColor(color, "#2f81f7"))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetComputerGroup(ctx, id)
}

func (s *Store) DeleteComputerGroup(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM computer_groups WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ---- Org Groups (Types of Computer Inside an Organization) ----

func (s *Store) ListOrgGroups(ctx context.Context, orgID string) ([]OrgGroup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT og.id::text, og.org_id::text, COALESCE(o.name, ''), og.name, og.slug, og.description, og.color,
		       (SELECT COUNT(*) FROM agent_org_group_memberships m WHERE m.org_group_id = og.id) AS agent_count,
		       og.created_at, og.updated_at
		FROM org_groups og
		JOIN organizations o ON o.id = og.org_id
		WHERE ($1 = '' OR og.org_id::text = $1)
		ORDER BY o.name ASC, og.name ASC
	`, strings.TrimSpace(orgID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrgGroup{}
	for rows.Next() {
		var og OrgGroup
		if err := rows.Scan(&og.ID, &og.OrgID, &og.OrgName, &og.Name, &og.Slug, &og.Description, &og.Color,
			&og.AgentCount, &og.CreatedAt, &og.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, og)
	}
	return out, rows.Err()
}

func (s *Store) GetOrgGroup(ctx context.Context, id string) (*OrgGroup, error) {
	var og OrgGroup
	err := s.pool.QueryRow(ctx, `
		SELECT og.id::text, og.org_id::text, COALESCE(o.name, ''), og.name, og.slug, og.description, og.color,
		       (SELECT COUNT(*) FROM agent_org_group_memberships m WHERE m.org_group_id = og.id) AS agent_count,
		       og.created_at, og.updated_at
		FROM org_groups og
		JOIN organizations o ON o.id = og.org_id
		WHERE og.id = $1
	`, id).Scan(&og.ID, &og.OrgID, &og.OrgName, &og.Name, &og.Slug, &og.Description, &og.Color,
		&og.AgentCount, &og.CreatedAt, &og.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &og, nil
}

func (s *Store) CreateOrgGroup(ctx context.Context, orgID, name, slug, description, color string) (*OrgGroup, error) {
	orgID = strings.TrimSpace(orgID)
	if orgID == "" {
		return nil, errors.New("org_id is required")
	}
	org, err := s.GetOrganization(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("organization not found: %w", err)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("org group name is required")
	}
	slug = slugify(slug)
	if slug == "" {
		slug = slugify(name)
	}
	if slug == "" {
		return nil, errors.New("org group slug could not be derived from name")
	}

	og := &OrgGroup{
		ID:          uuid.NewString(),
		OrgID:       org.ID,
		OrgName:     org.Name,
		Name:        name,
		Slug:        slug,
		Description: strings.TrimSpace(description),
		Color:       sanitizeHexColor(color, "#3fb950"),
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO org_groups (id, org_id, name, slug, description, color)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at, updated_at
	`, og.ID, og.OrgID, og.Name, og.Slug, og.Description, og.Color).Scan(&og.CreatedAt, &og.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return og, nil
}

func (s *Store) UpdateOrgGroup(ctx context.Context, id, name, slug, description, color string) (*OrgGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("org group name is required")
	}
	slug = slugify(slug)
	if slug == "" {
		slug = slugify(name)
	}
	if slug == "" {
		return nil, errors.New("org group slug could not be derived from name")
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE org_groups
		SET name = $2, slug = $3, description = $4, color = $5, updated_at = NOW()
		WHERE id = $1
	`, id, name, slug, strings.TrimSpace(description), sanitizeHexColor(color, "#3fb950"))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetOrgGroup(ctx, id)
}

func (s *Store) DeleteOrgGroup(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM org_groups WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ---- Endpoint Classification, Hydration & Target Resolution ----

func (s *Store) ListAgentsFiltered(ctx context.Context, filter AgentFilter) ([]Agent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.org_id::text, COALESCE(o.name, ''), a.hostname, a.os, a.arch, a.os_version, a.agent_version,
		       a.cpu_count, a.total_ram_mb, a.active_user, a.rustdesk_id, a.cert_fingerprint, a.enrolled_at, a.last_seen_at
		FROM agents a
		LEFT JOIN organizations o ON o.id = a.org_id
		WHERE ($1 = '' OR a.org_id::text = $1)
		  AND ($2 = '' OR EXISTS (
		        SELECT 1 FROM agent_group_memberships m
		        WHERE m.agent_id = a.id AND m.group_id::text = $2
		  ))
		  AND ($3 = '' OR EXISTS (
		        SELECT 1 FROM agent_org_group_memberships om
		        WHERE om.agent_id = a.id AND om.org_group_id::text = $3
		  ))
		ORDER BY a.enrolled_at DESC
	`, strings.TrimSpace(filter.OrgID), strings.TrimSpace(filter.GroupID), strings.TrimSpace(filter.OrgGroupID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Agent{}
	for rows.Next() {
		var a Agent
		var ram int64
		if err := rows.Scan(&a.ID, &a.OrgID, &a.OrgName, &a.Hostname, &a.OS, &a.Arch, &a.OSVersion, &a.AgentVersion,
			&a.CPUCount, &ram, &a.ActiveUser, &a.RustDeskID, &a.CertFingerprint, &a.EnrolledAt, &a.LastSeenAt); err != nil {
			return nil, err
		}
		a.TotalRAMMB = uint64(ram)
		a.Groups = []GroupBadge{}
		a.OrgGroups = []OrgGroupBadge{}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.hydrateAgentMemberships(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) hydrateAgentMemberships(ctx context.Context, agents []Agent) error {
	if len(agents) == 0 {
		return nil
	}
	idxByID := make(map[string]int, len(agents))
	ids := make([]string, len(agents))
	for i := range agents {
		agents[i].Groups = []GroupBadge{}
		agents[i].OrgGroups = []OrgGroupBadge{}
		idxByID[agents[i].ID] = i
		ids[i] = agents[i].ID
	}

	gRows, err := s.pool.Query(ctx, `
		SELECT m.agent_id::text, g.id::text, g.name, g.slug, g.color
		FROM agent_group_memberships m
		JOIN computer_groups g ON g.id = m.group_id
		WHERE m.agent_id = ANY($1::uuid[])
		ORDER BY g.name ASC
	`, ids)
	if err != nil {
		return err
	}
	for gRows.Next() {
		var aid string
		var gb GroupBadge
		if err := gRows.Scan(&aid, &gb.ID, &gb.Name, &gb.Slug, &gb.Color); err != nil {
			gRows.Close()
			return err
		}
		if idx, ok := idxByID[aid]; ok {
			agents[idx].Groups = append(agents[idx].Groups, gb)
		}
	}
	gRows.Close()
	if err := gRows.Err(); err != nil {
		return err
	}

	ogRows, err := s.pool.Query(ctx, `
		SELECT m.agent_id::text, og.id::text, og.org_id::text, og.name, og.slug, og.color
		FROM agent_org_group_memberships m
		JOIN org_groups og ON og.id = m.org_group_id AND og.org_id = m.org_id
		WHERE m.agent_id = ANY($1::uuid[])
		ORDER BY og.name ASC
	`, ids)
	if err != nil {
		return err
	}
	for ogRows.Next() {
		var aid string
		var ogb OrgGroupBadge
		if err := ogRows.Scan(&aid, &ogb.ID, &ogb.OrgID, &ogb.Name, &ogb.Slug, &ogb.Color); err != nil {
			ogRows.Close()
			return err
		}
		if idx, ok := idxByID[aid]; ok {
			agents[idx].OrgGroups = append(agents[idx].OrgGroups, ogb)
		}
	}
	ogRows.Close()
	return ogRows.Err()
}

// UpdateAgentClassification updates an endpoint's Organization, Global Computer Groups,
// and/or Organization Computer Groups in a single transaction while enforcing tenant isolation:
//   - Moving an endpoint to a new Organization clears previous org_groups memberships first, then
//     updates agents.org_id (which cascades org_id via composite FK ON UPDATE CASCADE across jobs,
//     agent_deployments, agent_update_states, windows_update_deployments, and registry_deployments).
//   - Assigning any org_group_id that does not belong to the endpoint's effective Organization is
//     rejected both here and by PostgreSQL's composite foreign keys on agent_org_group_memberships.
//   - Global computer_groups remain intact across organization transfers unless groupIDs is explicitly provided.
func (s *Store) UpdateAgentClassification(
	ctx context.Context,
	agentID string,
	orgID *string,
	groupIDs *[]string,
	orgGroupIDs *[]string,
) (*Agent, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentOrgID string
	err = tx.QueryRow(ctx, `SELECT org_id::text FROM agents WHERE id = $1 FOR UPDATE`, agentID).Scan(&currentOrgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, pgx.ErrNoRows
	}
	if err != nil {
		return nil, err
	}

	effectiveOrgID := currentOrgID
	orgChanged := false
	if orgID != nil {
		trimmedOrg := strings.TrimSpace(*orgID)
		if trimmedOrg == "" {
			return nil, errors.New("org_id cannot be empty")
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id = $1)`, trimmedOrg).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("organization %s not found", trimmedOrg)
		}
		if trimmedOrg != currentOrgID {
			effectiveOrgID = trimmedOrg
			orgChanged = true
			// Clear old org-scoped group memberships BEFORE updating agents.org_id so
			// fk_aogm_agent_org holds and ON UPDATE CASCADE updates child tables cleanly.
			if _, err := tx.Exec(ctx, `DELETE FROM agent_org_group_memberships WHERE agent_id = $1`, agentID); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `UPDATE agents SET org_id = $2 WHERE id = $1`, agentID, effectiveOrgID); err != nil {
				return nil, err
			}
		}
	}

	if groupIDs != nil {
		cleanGroups := dedupeTrimmedStrings(*groupIDs)
		if len(cleanGroups) > 0 {
			var matched int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM computer_groups WHERE id = ANY($1::uuid[])`, cleanGroups).Scan(&matched); err != nil || matched != len(cleanGroups) {
				return nil, errors.New("one or more group_ids do not exist")
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_group_memberships WHERE agent_id = $1`, agentID); err != nil {
			return nil, err
		}
		for _, gid := range cleanGroups {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_group_memberships (agent_id, group_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, agentID, gid); err != nil {
				return nil, err
			}
		}
	}

	if orgGroupIDs != nil {
		cleanOrgGroups := dedupeTrimmedStrings(*orgGroupIDs)
		if len(cleanOrgGroups) > 0 {
			var matched int
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*) FROM org_groups
				WHERE id = ANY($1::uuid[]) AND org_id = $2
			`, cleanOrgGroups, effectiveOrgID).Scan(&matched); err != nil || matched != len(cleanOrgGroups) {
				return nil, errors.New("one or more org_group_ids do not belong to the endpoint's organization")
			}
		}
		if !orgChanged {
			if _, err := tx.Exec(ctx, `DELETE FROM agent_org_group_memberships WHERE agent_id = $1`, agentID); err != nil {
				return nil, err
			}
		}
		for _, ogid := range cleanOrgGroups {
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_org_group_memberships (agent_id, org_id, org_group_id)
				VALUES ($1, $2, $3) ON CONFLICT DO NOTHING
			`, agentID, effectiveOrgID, ogid); err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetAgent(ctx, agentID)
}

// ResolveTargetAgents expands a TargetSelector (explicit agent_ids, org_ids, group_ids, and/or org_group_ids)
// into a deduplicated slice of hydrated Agent records.
//
// Semantics:
//   - Explicit agent_ids are verified to exist (returning an error if any explicit ID is unknown).
//   - If both org_ids and group_ids are specified, matches agents in (org_id IN org_ids AND in at least one group_id),
//     allowing targeted MSP scopes such as "All Servers in Acme Corp".
//   - If only org_ids is specified, matches all agents in those organizations.
//   - If only group_ids is specified, matches all agents in those global computer groups.
//   - Any org_group_ids match all agents in those org-scoped computer groups.
//   - Results from explicit agent_ids, org/group criteria, and org_group_ids are unioned and deduplicated.
func (s *Store) ResolveTargetAgents(ctx context.Context, sel TargetSelector) ([]Agent, error) {
	agentIDs := dedupeTrimmedStrings(sel.AgentIDs)
	orgIDs := dedupeTrimmedStrings(sel.OrgIDs)
	groupIDs := dedupeTrimmedStrings(sel.GroupIDs)
	orgGroupIDs := dedupeTrimmedStrings(sel.OrgGroupIDs)

	if len(agentIDs) == 0 && len(orgIDs) == 0 && len(groupIDs) == 0 && len(orgGroupIDs) == 0 {
		return nil, errors.New("at least one target (agent_ids, org_ids, group_ids, or org_group_ids) is required")
	}

	// Verify explicit agent_ids exist so typos return a clear 404/400 error.
	if len(agentIDs) > 0 {
		rows, err := s.pool.Query(ctx, `SELECT id::text FROM agents WHERE id = ANY($1::uuid[])`, agentIDs)
		if err != nil {
			return nil, fmt.Errorf("invalid agent_ids: %w", err)
		}
		found := make(map[string]bool, len(agentIDs))
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			found[id] = true
		}
		rows.Close()
		for _, want := range agentIDs {
			if !found[want] {
				return nil, fmt.Errorf("agent %s not found", want)
			}
		}
	}

	var clauses []string
	var args []any
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if len(agentIDs) > 0 {
		p := addArg(agentIDs)
		clauses = append(clauses, fmt.Sprintf("a.id = ANY(%s::uuid[])", p))
	}
	if len(orgIDs) > 0 && len(groupIDs) > 0 {
		pOrg := addArg(orgIDs)
		pGrp := addArg(groupIDs)
		clauses = append(clauses, fmt.Sprintf(`(a.org_id = ANY(%s::uuid[]) AND EXISTS (SELECT 1 FROM agent_group_memberships m WHERE m.agent_id = a.id AND m.group_id = ANY(%s::uuid[])))`, pOrg, pGrp))
	} else if len(orgIDs) > 0 {
		pOrg := addArg(orgIDs)
		clauses = append(clauses, fmt.Sprintf("a.org_id = ANY(%s::uuid[])", pOrg))
	} else if len(groupIDs) > 0 {
		pGrp := addArg(groupIDs)
		clauses = append(clauses, fmt.Sprintf("EXISTS (SELECT 1 FROM agent_group_memberships m WHERE m.agent_id = a.id AND m.group_id = ANY(%s::uuid[]))", pGrp))
	}
	if len(orgGroupIDs) > 0 {
		pOG := addArg(orgGroupIDs)
		clauses = append(clauses, fmt.Sprintf("EXISTS (SELECT 1 FROM agent_org_group_memberships om WHERE om.agent_id = a.id AND om.org_group_id = ANY(%s::uuid[]))", pOG))
	}

	sqlQuery := `
		SELECT a.id::text, a.org_id::text, COALESCE(o.name, ''), a.hostname, a.os, a.arch, a.os_version, a.agent_version,
		       a.cpu_count, a.total_ram_mb, a.active_user, a.rustdesk_id, a.cert_fingerprint, a.enrolled_at, a.last_seen_at
		FROM agents a
		LEFT JOIN organizations o ON o.id = a.org_id
		WHERE ` + strings.Join(clauses, " OR ") + `
		ORDER BY a.hostname ASC, a.id ASC
	`

	rows, err := s.pool.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Agent{}
	for rows.Next() {
		var a Agent
		var ram int64
		if err := rows.Scan(&a.ID, &a.OrgID, &a.OrgName, &a.Hostname, &a.OS, &a.Arch, &a.OSVersion, &a.AgentVersion,
			&a.CPUCount, &ram, &a.ActiveUser, &a.RustDeskID, &a.CertFingerprint, &a.EnrolledAt, &a.LastSeenAt); err != nil {
			return nil, err
		}
		a.TotalRAMMB = uint64(ram)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.hydrateAgentMemberships(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}
