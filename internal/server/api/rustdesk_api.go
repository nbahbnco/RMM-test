package api

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/valkey"
)

const (
	rustdeskAuditMaxBodyBytes = 64 << 10 // 64 KiB cap for public client audit webhooks
	rustdeskABGuid            = "rmm-fleet"
	rustdeskABName            = "RMM Fleet"
	rustdeskABReadOnlyMsg     = "address book is read-only (managed by RMM server)"
	rustdeskDefaultTagColor   = uint32(0xFF0F62FE) // IBM Carbon Blue 60
)

type rustdeskUserResp struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Note    string `json:"note"`
	Status  int    `json:"status"`
	IsAdmin bool   `json:"is_admin"`
}

type rustdeskABPeer struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Hostname string   `json:"hostname"`
	Alias    string   `json:"alias"`
	Platform string   `json:"platform"`
	Tags     []string `json:"tags"`
	Hash     string   `json:"hash"`
	Note     string   `json:"note,omitempty"`
}

type rustdeskABTag struct {
	Name  string `json:"name"`
	Color uint32 `json:"color"`
}

func formatRustDeskUser(sess *valkey.SessionRecord) rustdeskUserResp {
	name := strings.TrimSpace(sess.DisplayName)
	if name == "" {
		name = sess.Email
	}
	return rustdeskUserResp{
		Name:    name,
		Email:   sess.Email,
		Note:    sess.Role,
		Status:  1,
		IsAdmin: sess.Role == "admin",
	}
}

func isRustDeskReadOnlyQuery(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p := r.URL.Path
	return p == "/api/ab/settings" ||
		p == "/api/ab/shared/profiles" ||
		p == "/api/ab/get" ||
		strings.HasPrefix(p, "/api/ab/tags/")
}

// --- Tier 1: Client Connection & File Transfer Audit + Instant OTP Scrub on Disconnect ---

type rustdeskConnAuditReq struct {
	ID             string          `json:"id"`
	UUID           string          `json:"uuid"`
	IP             string          `json:"ip"`
	SessionID      json.RawMessage `json:"session_id"`
	ConnID         json.RawMessage `json:"conn_id"`
	Type           int             `json:"type"`
	Action         string          `json:"action"`
	IsFileTransfer bool            `json:"is_file_transfer"`
	Note           string          `json:"note"`
	Name           string          `json:"name"`
	Peer           json.RawMessage `json:"peer"`
}

type rustdeskFileAuditReq struct {
	ID     string `json:"id"`
	IP     string `json:"ip"`
	PeerID string `json:"peer_id"`
	Type   int    `json:"type"`
	Path   string `json:"path"`
	Info   string `json:"info"`
	IsFile bool   `json:"is_file"`
	UUID   string `json:"uuid"`
}

func extractRawScalar(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return strings.TrimSpace(str)
	}
	return s
}

func extractPeerIDFromTuple(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return strings.TrimSpace(arr[0])
	}
	var obj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.ID)
	}
	return ""
}

func rustdeskConnTypeLabel(t int, isFile bool) string {
	if isFile {
		return "file_transfer"
	}
	switch t {
	case 0:
		return "remote_desktop"
	case 1:
		return "file_transfer"
	case 2:
		return "port_forward"
	case 3:
		return "view_camera"
	case 4:
		return "terminal"
	default:
		return fmt.Sprintf("type_%d", t)
	}
}

