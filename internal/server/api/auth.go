package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

func toAuthProviderConfig(p db.OIDCProvider) auth.OIDCProviderConfig {
	return auth.OIDCProviderConfig{
		ID:             p.ID,
		Name:           p.Name,
		Slug:           p.Slug,
		IssuerURL:      p.IssuerURL,
		ClientID:       p.ClientID,
		ClientSecret:   p.ClientSecret,
		RedirectURL:    p.RedirectURL,
		Scopes:         p.Scopes,
		GroupClaim:     p.GroupClaim,
		AdminGroups:    p.AdminGroups,
		OperatorGroups: p.OperatorGroups,
		ViewerGroups:   p.ViewerGroups,
		DefaultRole:    p.DefaultRole,
		AutoProvision:  p.AutoProvision,
	}
}

// GET /api/v1/auth/status (public)
func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	providers, err := s.store.ListOIDCProviders(r.Context(), true)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type publicProvider struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Slug      string `json:"slug"`
		IssuerURL string `json:"issuer_url"`
	}
	pubProvs := make([]publicProvider, 0, len(providers))
	for _, p := range providers {
		pubProvs = append(pubProvs, publicProvider{
			ID:        p.ID,
			Name:      p.Name,
			Slug:      p.Slug,
			IssuerURL: p.IssuerURL,
		})
	}

	sess := sessionFromCtx(r.Context())
	resp := map[string]any{
		"enforce_auth":                settings.EnforceAuth,
		"allow_local_login":           settings.AllowLocalLogin,
		"require_script_approval":     settings.RequireScriptApproval,
		"script_approval_min_targets": settings.ScriptApprovalMinTargets,
		"session_ttl_hours":           settings.SessionTTLHours,
		"authenticated":               sess != nil,
		"default_redirect_url":        requestBaseURL(r) + "/api/v1/auth/oidc/callback",
		"enabled_providers":           pubProvs,
	}
	if sess != nil {
		resp["user"] = sess
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/auth/login (local break-glass / password login)
func (s *Server) handleLocalLogin(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !settings.AllowLocalLogin {
		writeErr(w, http.StatusForbidden, "local password login is disabled; sign in with an OIDC/SSO provider")
		return
	}

	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		writeErr(w, http.StatusBadRequest, "email and password are required")
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil || !user.Enabled || user.AuthSource != "local" || !auth.VerifyPassword(req.Password, user.PasswordHash) {
		s.store.WriteAudit(r.Context(), s.defaultOrg, email, "auth.local_login_failed", "user", email, map[string]any{
			"remote_addr": r.RemoteAddr,
		})
		writeErr(w, http.StatusUnauthorized, "invalid email or password")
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
	setSessionCookie(w, r, rawToken, int(ttl.Seconds()))
	s.store.WriteAudit(r.Context(), s.defaultOrg, user.Email, "auth.local_login", "user", user.ID, map[string]any{
		"role":        user.Role,
		"remote_addr": r.RemoteAddr,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"user":          sess,
		"token":         rawToken,
	})
}

// POST /api/v1/auth/logout
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	if tok := extractSessionToken(r); tok != "" && s.vk != nil {
		_ = s.vk.DeleteSession(r.Context(), tok)
	}
	clearSessionCookie(w, r)
	if sess != nil {
		s.store.WriteAudit(r.Context(), s.defaultOrg, sess.Email, "auth.logout", "user", sess.UserID, map[string]any{
			"auth_source": sess.AuthSource,
		})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/v1/auth/oidc/{id}/login
func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	idOrSlug := strings.TrimSpace(r.PathValue("id"))
	prov, err := s.store.GetOIDCProvider(r.Context(), idOrSlug)
	if err != nil {
		prov, err = s.store.GetOIDCProviderBySlug(r.Context(), idOrSlug)
	}
	if err != nil || prov == nil {
		redirectAuthError(w, r, "OIDC provider not found")
		return
	}
	if !prov.Enabled {
		redirectAuthError(w, r, "OIDC provider is disabled")
		return
	}

	doc, err := s.oidc.Discover(r.Context(), prov.IssuerURL, false)
	if err != nil {
		redirectAuthError(w, r, "OIDC discovery failed: "+err.Error())
		return
	}

	state, err := auth.RandomToken(24)
	if err != nil {
		redirectAuthError(w, r, "failed to generate OIDC state")
		return
	}
	nonce, err := auth.RandomToken(24)
	if err != nil {
		redirectAuthError(w, r, "failed to generate OIDC nonce")
		return
	}
	verifier, err := auth.RandomToken(32)
	if err != nil {
		redirectAuthError(w, r, "failed to generate PKCE verifier")
		return
	}

	redirectURI := strings.TrimSpace(prov.RedirectURL)
	if redirectURI == "" {
		redirectURI = requestBaseURL(r) + "/api/v1/auth/oidc/callback"
	}

	returnTo := strings.TrimSpace(r.URL.Query().Get("return_to"))
	if returnTo == "" || !strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//") {
		returnTo = "/"
	}

	if err := s.vk.SaveOIDCState(r.Context(), valkey.OIDCAuthState{
		State:        state,
		Nonce:        nonce,
		CodeVerifier: verifier,
		ProviderID:   prov.ID,
		RedirectURI:  redirectURI,
		ReturnTo:     returnTo,
		CreatedAt:    time.Now().UTC(),
	}, 10*time.Minute); err != nil {
		redirectAuthError(w, r, "failed to save OIDC state in Valkey")
		return
	}

	authURL, err := s.oidc.BuildAuthURL(doc, toAuthProviderConfig(*prov), redirectURI, state, nonce, verifier)
	if err != nil {
		redirectAuthError(w, r, "failed to build authorization URL: "+err.Error())
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

// GET /api/v1/auth/oidc/callback
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if idpErr := strings.TrimSpace(r.URL.Query().Get("error")); idpErr != "" {
		desc := strings.TrimSpace(r.URL.Query().Get("error_description"))
		msg := idpErr
		if desc != "" {
			msg += ": " + desc
		}
		s.store.WriteAudit(r.Context(), s.defaultOrg, "oidc", "auth.oidc_login_failed", "oidc_callback", idpErr, map[string]any{"error": msg})
		redirectAuthError(w, r, msg)
		return
	}

	state := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if state == "" || code == "" {
		redirectAuthError(w, r, "missing OIDC state or authorization code")
		return
	}

	st, err := s.vk.ConsumeOIDCState(r.Context(), state)
	if err != nil || st == nil {
		redirectAuthError(w, r, "invalid or expired OIDC state (please try signing in again)")
		return
	}

	prov, err := s.store.GetOIDCProvider(r.Context(), st.ProviderID)
	if err != nil || !prov.Enabled {
		msg := "OIDC provider is no longer enabled"
		if st.RustDeskCode != "" {
			_ = s.vk.SaveRustDeskOIDCResult(r.Context(), st.RustDeskCode, valkey.RustDeskOIDCResult{
				Status:    "error",
				Error:     msg,
				CreatedAt: time.Now().UTC(),
			}, 2*time.Minute)
			renderRustDeskOIDCResultPage(w, false, msg)
			return
		}
		redirectAuthError(w, r, msg)
		return
	}

	ident, err := s.oidc.ExchangeAndVerify(r.Context(), toAuthProviderConfig(*prov), st.RedirectURI, code, st.CodeVerifier, st.Nonce)
	if err != nil {
		s.store.WriteAudit(r.Context(), s.defaultOrg, "oidc:"+prov.Slug, "auth.oidc_login_failed", "oidc_provider", prov.ID, map[string]any{
			"error": err.Error(),
		})
		if st.RustDeskCode != "" {
			_ = s.vk.SaveRustDeskOIDCResult(r.Context(), st.RustDeskCode, valkey.RustDeskOIDCResult{
				Status:    "error",
				Error:     err.Error(),
				CreatedAt: time.Now().UTC(),
			}, 2*time.Minute)
			renderRustDeskOIDCResultPage(w, false, err.Error())
			return
		}
		redirectAuthError(w, r, err.Error())
		return
	}

	user, err := s.store.UpsertOIDCUser(r.Context(), prov.ID, ident.Subject, ident.Email, ident.DisplayName, ident.Role, prov.AutoProvision)
	if err != nil {
		s.store.WriteAudit(r.Context(), s.defaultOrg, ident.Email, "auth.oidc_login_failed", "oidc_provider", prov.ID, map[string]any{
			"error":  err.Error(),
			"groups": ident.Groups,
		})
		if st.RustDeskCode != "" {
			_ = s.vk.SaveRustDeskOIDCResult(r.Context(), st.RustDeskCode, valkey.RustDeskOIDCResult{
				Status:    "error",
				Error:     err.Error(),
				CreatedAt: time.Now().UTC(),
			}, 2*time.Minute)
			renderRustDeskOIDCResultPage(w, false, err.Error())
			return
		}
		redirectAuthError(w, r, err.Error())
		return
	}

	settings, _ := s.store.GetAuthSettings(r.Context())
	ttl := 12 * time.Hour
	if settings != nil && settings.SessionTTLHours > 0 {
		ttl = time.Duration(settings.SessionTTLHours) * time.Hour
	}

	rawToken, err := auth.RandomToken(32)
	if err != nil {
		if st.RustDeskCode != "" {
			_ = s.vk.SaveRustDeskOIDCResult(r.Context(), st.RustDeskCode, valkey.RustDeskOIDCResult{
				Status:    "error",
				Error:     "failed to issue session token",
				CreatedAt: time.Now().UTC(),
			}, 2*time.Minute)
			renderRustDeskOIDCResultPage(w, false, "Failed to issue session token.")
			return
		}
		redirectAuthError(w, r, "failed to issue session token")
		return
	}
	now := time.Now().UTC()
	sess := valkey.SessionRecord{
		UserID:        user.ID,
		Email:         user.Email,
		DisplayName:   user.DisplayName,
		Role:          user.Role,
		AuthSource:    "oidc",
		ProviderID:    prov.ID,
		ProviderName:  prov.Name,
		AllowedOrgIDs: user.AllowedOrgIDs,
		Groups:        ident.Groups,
		CreatedAt:     now,
		ExpiresAt:     now.Add(ttl),
	}
	if err := s.vk.SaveSession(r.Context(), rawToken, sess, ttl); err != nil {
		if st.RustDeskCode != "" {
			renderRustDeskOIDCResultPage(w, false, "Failed to store session.")
			return
		}
		redirectAuthError(w, r, "failed to store session in Valkey")
		return
	}

	if st.RustDeskCode != "" {
		s.store.WriteAudit(r.Context(), s.defaultOrg, user.Email, "auth.rustdesk_oidc_login", "user", user.ID, map[string]any{
			"provider":  prov.Name,
			"role":      user.Role,
			"groups":    ident.Groups,
			"client_id": st.RustDeskClientID,
		})
		if err := s.vk.SaveRustDeskOIDCResult(r.Context(), st.RustDeskCode, valkey.RustDeskOIDCResult{
			Status:      "ready",
			AccessToken: rawToken,
			User:        &sess,
			CreatedAt:   now,
		}, 2*time.Minute); err != nil {
			renderRustDeskOIDCResultPage(w, false, "Failed to complete RustDesk handoff.")
			return
		}
		renderRustDeskOIDCResultPage(w, true, "Authenticated as "+user.Email+". You may close this window and return to RustDesk.")
		return
	}

	setSessionCookie(w, r, rawToken, int(ttl.Seconds()))
	s.store.WriteAudit(r.Context(), s.defaultOrg, user.Email, "auth.oidc_login", "user", user.ID, map[string]any{
		"provider": prov.Name,
		"role":     user.Role,
		"groups":   ident.Groups,
	})

	dest := st.ReturnTo
	if dest == "" || !strings.HasPrefix(dest, "/") || strings.HasPrefix(dest, "//") {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

func redirectAuthError(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, "/?auth_error="+url.QueryEscape(msg), http.StatusFound)
}

// --- OIDC Provider CRUD & Live Discovery Probe ---

func (s *Server) handleListOIDCProviders(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListOIDCProviders(r.Context(), false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type oidcProviderReq struct {
	Name           string   `json:"name"`
	Slug           string   `json:"slug"`
	IssuerURL      string   `json:"issuer_url"`
	ClientID       string   `json:"client_id"`
	ClientSecret   string   `json:"client_secret"`
	RedirectURL    string   `json:"redirect_url"`
	Scopes         string   `json:"scopes"`
	GroupClaim     string   `json:"group_claim"`
	AdminGroups    []string `json:"admin_groups"`
	OperatorGroups []string `json:"operator_groups"`
	ViewerGroups   []string `json:"viewer_groups"`
	DefaultRole    string   `json:"default_role"`
	AutoProvision  *bool    `json:"auto_provision"`
	Enabled        *bool    `json:"enabled"`
}

func (s *Server) handleCreateOIDCProvider(w http.ResponseWriter, r *http.Request) {
	var req oidcProviderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	autoProv := true
	if req.AutoProvision != nil {
		autoProv = *req.AutoProvision
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	p, err := s.store.CreateOIDCProvider(r.Context(), &db.OIDCProvider{
		Name:           req.Name,
		Slug:           req.Slug,
		IssuerURL:      req.IssuerURL,
		ClientID:       req.ClientID,
		ClientSecret:   req.ClientSecret,
		RedirectURL:    req.RedirectURL,
		Scopes:         req.Scopes,
		GroupClaim:     req.GroupClaim,
		AdminGroups:    req.AdminGroups,
		OperatorGroups: req.OperatorGroups,
		ViewerGroups:   req.ViewerGroups,
		DefaultRole:    req.DefaultRole,
		AutoProvision:  autoProv,
		Enabled:        enabled,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.oidc_provider.create", "oidc_provider", p.ID, map[string]any{
		"name":       p.Name,
		"slug":       p.Slug,
		"issuer_url": p.IssuerURL,
	})
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateOIDCProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req oidcProviderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	autoProv := true
	if req.AutoProvision != nil {
		autoProv = *req.AutoProvision
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	p, err := s.store.UpdateOIDCProvider(r.Context(), &db.OIDCProvider{
		ID:             id,
		Name:           req.Name,
		Slug:           req.Slug,
		IssuerURL:      req.IssuerURL,
		ClientID:       req.ClientID,
		ClientSecret:   req.ClientSecret,
		RedirectURL:    req.RedirectURL,
		Scopes:         req.Scopes,
		GroupClaim:     req.GroupClaim,
		AdminGroups:    req.AdminGroups,
		OperatorGroups: req.OperatorGroups,
		ViewerGroups:   req.ViewerGroups,
		DefaultRole:    req.DefaultRole,
		AutoProvision:  autoProv,
		Enabled:        enabled,
	}, strings.TrimSpace(req.ClientSecret) != "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.oidc_provider.update", "oidc_provider", p.ID, map[string]any{
		"name":       p.Name,
		"issuer_url": p.IssuerURL,
		"enabled":    p.Enabled,
	})
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteOIDCProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteOIDCProvider(r.Context(), id); err != nil {
		writeErr(w, http.StatusNotFound, "OIDC provider not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.oidc_provider.delete", "oidc_provider", id, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleTestOIDCDiscovery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IssuerURL string `json:"issuer_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.oidc.ProbeProvider(r.Context(), req.IssuerURL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Users & Security Settings ---

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email         string   `json:"email"`
		DisplayName   string   `json:"display_name"`
		Role          string   `json:"role"`
		Password      string   `json:"password"`
		AllowedOrgIDs []string `json:"allowed_org_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.store.CreateLocalUser(r.Context(), req.Email, req.DisplayName, req.Role, hash, req.AllowedOrgIDs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.user.create", "user", u.ID, map[string]any{
		"email": u.Email,
		"role":  u.Role,
	})
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		DisplayName   string   `json:"display_name"`
		Role          string   `json:"role"`
		Enabled       bool     `json:"enabled"`
		AllowedOrgIDs []string `json:"allowed_org_ids"`
		Password      string   `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var newHash string
	if strings.TrimSpace(req.Password) != "" {
		h, err := auth.HashPassword(req.Password)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		newHash = h
	}
	u, err := s.store.UpdateUser(r.Context(), id, req.DisplayName, req.Role, req.Enabled, req.AllowedOrgIDs, newHash)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.user.update", "user", u.ID, map[string]any{
		"email":   u.Email,
		"role":    u.Role,
		"enabled": u.Enabled,
	})
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if sess := sessionFromCtx(r.Context()); sess != nil && sess.UserID == id {
		writeErr(w, http.StatusBadRequest, "cannot delete your own currently signed-in account")
		return
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.user.delete", "user", id, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleGetAuthSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateAuthSettings(w http.ResponseWriter, r *http.Request) {
	var req db.AuthSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Safety rail: if disabling local login while enforcing auth, ensure at least one enabled OIDC provider exists.
	if req.EnforceAuth && !req.AllowLocalLogin {
		provs, err := s.store.ListOIDCProviders(r.Context(), true)
		if err != nil || len(provs) == 0 {
			writeErr(w, http.StatusBadRequest, "cannot disable local break-glass login while enforcing auth unless at least one enabled OIDC provider is configured")
			return
		}
	}
	out, err := s.store.UpdateAuthSettings(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, s.actorFromReq(r), "auth.settings.update", "auth_settings", "1", out)
	writeJSON(w, http.StatusOK, out)
}

// --- Two-Person Script Approvals ---

func (s *Server) handleListScriptApprovals(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	list, err := s.store.ListScriptApprovals(r.Context(), status, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleApproveScriptRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	appr, err := s.store.GetScriptApproval(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "approval request not found")
		return
	}
	if appr.Status != "pending" {
		writeErr(w, http.StatusConflict, "approval request is already "+appr.Status)
		return
	}

	sess := sessionFromCtx(r.Context())
	reviewerID := ""
	if sess != nil {
		reviewerID = sess.UserID
	}
	reviewerActor := s.actorFromReq(r)

	// Enforce Two-Person / Four-Eyes separation of duties: requester cannot approve own script.
	if (appr.RequesterID != "" && reviewerID != "" && appr.RequesterID == reviewerID) ||
		(strings.EqualFold(strings.TrimSpace(appr.RequesterActor), strings.TrimSpace(reviewerActor))) {
		writeErr(w, http.StatusForbidden, "two-person approval required: requester cannot approve their own script execution request")
		return
	}

	agents, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
		AgentIDs: appr.TargetAgentIDs,
	}, false)
	if err != nil {
		writeErr(w, statusCode, "failed to resolve target endpoints: "+err.Error())
		return
	}

	// Verify script integrity matches SHA-256 captured at submission time
	sum := sha256.Sum256([]byte(appr.ScriptBody))
	if hex.EncodeToString(sum[:]) != appr.ScriptSHA256 {
		writeErr(w, http.StatusConflict, "script SHA-256 mismatch; aborting dispatch")
		return
	}

	sp := protocol.ScriptJobPayload{
		Name:           appr.ScriptName,
		Shell:          appr.Shell,
		RunAs:          appr.RunAs,
		Body:           appr.ScriptBody,
		Args:           appr.Args,
		Env:            appr.Env,
		TimeoutSeconds: appr.TimeoutSeconds,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, appr.Shell, appr.ScriptBody),
	}
	var exp *time.Time
	if appr.TTLMinutes > 0 {
		t := time.Now().UTC().Add(time.Duration(appr.TTLMinutes) * time.Minute)
		exp = &t
	}

	createdJobs := make([]db.Job, 0, len(agents))
	dispatchedIDs := make([]string, 0, len(agents))
	for _, ag := range agents {
		jobID := uuid.NewString()
		disp := protocol.JobDispatch{
			JobID:     jobID,
			Kind:      protocol.JobKindScript,
			IssuedAt:  time.Now().UTC(),
			ExpiresAt: exp,
			Script:    &sp,
		}
		rawPayload, _ := json.Marshal(disp)
		j := db.Job{
			ID:        jobID,
			OrgID:     ag.OrgID,
			AgentID:   ag.ID,
			Kind:      string(protocol.JobKindScript),
			Summary:   fmt.Sprintf("Script (Approved): %s (%s as %s)", sp.Name, sp.Shell, sp.RunAs),
			Payload:   rawPayload,
			ExpiresAt: exp,
		}
		if err := s.store.CreateJob(r.Context(), &j); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = s.hub.DispatchJob(r.Context(), &j)
		dispatchedIDs = append(dispatchedIDs, j.ID)
		createdJobs = append(createdJobs, j)
	}

	decided, err := s.store.DecideScriptApproval(r.Context(), id, "approved", reviewerID, reviewerActor, body.Note, dispatchedIDs)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), appr.OrgID, reviewerActor, "script_approval.approved", "script_approval", appr.ID, map[string]any{
		"requester": appr.RequesterActor,
		"script":    appr.ScriptName,
		"job_count": len(dispatchedIDs),
		"job_ids":   dispatchedIDs,
		"note":      body.Note,
		"sha256":    appr.ScriptSHA256,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"approval": decided,
		"jobs":     createdJobs,
	})
}

func (s *Server) handleRejectScriptRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	sess := sessionFromCtx(r.Context())
	reviewerID := ""
	if sess != nil {
		reviewerID = sess.UserID
	}
	reviewerActor := s.actorFromReq(r)

	decided, err := s.store.DecideScriptApproval(r.Context(), id, "rejected", reviewerID, reviewerActor, body.Note, nil)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), decided.OrgID, reviewerActor, "script_approval.rejected", "script_approval", decided.ID, map[string]any{
		"requester": decided.RequesterActor,
		"script":    decided.ScriptName,
		"note":      body.Note,
	})
	writeJSON(w, http.StatusOK, map[string]any{"approval": decided})
}

// --- Immutable Audit Logs ---

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	logs, err := s.store.ListAuditLogs(r.Context(), db.AuditLogFilter{
		OrgID:      q.Get("org_id"),
		Actor:      q.Get("actor"),
		Action:     q.Get("action"),
		TargetType: q.Get("target_type"),
		Query:      q.Get("q"),
		Limit:      limit,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}
