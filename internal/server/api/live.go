package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/ivan/rmm/internal/server/admx"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/pkg/protocol"
)

func (s *Server) callAgentBackstage(w http.ResponseWriter, r *http.Request, agentID string, req protocol.BackstageRequest) (*protocol.BackstageResponse, bool) {
	resp, err := s.hub.CallBackstage(r.Context(), agentID, req)
	if err != nil {
		if errors.Is(err, hub.ErrAgentOffline) {
			writeErr(w, http.StatusConflict, "endpoint is currently offline; live backstage tools require an active mTLS connection")
			return nil, false
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return nil, false
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "backstage operation failed on endpoint"
		}
		writeErr(w, http.StatusBadRequest, msg)
		return nil, false
	}
	return resp, true
}

func (s *Server) handleBackstageProcesses(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if _, err := s.store.GetAgent(r.Context(), agentID); err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{Action: "process_list"})
	if !ok {
		return
	}
	procs := resp.Processes
	if procs == nil {
		procs = []protocol.ProcessInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":  agentID,
		"count":     len(procs),
		"processes": procs,
	})
}

func (s *Server) handleBackstageKillProcess(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	pidVal, err := strconv.ParseUint(r.PathValue("pid"), 10, 32)
	if err != nil || pidVal == 0 {
		writeErr(w, http.StatusBadRequest, "invalid pid")
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action: "process_kill",
		PID:    uint32(pidVal),
	})
	if !ok {
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "backstage.process_kill", "agent", ag.ID, map[string]any{
		"pid": pidVal,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pid":     pidVal,
		"message": resp.Message,
	})
}

func (s *Server) handleBackstageServices(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if _, err := s.store.GetAgent(r.Context(), agentID); err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{Action: "service_list"})
	if !ok {
		return
	}
	svcs := resp.Services
	if svcs == nil {
		svcs = []protocol.ServiceInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id": agentID,
		"count":    len(svcs),
		"services": svcs,
	})
}

func (s *Server) handleBackstageServiceAction(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	svcName := strings.TrimSpace(r.PathValue("name"))
	action := strings.ToLower(strings.TrimSpace(r.PathValue("action")))
	if svcName == "" || (action != "start" && action != "stop" && action != "restart") {
		writeErr(w, http.StatusBadRequest, "service name and valid action (start|stop|restart) are required")
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action:      "service_action",
		ServiceName: svcName,
		ServiceOp:   action,
	})
	if !ok {
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "backstage.service_"+action, "agent", ag.ID, map[string]any{
		"service_name": svcName,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"service_name": svcName,
		"action":       action,
		"message":      resp.Message,
	})
}

func (s *Server) handleBackstageFilesList(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if _, err := s.store.GetAgent(r.Context(), agentID); err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action: "fs_list",
		Path:   reqPath,
	})
	if !ok {
		return
	}
	entries := resp.Entries
	if entries == nil {
		entries = []protocol.FileEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":    agentID,
		"path":        resp.Path,
		"parent_path": resp.ParentPath,
		"entries":     entries,
	})
}