// POST /api/audit/conn (public RustDesk client webhook)
func (s *Server) handleRustDeskAuditConn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, rustdeskAuditMaxBodyBytes)
	var req rustdeskConnAuditReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid audit payload")
		return
	}

	peerID := strings.TrimSpace(req.ID)
	if peerID == "" {
		peerID = extractPeerIDFromTuple(req.Peer)
	}
	actionNorm := strings.ToLower(strings.TrimSpace(req.Action))
	if actionNorm == "" {
		actionNorm = "new"
	}
	switch actionNorm {
	case "new", "close", "update":
	default:
		actionNorm = "event"
	}

	orgID := s.defaultOrg
	targetType := "rustdesk_peer"
	targetID := peerID
	var ag *db.Agent
	if s.store != nil && peerID != "" {
		if found, err := s.store.GetAgentByRustDeskID(r.Context(), peerID); err == nil && found != nil {
			ag = found
			orgID = found.OrgID
			targetType = "agent"
			targetID = found.ID
		}
	}

	actor := "rustdesk-client"
	if ip := strings.TrimSpace(req.IP); ip != "" {
		actor = "rustdesk:" + ip
	} else if r.RemoteAddr != "" {
		actor = "rustdesk:" + r.RemoteAddr
	}

	scrubTriggered := false
	// On session close, atomically cancel any active JIT OTP timer for the matched agent.
	// Only trigger an immediate OTP scrub when Cancel() returns true so spoofed/unsolicited
	// close webhooks for idle endpoints cannot spam jobs and duplicate close events scrub once.
	if actionNorm == "close" && ag != nil && s.rdScrub != nil {
		if s.rdScrub.Cancel(ag.ID) {
			scrubTriggered = true
			if s.hub != nil && s.pki != nil && s.store != nil {
				agentCopy := *ag
				go func() {
					scrubCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					if jobID, err := s.dispatchRustDeskOTPScrub(scrubCtx, &agentCopy, "system:rustdesk-disconnect", "session_closed"); err != nil {
						if s.logger != nil {
							s.logger.Warn("failed to scrub RustDesk OTP on session close", "agent_id", agentCopy.ID, "peer_id", peerID, "err", err)
						}
					} else if s.logger != nil {
						s.logger.Info("scrubbed RustDesk OTP on session close", "agent_id", agentCopy.ID, "peer_id", peerID, "job_id", jobID)
					}
				}()
			}
		}
	}

	if s.store != nil {
		details := map[string]any{
			"peer_id":         peerID,
			"uuid":            strings.TrimSpace(req.UUID),
			"session_id":      extractRawScalar(req.SessionID),
			"conn_id":         extractRawScalar(req.ConnID),
			"ip":              strings.TrimSpace(req.IP),
			"conn_type":       rustdeskConnTypeLabel(req.Type, req.IsFileTransfer),
			"action":          actionNorm,
			"note":            strings.TrimSpace(req.Note),
			"scrub_triggered": scrubTriggered,
			"remote_addr":     r.RemoteAddr,
		}
		if name := strings.TrimSpace(req.Name); name != "" {
			details["name"] = name
		}
		s.store.WriteAudit(r.Context(), orgID, actor, "rustdesk.conn_"+actionNorm, targetType, targetID, details)
	}

	writeJSON(w, http.StatusOK, map[string]any{})
}

