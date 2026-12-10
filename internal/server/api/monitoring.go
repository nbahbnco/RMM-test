package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

type scanInventoryReq struct {
	AgentIDs        []string `json:"agent_ids"`
	OrgIDs          []string `json:"org_ids,omitempty"`
	GroupIDs        []string `json:"group_ids,omitempty"`
	OrgGroupIDs     []string `json:"org_group_ids,omitempty"`
	IncludeSoftware *bool    `json:"include_software,omitempty"`
	IncludeServices *bool    `json:"include_services,omitempty"`
	IncludeEvents   *bool    `json:"include_events,omitempty"`
}

// handleInventoryOverview returns fleet-wide hardware, security posture, open alert KPIs, and per-endpoint summaries with live Valkey telemetry.
func (s *Server) handleInventoryOverview(w http.ResponseWriter, r *http.Request) {
	endpoints, err := s.store.ListAgentInventorySummaries(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	agentIDs := make([]string, len(endpoints))
	for i := range endpoints {
		agentIDs[i] = endpoints[i].AgentID
	}
	teleMap, _ := s.vk.GetLatestTelemetryMap(r.Context(), agentIDs)

	alerts, _ := s.store.ListMonitorAlerts(r.Context(), "active", "", "")
	var openAlerts, criticalAlerts int
	for _, a := range alerts {
		openAlerts++
		if a.Severity == "critical" {
			criticalAlerts++
		}
	}

	var (
		onlineHosts          int
		scannedHosts         int
		defenderHealthyHosts int
		bitlockerEncHosts    int
		domainOrEntraHosts   int
		lowDiskHosts         int
	)

	for i := range endpoints {
		online := s.hub.IsConnected(endpoints[i].AgentID)
		endpoints[i].AgentOnline = online
		if online {
			onlineHosts++
		}
		if t, ok := teleMap[endpoints[i].AgentID]; ok && t != nil {
			endpoints[i].LiveTelemetry = t
			if len(t.Disks) > 0 {
				low := t.Disks[0].FreePercent
				for _, d := range t.Disks[1:] {
					if d.FreePercent < low {
						low = d.FreePercent
					}
				}
				endpoints[i].LowestDiskFreePct = low
			}
		}
		if endpoints[i].HasInventory {
			scannedHosts++
			if endpoints[i].DefenderEnabled && endpoints[i].RealtimeProt {
				defenderHealthyHosts++
			}
			if endpoints[i].BitLockerEnc {
				bitlockerEncHosts++
			}
			if endpoints[i].DomainJoined || endpoints[i].EntraJoined {
				domainOrEntraHosts++
			}
		}
		if (endpoints[i].HasInventory || endpoints[i].LiveTelemetry != nil) && endpoints[i].LowestDiskFreePct < 15.0 {
			lowDiskHosts++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_hosts":               len(endpoints),
		"online_hosts":              onlineHosts,
		"scanned_hosts":             scannedHosts,
		"defender_healthy_hosts":    defenderHealthyHosts,
		"bitlocker_encrypted_hosts": bitlockerEncHosts,
		"domain_or_entra_hosts":     domainOrEntraHosts,
		"low_disk_hosts":            lowDiskHosts,
		"open_alerts":               openAlerts,
		"critical_alerts":           criticalAlerts,
		"endpoints":                 endpoints,
	})
}

// handleAgentInventory returns full hardware, disks, security posture, installed software, services, events, live telemetry series, and alerts for one endpoint.
func (s *Server) handleAgentInventory(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	inv, err := s.store.GetAgentInventory(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	inv.AgentOnline = s.hub.IsConnected(agentID)

	series, _ := s.vk.GetTelemetrySeries(r.Context(), agentID)
	if series == nil {
		series = []protocol.TelemetryPayload{}
	}
	if len(series) > 0 {
		last := series[len(series)-1]
		inv.LiveTelemetry = &last
	}

	alerts, _ := s.store.ListMonitorAlerts(r.Context(), "all", agentID, "")
	if alerts == nil {
		alerts = []db.MonitorAlert{}
	}
	for i := range alerts {
		alerts[i].AgentOnline = inv.AgentOnline
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"inventory":        inv,
		"telemetry_series": series,
		"alerts":           alerts,
	})
}

// handleScanInventory dispatches on-demand hardware/security/software/service inventory scan jobs.
func (s *Server) handleScanInventory(w http.ResponseWriter, r *http.Request) {
	var req scanInventoryReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	agents, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
		AgentIDs:    req.AgentIDs,
		OrgIDs:      req.OrgIDs,
		GroupIDs:    req.GroupIDs,
		OrgGroupIDs: req.OrgGroupIDs,
	}, false)
	if err != nil {
		writeErr(w, statusCode, err.Error())
		return
	}

	incSw := true
	if req.IncludeSoftware != nil {
		incSw = *req.IncludeSoftware
	}
	incSvc := true
	if req.IncludeServices != nil {
		incSvc = *req.IncludeServices
	}
	incEvt := true
	if req.IncludeEvents != nil {
		incEvt = *req.IncludeEvents
	}

	createdJobs := make([]db.Job, 0, len(agents))
	for _, ag := range agents {
		jobID := uuid.NewString()
		invReq := protocol.InventoryJobPayload{
			IncludeSoftware: incSw,
			IncludeServices: incSvc,
			IncludeEvents:   incEvt,
			TimeoutSeconds:  90,
		}
		disp := protocol.JobDispatch{
			JobID:     jobID,
			Kind:      protocol.JobKindInventory,
			IssuedAt:  time.Now().UTC(),
			Inventory: &invReq,
		}
		raw, _ := json.Marshal(disp)
		j := db.Job{
			ID:      jobID,
			OrgID:   ag.OrgID,
			AgentID: ag.ID,
			Kind:    string(protocol.JobKindInventory),
			Summary: "Asset Inventory & Security Posture Scan",
			Payload: raw,
		}
		if err := s.store.CreateJob(r.Context(), &j); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = s.hub.DispatchJob(r.Context(), &j)
		s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "inventory.scan", "agent", ag.ID, map[string]any{
			"job_id": j.ID,
		})
		createdJobs = append(createdJobs, j)
	}

	writeJSON(w, http.StatusCreated, map[string]any{"jobs": createdJobs})
}

