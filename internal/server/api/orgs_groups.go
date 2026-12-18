package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ivan/rmm/internal/server/db"
	"github.com/jackc/pgx/v5"
)

// ---- Organizations (Businesses) ----

func (s *Server) handleListOrganizations(w http.ResponseWriter, r *http.Request) {
	orgs, err := s.store.ListOrganizations(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	filtered := make([]db.Organization, 0, len(orgs))
	for _, o := range orgs {
		if reqCanAccessOrg(r, o.ID) {
			filtered = append(filtered, o)
		}
	}
	writeJSON(w, http.StatusOK, filtered)
}

func (s *Server) handleGetOrganization(w http.ResponseWriter, r *http.Request) {
	org, err := s.store.GetOrganization(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "organization not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !reqCanAccessOrg(r, org.ID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	writeJSON(w, http.StatusOK, org)
}

func (s *Server) handleCreateOrganization(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         string `json:"name"`
		Slug         string `json:"slug"`
		Description  string `json:"description"`
		ContactEmail string `json:"contact_email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	org, err := s.store.CreateOrganization(r.Context(), body.Name, body.Slug, body.Description, body.ContactEmail)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), org.ID, "admin", "organization.create", "organization", org.ID, map[string]any{
		"name": org.Name,
		"slug": org.Slug,
	})
	writeJSON(w, http.StatusCreated, org)
}

func (s *Server) handleUpdateOrganization(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name         string `json:"name"`
		Slug         string `json:"slug"`
		Description  string `json:"description"`
		ContactEmail string `json:"contact_email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	org, err := s.store.UpdateOrganization(r.Context(), id, body.Name, body.Slug, body.Description, body.ContactEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "organization not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), org.ID, "admin", "organization.update", "organization", org.ID, map[string]any{
		"name": org.Name,
		"slug": org.Slug,
	})
	writeJSON(w, http.StatusOK, org)
}

func (s *Server) handleDeleteOrganization(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteOrganization(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "organization not found")
			return
		}
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "organization.delete", "organization", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleListOrganizationGroups(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("id")
	if _, err := s.store.GetOrganization(r.Context(), orgID); err != nil {
		writeErr(w, http.StatusNotFound, "organization not found")
		return
	}
	groups, err := s.store.ListOrgGroups(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

// ---- Global Computer Groups (Types of Computer) ----

func (s *Server) handleListComputerGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.store.ListComputerGroups(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleCreateComputerGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	g, err := s.store.CreateComputerGroup(r.Context(), body.Name, body.Slug, body.Description, body.Color)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "group.create", "computer_group", g.ID, map[string]any{
		"name": g.Name,
		"slug": g.Slug,
	})
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleUpdateComputerGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	g, err := s.store.UpdateComputerGroup(r.Context(), id, body.Name, body.Slug, body.Description, body.Color)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "computer group not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "group.update", "computer_group", g.ID, map[string]any{
		"name": g.Name,
		"slug": g.Slug,
	})
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleDeleteComputerGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteComputerGroup(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeErr(w, http.StatusNotFound, "computer group not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "group.delete", "computer_group", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

// ---- Org Groups (Types of Computer Inside an Organization) ----

func (s *Server) handleListOrgGroups(w http.ResponseWriter, r *http.Request) {
	orgID := strings.TrimSpace(r.URL.Query().Get("org_id"))
	groups, err := s.store.ListOrgGroups(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleCreateOrgGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OrgID       string `json:"org_id"`
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.OrgID) == "" {
		body.OrgID = s.defaultOrg
	}
	og, err := s.store.CreateOrgGroup(r.Context(), body.OrgID, body.Name, body.Slug, body.Description, body.Color)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), og.OrgID, "admin", "org_group.create", "org_group", og.ID, map[string]any{
		"org_id": og.OrgID,
		"name":   og.Name,
		"slug":   og.Slug,
	})
	writeJSON(w, http.StatusCreated, og)
}

func (s *Server) handleUpdateOrgGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	og, err := s.store.UpdateOrgGroup(r.Context(), id, body.Name, body.Slug, body.Description, body.Color)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "org group not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), og.OrgID, "admin", "org_group.update", "org_group", og.ID, map[string]any{
		"org_id": og.OrgID,
		"name":   og.Name,
		"slug":   og.Slug,
	})
	writeJSON(w, http.StatusOK, og)
}

func (s *Server) handleDeleteOrgGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteOrgGroup(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeErr(w, http.StatusNotFound, "org group not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "org_group.delete", "org_group", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

// ---- Endpoint Classification & Token Revocation ----

func (s *Server) handleUpdateAgentClassification(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	var body struct {
		OrgID       *string   `json:"org_id"`
		GroupIDs    *[]string `json:"group_ids"`
		OrgGroupIDs *[]string `json:"org_group_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ag, err := s.store.UpdateAgentClassification(r.Context(), agentID, body.OrgID, body.GroupIDs, body.OrgGroupIDs)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "agent not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	onlineMap, _ := s.vk.OnlineSet(r.Context(), []string{ag.ID})
	ag.Online = onlineMap[ag.ID] || s.hub.IsConnected(ag.ID)

	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "agent.classify", "agent", ag.ID, map[string]any{
		"org_id":     ag.OrgID,
		"org_name":   ag.OrgName,
		"groups":     ag.GroupSlugsCSV(),
		"org_groups": ag.OrgGroupSlugsCSV(),
	})
	writeJSON(w, http.StatusOK, ag)
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	revoked, err := s.store.RevokeEnrollmentToken(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !revoked {
		writeErr(w, http.StatusNotFound, "enrollment token not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "token.revoke", "enrollment_token", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"revoked": id})
}

// ---- Shared Target Resolution Helper ----

func (s *Server) resolveTargetAgents(ctx context.Context, sel db.TargetSelector, requireWindows bool) ([]db.Agent, int, error) {
	if sel.Empty() {
		return nil, http.StatusBadRequest, errors.New("at least one target (agent_ids, org_ids, group_ids, or org_group_ids) is required")
	}
	agents, err := s.store.ResolveTargetAgents(ctx, sel)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, http.StatusNotFound, err
		}
		return nil, http.StatusBadRequest, err
	}
	if len(agents) == 0 {
		return nil, http.StatusBadRequest, errors.New("target selector matched 0 endpoints")
	}
	if requireWindows {
		// If explicit agent_ids were provided and one is non-Windows, fail clearly;
		// if targeting by org/group/org_group, filter to Windows endpoints and error only if 0 Windows hosts match.
		explicitOnly := len(sel.AgentIDs) > 0 && len(sel.OrgIDs) == 0 && len(sel.GroupIDs) == 0 && len(sel.OrgGroupIDs) == 0
		winAgents := make([]db.Agent, 0, len(agents))
		for _, ag := range agents {
			if strings.ToLower(ag.OS) != "windows" {
				if explicitOnly {
					return nil, http.StatusBadRequest, fmt.Errorf("agent %s (%s) is not a Windows endpoint", ag.Hostname, ag.OS)
				}
				continue
			}
			winAgents = append(winAgents, ag)
		}
		if len(winAgents) == 0 {
			return nil, http.StatusBadRequest, errors.New("target selector matched 0 Windows endpoints")
		}
		agents = winAgents
	}
	return agents, http.StatusOK, nil
}