// POST /api/audit/file (public RustDesk client webhook)
func (s *Server) handleRustDeskAuditFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, rustdeskAuditMaxBodyBytes)
	var req rustdeskFileAuditReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid audit payload")
		return
	}

	peerID := strings.TrimSpace(req.ID)
	if peerID == "" {
		peerID = strings.TrimSpace(req.PeerID)
	}
	orgID := s.defaultOrg
	targetType := "rustdesk_peer"
	targetID := peerID
	if s.store != nil && peerID != "" {
		if found, err := s.store.GetAgentByRustDeskID(r.Context(), peerID); err == nil && found != nil {
			orgID = found.OrgID
			targetType = "agent"
			targetID = found.ID
		}
	}

	direction := "send"
	if req.Type == 1 {
		direction = "receive"
	}
	actor := "rustdesk-client"
	if ip := strings.TrimSpace(req.IP); ip != "" {
		actor = "rustdesk:" + ip
	} else if r.RemoteAddr != "" {
		actor = "rustdesk:" + r.RemoteAddr
	}

	if s.store != nil {
		s.store.WriteAudit(r.Context(), orgID, actor, "rustdesk.file_transfer", targetType, targetID, map[string]any{
			"peer_id":     peerID,
			"counterpart": strings.TrimSpace(req.PeerID),
			"uuid":        strings.TrimSpace(req.UUID),
			"ip":          strings.TrimSpace(req.IP),
			"direction":   direction,
			"path":        strings.TrimSpace(req.Path),
			"info":        strings.TrimSpace(req.Info),
			"is_file":     req.IsFile,
			"remote_addr": r.RemoteAddr,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{})
}

// --- Tier 2: RustDesk Client Auth & Read-Only RBAC Address Book ---

// GET /api/login-options (public)
// Advertises enabled console OIDC providers in RustDesk's common-oidc format so
// desktop/mobile clients can pass through corporate SSO even when local login is disabled.
func (s *Server) handleRustDeskLoginOptions(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	providers, err := s.store.ListOIDCProviders(r.Context(), true)
	if err != nil || len(providers) == 0 {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	type rdOIDCOption struct {
		Name string `json:"name"`
		Op   string `json:"op"`
	}
	opts := make([]rdOIDCOption, 0, len(providers))
	for _, p := range providers {
		opts = append(opts, rdOIDCOption{
			Name: p.Name,
			Op:   p.Slug,
		})
	}
	raw, err := json.Marshal(opts)
	if err != nil {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	writeJSON(w, http.StatusOK, []string{"common-oidc/" + string(raw)})
}

// POST /api/oidc/auth (public)
// Initiates an OIDC Authorization Code + PKCE S256 flow for a RustDesk client,
// reusing the control plane's existing /api/v1/auth/oidc/callback redirect URI.
func (s *Server) handleRustDeskOIDCAuth(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Op   string `json:"op"`
		ID   string `json:"id"`
		UUID string `json:"uuid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	op := strings.TrimSpace(req.Op)
	var prov *db.OIDCProvider
	var err error
	if op != "" {
		prov, err = s.store.GetOIDCProviderBySlug(r.Context(), op)
		if err != nil {
			prov, err = s.store.GetOIDCProvider(r.Context(), op)
		}
	} else {
		providers, lerr := s.store.ListOIDCProviders(r.Context(), true)
		if lerr != nil || len(providers) == 0 {
			writeErr(w, http.StatusNotFound, "no enabled OIDC provider configured")
			return
		}
		prov = &providers[0]
	}
	if err != nil || prov == nil || !prov.Enabled {
		writeErr(w, http.StatusNotFound, "OIDC provider not found or disabled")
		return
	}

	doc, err := s.oidc.Discover(r.Context(), prov.IssuerURL, false)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "OIDC discovery failed: "+err.Error())
		return
	}
	state, err := auth.RandomToken(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate OIDC state")
		return
	}
	nonce, err := auth.RandomToken(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate OIDC nonce")
		return
	}
	verifier, err := auth.RandomToken(32)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate PKCE verifier")
		return
	}
	rdCode, err := auth.RandomToken(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate RustDesk OIDC correlation code")
		return
	}

	redirectURI := strings.TrimSpace(prov.RedirectURL)
	if redirectURI == "" {
		redirectURI = requestBaseURL(r) + "/api/v1/auth/oidc/callback"
	}

	if err := s.vk.SaveRustDeskOIDCResult(r.Context(), rdCode, valkey.RustDeskOIDCResult{
		Status:    "pending",
		CreatedAt: time.Now().UTC(),
	}, 5*time.Minute); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to persist OIDC handoff state")
		return
	}
	if err := s.vk.SaveOIDCState(r.Context(), valkey.OIDCAuthState{
		State:            state,
		Nonce:            nonce,
		CodeVerifier:     verifier,
		ProviderID:       prov.ID,
		RedirectURI:      redirectURI,
		RustDeskCode:     rdCode,
		RustDeskClientID: strings.TrimSpace(req.ID),
		CreatedAt:        time.Now().UTC(),
	}, 10*time.Minute); err != nil {
		_ = s.vk.DeleteRustDeskOIDCResult(r.Context(), rdCode)
		writeErr(w, http.StatusInternalServerError, "failed to save OIDC state")
		return
	}

	authURL, err := s.oidc.BuildAuthURL(doc, toAuthProviderConfig(*prov), redirectURI, state, nonce, verifier)
	if err != nil {
		_ = s.vk.DeleteRustDeskOIDCResult(r.Context(), rdCode)
		writeErr(w, http.StatusInternalServerError, "failed to build authorization URL: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": rdCode,
		"url":  authURL,
	})
}

// GET /api/oidc/auth-query?code=... (public polling endpoint for RustDesk client)
func (s *Server) handleRustDeskOIDCAuthQuery(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		writeErr(w, http.StatusBadRequest, "code is required")
		return
	}
	if s.vk == nil {
		writeErr(w, http.StatusServiceUnavailable, "session store unavailable")
		return
	}
	res, err := s.vk.GetRustDeskOIDCResult(r.Context(), code)
	if err != nil || res == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"error": "No authed oidc is found",
		})
		return
	}
	switch res.Status {
	case "pending":
		writeJSON(w, http.StatusOK, map[string]any{
			"error": "No authed oidc is found",
		})
	case "ready":
		_ = s.vk.DeleteRustDeskOIDCResult(r.Context(), code)
		if res.User == nil || res.AccessToken == "" {
			writeErr(w, http.StatusInternalServerError, "invalid completed OIDC session")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"type":         "access_token",
			"access_token": res.AccessToken,
			"user":         formatRustDeskUser(res.User),
		})
	case "error":
		_ = s.vk.DeleteRustDeskOIDCResult(r.Context(), code)
		msg := res.Error
		if msg == "" {
			msg = "OIDC authentication failed"
		}
		writeErr(w, http.StatusUnauthorized, msg)
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"error": "No authed oidc is found",
		})
	}
}

func renderRustDeskOIDCResultPage(w http.ResponseWriter, ok bool, message string) {
	title := "Sign-in complete"
	accent := "#0f62fe"
	if !ok {
		title = "Sign-in failed"
		accent = "#da1e28"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
	}
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>RMM Console — %s</title>
  <style>
    body { margin: 0; font-family: "IBM Plex Sans", system-ui, sans-serif; background: #161616; color: #f4f4f4; display: grid; place-items: center; min-height: 100vh; }
    .card { max-width: 440px; padding: 2rem; background: #262626; border-top: 3px solid %s; }
    h1 { margin: 0 0 0.75rem; font-size: 1.25rem; font-weight: 500; }
    p { margin: 0; color: #c6c6c6; line-height: 1.5; font-size: 0.9375rem; }
  </style>
</head>
<body>
  <div class="card">
    <h1>%s</h1>
    <p>%s</p>
  </div>
</body>
</html>`, html.EscapeString(title), accent, html.EscapeString(title), html.EscapeString(message))
}

// POST /api/login (public)
func (s *Server) handleRustDeskLogin(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !settings.AllowLocalLogin {
		writeErr(w, http.StatusForbidden, "local password login is disabled on this server")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		ID       string `json:"id"`
		UUID     string `json:"uuid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Username))
	if email == "" || req.Password == "" {
		writeErr(w, http.StatusBadRequest, "username and password are required")
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil || !user.Enabled || user.AuthSource != "local" || !auth.VerifyPassword(req.Password, user.PasswordHash) {
		s.store.WriteAudit(r.Context(), s.defaultOrg, email, "auth.rustdesk_login_failed", "user", email, map[string]any{
			"remote_addr": r.RemoteAddr,
			"client_id":   strings.TrimSpace(req.ID),
		})
		writeErr(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	rawToken, err := auth.RandomToken(32)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate session token")
		return
	}
	ttl := time.Duration(settings.SessionTTLHours) * time.Hour
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	now := time.Now().UTC()
	sess := valkey.SessionRecord{
		UserID:        user.ID,
		Email:         user.Email,
		DisplayName:   user.DisplayName,
		Role:          user.Role,
		AuthSource:    "local",
		AllowedOrgIDs: user.AllowedOrgIDs,
		CreatedAt:     now,
		ExpiresAt:     now.Add(ttl),
	}
	if err := s.vk.SaveSession(r.Context(), rawToken, sess, ttl); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to persist session")
		return
	}
	s.store.TouchUserLogin(r.Context(), user.ID)
	s.store.WriteAudit(r.Context(), s.defaultOrg, user.Email, "auth.rustdesk_login", "user", user.ID, map[string]any{
		"role":        user.Role,
		"remote_addr": r.RemoteAddr,
		"client_id":   strings.TrimSpace(req.ID),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"type":         "access_token",
		"access_token": rawToken,
		"user":         formatRustDeskUser(&sess),
	})
}

// POST /api/logout (public)
func (s *Server) handleRustDeskLogout(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	if tok := extractSessionToken(r); tok != "" && s.vk != nil {
		_ = s.vk.DeleteSession(r.Context(), tok)
	}
	if sess != nil && s.store != nil {
		s.store.WriteAudit(r.Context(), s.defaultOrg, sess.Email, "auth.rustdesk_logout", "user", sess.UserID, map[string]any{
			"auth_source": sess.AuthSource,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func requireRustDeskSession(w http.ResponseWriter, r *http.Request) *valkey.SessionRecord {
	sess := sessionFromCtx(r.Context())
	if sess == nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return nil
	}
	return sess
}

// GET/POST /api/currentUser
func (s *Server) handleRustDeskCurrentUser(w http.ResponseWriter, r *http.Request) {
	sess := requireRustDeskSession(w, r)
	if sess == nil {
		return
	}
	writeJSON(w, http.StatusOK, formatRustDeskUser(sess))
}

func agentAllowedForSession(sess *valkey.SessionRecord, orgID string) bool {
	if sess == nil {
		return false
	}
	if sess.Role == "admin" || len(sess.AllowedOrgIDs) == 0 {
		return true
	}
	for _, allowed := range sess.AllowedOrgIDs {
		if strings.TrimSpace(allowed) == orgID {
			return true
		}
	}
	return false
}

func rustdeskPlatform(osName string) string {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	case "darwin", "macos":
		return "Mac OS"
	case "android":
		return "Android"
	default:
		if osName == "" {
			return "Windows"
		}
		return osName
	}
}

func parseHexARGB(hexColor string) uint32 {
	c := strings.TrimPrefix(strings.TrimSpace(hexColor), "#")
	if len(c) == 6 {
		if v, err := strconv.ParseUint(c, 16, 32); err == nil {
			return 0xFF000000 | uint32(v)
		}
	}
	return rustdeskDefaultTagColor
}

func (s *Server) buildRustDeskAddressBook(ctx context.Context, sess *valkey.SessionRecord) ([]rustdeskABPeer, []rustdeskABTag, error) {
	agents, err := s.store.ListAgents(ctx)
	if err != nil {
		return nil, nil, err
	}

	tagColors := make(map[string]uint32)
	peers := make([]rustdeskABPeer, 0, len(agents))
	for _, a := range agents {
		rdID := strings.TrimSpace(a.RustDeskID)
		if rdID == "" {
			continue
		}
		if !agentAllowedForSession(sess, a.OrgID) {
			continue
		}

		tags := make([]string, 0, 1+len(a.Groups)+len(a.OrgGroups))
		if orgName := strings.TrimSpace(a.OrgName); orgName != "" {
			tags = append(tags, orgName)
			if _, ok := tagColors[orgName]; !ok {
				tagColors[orgName] = rustdeskDefaultTagColor
			}
		}
		for _, g := range a.Groups {
			name := strings.TrimSpace(g.Name)
			if name == "" {
				continue
			}
			tags = append(tags, name)
			if _, ok := tagColors[name]; !ok {
				tagColors[name] = parseHexARGB(g.Color)
			}
		}
		for _, og := range a.OrgGroups {
			name := strings.TrimSpace(og.Name)
			if name == "" {
				continue
			}
			tags = append(tags, name)
			if _, ok := tagColors[name]; !ok {
				tagColors[name] = parseHexARGB(og.Color)
			}
		}

		noteParts := make([]string, 0, 2)
		if a.OrgName != "" {
			noteParts = append(noteParts, a.OrgName)
		}
		if a.OSVersion != "" {
			noteParts = append(noteParts, a.OSVersion)
		}

		peers = append(peers, rustdeskABPeer{
			ID:       rdID,
			Username: strings.TrimSpace(a.ActiveUser),
			Hostname: a.Hostname,
			Alias:    a.Hostname,
			Platform: rustdeskPlatform(a.OS),
			Tags:     tags,
			Hash:     "",
			Note:     strings.Join(noteParts, " · "),
		})
	}

	tagNames := make([]string, 0, len(tagColors))
	for name := range tagColors {
		tagNames = append(tagNames, name)
	}
	sort.Strings(tagNames)
	tags := make([]rustdeskABTag, 0, len(tagNames))
	for _, name := range tagNames {
		tags = append(tags, rustdeskABTag{Name: name, Color: tagColors[name]})
	}
	return peers, tags, nil
}

// GET /api/ab (legacy single-blob Address Book for RustDesk 1.2/1.3)
func (s *Server) handleRustDeskABLegacyGet(w http.ResponseWriter, r *http.Request) {
	sess := requireRustDeskSession(w, r)
	if sess == nil {
		return
	}
	peers, tags, err := s.buildRustDeskAddressBook(r.Context(), sess)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tagNames := make([]string, 0, len(tags))
	colorMap := make(map[string]uint32, len(tags))
	for _, t := range tags {
		tagNames = append(tagNames, t.Name)
		colorMap[t.Name] = t.Color
	}
	blob, err := json.Marshal(map[string]any{
		"tags":       tagNames,
		"tag_colors": colorMap,
		"peers":      peers,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to encode address book")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": string(blob),
	})
}

// POST /api/ab (and other write routes) — strictly read-only
func (s *Server) handleRustDeskABReadOnly(w http.ResponseWriter, r *http.Request) {
	if requireRustDeskSession(w, r) == nil {
		return
	}
	writeErr(w, http.StatusForbidden, rustdeskABReadOnlyMsg)
}

// GET /api/ab/personal
func (s *Server) handleRustDeskABPersonal(w http.ResponseWriter, r *http.Request) {
	sess := requireRustDeskSession(w, r)
	if sess == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"guid":  rustdeskABGuid,
		"name":  rustdeskABName,
		"owner": sess.Email,
		"note":  "Read-only fleet synced from RMM server",
		"rule":  1,
	})
}

// POST /api/ab/settings
func (s *Server) handleRustDeskABSettings(w http.ResponseWriter, r *http.Request) {
	if requireRustDeskSession(w, r) == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"max_peer_one_ab": 10000,
	})
}

// GET/POST /api/ab/shared/profiles
func (s *Server) handleRustDeskABSharedProfiles(w http.ResponseWriter, r *http.Request) {
	if requireRustDeskSession(w, r) == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": 1,
		"data": []map[string]any{
			{
				"guid":  rustdeskABGuid,
				"name":  rustdeskABName,
				"owner": "rmm-server",
				"note":  "Read-only fleet synced from RMM server",
				"rule":  1,
			},
		},
	})
}

// GET /api/ab/peers
func (s *Server) handleRustDeskABPeers(w http.ResponseWriter, r *http.Request) {
	sess := requireRustDeskSession(w, r)
	if sess == nil {
		return
	}
	peers, _, err := s.buildRustDeskAddressBook(r.Context(), sess)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	q := r.URL.Query()
	idFilter := strings.ToLower(strings.TrimSpace(q.Get("id")))
	hostFilter := strings.ToLower(strings.TrimSpace(q.Get("hostname")))
	aliasFilter := strings.ToLower(strings.TrimSpace(q.Get("alias")))
	if idFilter != "" || hostFilter != "" || aliasFilter != "" {
		filtered := make([]rustdeskABPeer, 0, len(peers))
		for _, p := range peers {
			if idFilter != "" && !strings.Contains(strings.ToLower(p.ID), idFilter) && !strings.Contains(strings.ToLower(p.Hostname), idFilter) {
				continue
			}
			if hostFilter != "" && !strings.Contains(strings.ToLower(p.Hostname), hostFilter) {
				continue
			}
			if aliasFilter != "" && !strings.Contains(strings.ToLower(p.Alias), aliasFilter) {
				continue
			}
			filtered = append(filtered, p)
		}
		peers = filtered
	}

	total := len(peers)
	page := 1
	if n, err := strconv.Atoi(strings.TrimSpace(q.Get("current"))); err == nil && n > 0 {
		page = n
	}
	pageSize := 100
	if n, err := strconv.Atoi(strings.TrimSpace(q.Get("pageSize"))); err == nil && n > 0 {
		if n > 1000 {
			n = 1000
		}
		pageSize = n
	}
	start := (page - 1) * pageSize
	if start >= total {
		peers = []rustdeskABPeer{}
	} else {
		end := start + pageSize
		if end > total {
			end = total
		}
		peers = peers[start:end]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total": total,
		"data":  peers,
	})
}

// GET /api/ab/tags and POST /api/ab/tags/{guid}
func (s *Server) handleRustDeskABTags(w http.ResponseWriter, r *http.Request) {
	sess := requireRustDeskSession(w, r)
	if sess == nil {
		return
	}
	_, tags, err := s.buildRustDeskAddressBook(r.Context(), sess)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tags)
}