func (s *Server) handleBackstageFileDownload(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if _, err := s.store.GetAgent(r.Context(), agentID); err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if reqPath == "" {
		writeErr(w, http.StatusBadRequest, "path query parameter is required")
		return
	}
	preview := r.URL.Query().Get("preview") == "1" || strings.EqualFold(r.URL.Query().Get("preview"), "true")
	var maxBytes int64
	if preview {
		maxBytes = 256 * 1024 // 256 KiB text preview cap
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action:   "fs_read",
		Path:     reqPath,
		MaxBytes: maxBytes,
	})
	if !ok {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(resp.DataBase64)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "corrupt file payload")
		return
	}
	if preview {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":       resp.Path,
			"size_bytes": resp.SizeBytes,
			"truncated":  resp.Truncated,
			"content":    string(raw),
		})
		return
	}
	fname := path.Base(strings.ReplaceAll(resp.Path, `\`, "/"))
	if fname == "" || fname == "." || fname == "/" {
		fname = "download.bin"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(fname, `"`, "")))
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleBackstageFileUpload(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}

	var targetPath string
	var dataB64 string

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
			return
		}
		targetPath = strings.TrimSpace(r.FormValue("path"))
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "file field is required")
			return
		}
		defer func() { _ = file.Close() }()
		b, err := io.ReadAll(io.LimitReader(file, 8*1024*1024+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(b) > 8*1024*1024 {
			writeErr(w, http.StatusRequestEntityTooLarge, "file exceeds 8 MiB backstage upload limit")
			return
		}
		if targetPath == "" {
			writeErr(w, http.StatusBadRequest, "path is required")
			return
		}
		if strings.HasSuffix(targetPath, `\`) || strings.HasSuffix(targetPath, "/") {
			targetPath += hdr.Filename
		}
		dataB64 = base64.StdEncoding.EncodeToString(b)
	} else {
		var body struct {
			Path       string `json:"path"`
			DataBase64 string `json:"data_base64"`
			Content    string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		targetPath = strings.TrimSpace(body.Path)
		dataB64 = body.DataBase64
		if dataB64 == "" && body.Content != "" {
			dataB64 = base64.StdEncoding.EncodeToString([]byte(body.Content))
		}
	}
	if targetPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}

	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action:     "fs_write",
		Path:       targetPath,
		DataBase64: dataB64,
	})
	if !ok {
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "backstage.file_upload", "agent", ag.ID, map[string]any{
		"path":       resp.Path,
		"size_bytes": resp.SizeBytes,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"path":       resp.Path,
		"size_bytes": resp.SizeBytes,
		"message":    resp.Message,
	})
}

func (s *Server) handleBackstageFileMkdir(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Path) == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action: "fs_mkdir",
		Path:   strings.TrimSpace(body.Path),
	})
	if !ok {
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "backstage.file_mkdir", "agent", ag.ID, map[string]any{
		"path": resp.Path,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"path":    resp.Path,
		"message": resp.Message,
	})
}

func (s *Server) handleBackstageFileDelete(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if reqPath == "" {
		writeErr(w, http.StatusBadRequest, "path query parameter is required")
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action: "fs_delete",
		Path:   reqPath,
	})
	if !ok {
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "backstage.file_delete", "agent", ag.ID, map[string]any{
		"path": resp.Path,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"path":    resp.Path,
		"message": resp.Message,
	})
}

// handleAgentTerminalWS bridges a technician browser WebSocket directly to an interactive ConPTY/PTY shell on the agent.
func (s *Server) handleAgentTerminalWS(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !s.hub.IsConnected(agentID) {
		writeErr(w, http.StatusConflict, "endpoint is offline")
		return
	}

	shell := strings.TrimSpace(r.URL.Query().Get("shell"))
	if shell == "" {
		if ag.OS == "windows" {
			shell = "powershell"
		} else {
			shell = "bash"
		}
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 34
	}

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer func() { _ = ws.Close(websocket.StatusNormalClosure, "terminal closed") }()
	ws.SetReadLimit(1024 * 1024)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	sess, err := s.hub.OpenTerminal(ctx, agentID, shell, cols, rows)
	if err != nil {
		_ = writeWSJSON(ctx, ws, map[string]any{"type": "closed", "exit_code": -1, "error": err.Error()})
		return
	}
	defer sess.Close(context.Background())

	s.store.WriteAudit(context.Background(), ag.OrgID, "admin", "agent.terminal_open", "agent", ag.ID, map[string]any{
		"session_id": sess.ID,
		"shell":      shell,
	})

	_ = writeWSJSON(ctx, ws, map[string]any{
		"type":       "ready",
		"session_id": sess.ID,
		"shell":      shell,
		"hostname":   ag.Hostname,
	})

	// Pump agent PTY output -> browser WebSocket.
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case chunk := <-sess.OutputCh:
				if err := writeWSJSON(ctx, ws, map[string]any{
					"type": "output",
					"data": string(chunk),
				}); err != nil {
					return
				}
			case closed := <-sess.ClosedCh:
				_ = writeWSJSON(context.Background(), ws, map[string]any{
					"type":      "closed",
					"exit_code": closed.ExitCode,
					"error":     closed.Error,
				})
				return
			}
		}
	}()

	// Pump browser WebSocket input/resize -> agent PTY.
	for {
		_, raw, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "input":
			if err := sess.WriteInput(ctx, []byte(msg.Data)); err != nil {
				return
			}
		case "resize":
			_ = sess.Resize(ctx, msg.Cols, msg.Rows)
		case "close":
			return
		}
	}
}

func writeWSJSON(ctx context.Context, ws *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return ws.Write(wctx, websocket.MessageText, b)
}

func (s *Server) handleBackstageRegistryList(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !strings.EqualFold(ag.OS, "windows") {
		writeErr(w, http.StatusBadRequest, "live Windows Registry browsing is only supported on Windows endpoints")
		return
	}
	hive := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("hive")))
	if hive == "" {
		hive = "HKLM"
	}
	keyPath := strings.Trim(strings.TrimSpace(strings.ReplaceAll(r.URL.Query().Get("path"), "/", `\`)), `\`)
	wow64 := r.URL.Query().Get("wow64") == "1" || strings.EqualFold(r.URL.Query().Get("wow64"), "true")

	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action:     "reg_list",
		RegHive:    hive,
		RegKeyPath: keyPath,
		RegWow6432: wow64,
	})
	if !ok {
		return
	}
	subkeys := resp.RegSubkeys
	if subkeys == nil {
		subkeys = []protocol.RegistrySubkeyInfo{}
	}
	values := resp.RegValues
	if values == nil {
		values = []protocol.RegistryValueInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":      agentID,
		"hive":          hive,
		"path":          keyPath,
		"wow64_32":      wow64,
		"resolved_hive": resp.RegResolvedHive,
		"subkeys":       subkeys,
		"values":        values,
	})
}

func (s *Server) handleBackstageRegistryOp(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	ag, err := s.store.GetAgent(r.Context(), agentID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !strings.EqualFold(ag.OS, "windows") {
		writeErr(w, http.StatusBadRequest, "live Windows Registry editing is only supported on Windows endpoints")
		return
	}
	var rawOp protocol.RegistryOperation
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&rawOp); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}
	normOp, err := admx.NormalizeAndValidateOperation(rawOp)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, ok := s.callAgentBackstage(w, r, agentID, protocol.BackstageRequest{
		Action: "reg_op",
		RegOp:  &normOp,
	})
	if !ok {
		return
	}
	s.store.WriteAudit(r.Context(), ag.OrgID, "admin", "backstage.registry_"+normOp.Action, "agent", ag.ID, map[string]any{
		"hive":       normOp.Hive,
		"key_path":   normOp.KeyPath,
		"value_name": normOp.ValueName,
		"value_type": normOp.ValueType,
		"wow64_32":   normOp.Wow6432,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"operation": normOp,
		"message":   resp.Message,
	})
}