func (s *Server) handleListMonitorRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListMonitorRules(r.Context(), false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleCreateMonitorRule(w http.ResponseWriter, r *http.Request) {
	var body db.MonitorRule
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.store.CreateMonitorRule(r.Context(), body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), created.OrgID, "admin", "monitor.rule_create", "monitor_rule", created.ID, map[string]any{
		"name":             created.Name,
		"metric_type":      created.MetricType,
		"remediation_type": created.RemediationType,
	})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateMonitorRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body db.MonitorRule
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.store.UpdateMonitorRule(r.Context(), id, body)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "monitor rule not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), updated.OrgID, "admin", "monitor.rule_update", "monitor_rule", updated.ID, map[string]any{
		"name":    updated.Name,
		"enabled": updated.Enabled,
	})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteMonitorRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteMonitorRule(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "monitor rule not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), "", "admin", "monitor.rule_delete", "monitor_rule", id, nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleListMonitorAlerts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	alerts, err := s.store.ListMonitorAlerts(r.Context(), q.Get("status"), q.Get("agent_id"), q.Get("severity"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range alerts {
		alerts[i].AgentOnline = s.hub.IsConnected(alerts[i].AgentID)
	}
	writeJSON(w, http.StatusOK, alerts)
}

func (s *Server) handleAcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, err := s.store.AcknowledgeAlert(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "alert not found")
		return
	}
	a.AgentOnline = s.hub.IsConnected(a.AgentID)
	s.store.WriteAudit(r.Context(), a.OrgID, "admin", "monitor.alert_ack", "monitor_alert", a.ID, nil)
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleResolveAlert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, err := s.store.ResolveAlert(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "alert not found")
		return
	}
	a.AgentOnline = s.hub.IsConnected(a.AgentID)
	s.store.WriteAudit(r.Context(), a.OrgID, "admin", "monitor.alert_resolve", "monitor_alert", a.ID, nil)
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleRemediateAlert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, err := s.store.GetMonitorAlert(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "alert not found")
		return
	}
	if a.RuleID == "" {
		writeErr(w, http.StatusBadRequest, "alert has no associated monitor rule")
		return
	}
	rule, err := s.store.GetMonitorRule(r.Context(), a.RuleID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "monitor rule not found")
		return
	}
	if rule.RemediationType == "none" {
		writeErr(w, http.StatusBadRequest, "monitor rule does not have an auto-remediation action configured")
		return
	}
	ag, err := s.store.GetAgent(r.Context(), a.AgentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	jobID, err := s.hub.ExecuteRemediation(r.Context(), ag, *rule, a, a.MetricValue)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, _ := s.store.GetMonitorAlert(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{
		"alert":  updated,
		"job_id": jobID,
	})
}
