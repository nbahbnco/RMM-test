package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/extinv"
)

const extInvMaxCompressedBodyBytes = 16 << 20 // 16 MiB raw wire cap

func extractIngestToken(r *http.Request) string {
	if t := strings.TrimSpace(r.PathValue("token")); t != "" {
		return t
	}
	if t := strings.TrimSpace(r.Header.Get("X-RMM-Token")); t != "" {
		return t
	}
	if authHdr := strings.TrimSpace(r.Header.Get("Authorization")); len(authHdr) > 7 && strings.EqualFold(authHdr[:7], "Bearer ") {
		return strings.TrimSpace(authHdr[7:])
	}
	if t := strings.TrimSpace(r.URL.Query().Get("token")); t != "" {
		return t
	}
	return ""
}

func (s *Server) authenticateIngestToken(w http.ResponseWriter, r *http.Request) *db.EnrollmentToken {
	rawTok := extractIngestToken(r)
	if rawTok == "" {
		writeErr(w, http.StatusUnauthorized, "enrollment token required (path, X-RMM-Token, Bearer, or ?token=)")
		return nil
	}
	tok, err := s.store.GetActiveEnrollmentToken(r.Context(), rawTok)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return nil
	}
	return tok
}

func readAndDecompressIngestBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, extInvMaxCompressedBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "failed to read inventory payload: "+err.Error())
		return nil, false
	}
	data, err := extinv.DecompressPayload(raw, r.Header.Get("Content-Encoding"), r.Header.Get("Content-Type"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to decompress inventory payload: "+err.Error())
		return nil, false
	}
	return data, true
}

// POST /api/v1/inventory/ingest/glpi and /api/v1/inventory/ingest/glpi/{token}
func (s *Server) handleIngestGLPI(w http.ResponseWriter, r *http.Request) {
	tok := s.authenticateIngestToken(w, r)
	if tok == nil {
		return
	}
	data, ok := readAndDecompressIngestBody(w, r)
	if !ok {
		return
	}

	action, asset, err := extinv.ParseGLPIJSON(data)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if asset == nil {
		// GLPI "contact" handshake or unsupported auxiliary action
		if action == "contact" {
			writeJSON(w, http.StatusOK, map[string]any{
				"expiration": 24,
				"status":     "ok",
				"tasks": map[string]any{
					"inventory": map[string]any{
						"frequency": 24,
					},
				},
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "action": action})
		return
	}

	saved, err := s.store.UpsertExternalInventoryAsset(r.Context(), tok.OrgID, asset)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), tok.OrgID, "glpi-agent:"+saved.DeviceID, "inventory.glpi_ingested", "external_asset", saved.ID, map[string]any{
		"hostname":       saved.Hostname,
		"serial_number":  saved.SerialNumber,
		"linked_agent":   saved.AgentID,
		"monitor_count":  saved.MonitorCount,
		"memory_count":   saved.MemoryCount,
		"storage_count":  saved.StorageCount,
		"software_count": saved.SoftwareCount,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"id":             saved.ID,
		"org_id":         saved.OrgID,
		"agent_id":       saved.AgentID,
		"source":         saved.Source,
		"hostname":       saved.Hostname,
		"monitor_count":  saved.MonitorCount,
		"memory_count":   saved.MemoryCount,
		"storage_count":  saved.StorageCount,
		"printer_count":  saved.PrinterCount,
		"battery_count":  saved.BatteryCount,
		"software_count": saved.SoftwareCount,
	})
}

// POST /ocsinventory, /ocsinventory/{token}, /api/v1/inventory/ingest/ocs, /api/v1/inventory/ingest/ocs/{token}
func (s *Server) handleIngestOCS(w http.ResponseWriter, r *http.Request) {
	tok := s.authenticateIngestToken(w, r)
	if tok == nil {
		return
	}
	data, ok := readAndDecompressIngestBody(w, r)
	if !ok {
		return
	}

	query, asset, err := extinv.ParseOCSXML(data)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if query == "PROLOG" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(extinv.BuildOCSPrologResponse(24))
		return
	}
	if asset == nil {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(extinv.BuildOCSAccountUpdateResponse())
		return
	}

	saved, err := s.store.UpsertExternalInventoryAsset(r.Context(), tok.OrgID, asset)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), tok.OrgID, "ocs-agent:"+saved.DeviceID, "inventory.ocs_ingested", "external_asset", saved.ID, map[string]any{
		"hostname":       saved.Hostname,
		"serial_number":  saved.SerialNumber,
		"linked_agent":   saved.AgentID,
		"monitor_count":  saved.MonitorCount,
		"memory_count":   saved.MemoryCount,
		"storage_count":  saved.StorageCount,
		"software_count": saved.SoftwareCount,
	})
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("X-RMM-Asset-ID", saved.ID)
	if saved.AgentID != "" {
		w.Header().Set("X-RMM-Agent-ID", saved.AgentID)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(extinv.BuildOCSAccountUpdateResponse())
}

// GET /api/v1/inventory/external
func (s *Server) handleListExternalInventory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	orgFilter := q.Get("org_id")
	if orgFilter != "" && !reqCanAccessOrg(r, orgFilter) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	list, err := s.store.ListExternalInventoryAssets(r.Context(), orgFilter, q.Get("source"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.ExternalInventoryAsset, 0, len(list))
	for _, item := range list {
		if reqCanAccessOrg(r, item.OrgID) {
			scoped = append(scoped, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": scoped})
}

// GET /api/v1/inventory/external/{id}
func (s *Server) handleGetExternalInventoryAsset(w http.ResponseWriter, r *http.Request) {
	item, err := s.store.GetExternalInventoryAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "external inventory asset not found")
		return
	}
	if !reqCanAccessOrg(r, item.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// DELETE /api/v1/inventory/external/{id}
func (s *Server) handleDeleteExternalInventoryAsset(w http.ResponseWriter, r *http.Request) {
	item, err := s.store.GetExternalInventoryAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "external inventory asset not found")
		return
	}
	if !reqCanAccessOrg(r, item.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	if err := s.store.DeleteExternalInventoryAsset(r.Context(), item.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), item.OrgID, s.actorFromReq(r), "inventory.external_deleted", "external_asset", item.ID, map[string]any{
		"source":    item.Source,
		"device_id": item.DeviceID,
		"hostname":  item.Hostname,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
