package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/ivan/rmm/internal/server/valkey"
)

const sessionCookieName = "rmm_session"

type ctxKeySession struct{}

func sessionFromCtx(ctx context.Context) *valkey.SessionRecord {
	if ctx == nil {
		return nil
	}
	if sess, ok := ctx.Value(ctxKeySession{}).(*valkey.SessionRecord); ok {
		return sess
	}
	return nil
}

// reqCanAccessOrg enforces users.allowed_org_ids scoping for authenticated non-admin
// technicians. Open-mode requests (nil session), admins, and users with an empty
// allowed_org_ids list retain full multi-org access.
func reqCanAccessOrg(r *http.Request, orgID string) bool {
	sess := sessionFromCtx(r.Context())
	if sess == nil {
		return true
	}
	return agentAllowedForSession(sess, orgID)
}

func extractSessionToken(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHdr) > 7 && strings.EqualFold(authHdr[:7], "Bearer ") {
		return strings.TrimSpace(authHdr[7:])
	}
	return ""
}

func isPublicAdminRoute(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == http.MethodGet && (p == "/" || p == "/favicon.svg" || strings.HasPrefix(p, "/assets/") || p == "/api/v1/health" || p == "/api/v1/ca.pem" || p == "/api/v1/auth/status" || p == "/api/v1/ui/prefs" || p == "/api/v1/ui/branding" || p == "/api/v1/ui/branding/icon" || p == "/api/v1/ui/branding/favicon" || p == "/api/login-options" || p == "/api/oidc/auth-query") {
		return true
	}
	if r.Method == http.MethodPost && (p == "/api/v1/auth/login" || p == "/api/v1/auth/logout" || p == "/api/v1/ui/prefs" || p == "/api/audit/conn" || p == "/api/audit/file" || p == "/api/login" || p == "/api/logout" || p == "/api/oidc/auth") {
		return true
	}
	if r.Method == http.MethodGet && strings.HasPrefix(p, "/api/v1/auth/oidc/") {
		return true
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (strings.HasPrefix(p, "/api/v1/agent-binary/") || strings.HasPrefix(p, "/api/v1/agent-installer/") || strings.HasPrefix(p, "/api/v1/rustdesk/installer/")) {
		return true
	}
	return false
}

func isAdminOnlyMutation(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return false
	}
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/api/v1/auth/providers"):
		return true
	case strings.HasPrefix(p, "/api/v1/auth/users"):
		return true
	case strings.HasPrefix(p, "/api/v1/auth/settings"):
		return true
	case strings.HasPrefix(p, "/api/v1/tokens"):
		return true
	case strings.HasPrefix(p, "/api/v1/organizations"):
		return true
	case strings.HasPrefix(p, "/api/v1/agent-releases"):
		return true
	case strings.HasPrefix(p, "/api/v1/ui/branding"):
		return true
	case strings.HasPrefix(p, "/api/v1/ad/") && !strings.HasSuffix(p, "/sync"):
		// AD object mutations, GPO backups and BitLocker key reveal are Tier-0 operations.
		return true
	case strings.HasSuffix(p, "/local-laps/reveal"):
		return true
	}
	return false
}

// withAuthAndRBAC resolves optional Valkey technician sessions, enforces authentication when enabled,
// and applies role-based access control (admin / operator / viewer) across all technician endpoints.
func (s *Server) withAuthAndRBAC(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sess *valkey.SessionRecord
		if tok := extractSessionToken(r); tok != "" && s.vk != nil {
			if rec, err := s.vk.GetSession(r.Context(), tok); err == nil && rec != nil {
				sess = rec
				r = r.WithContext(context.WithValue(r.Context(), ctxKeySession{}, sess))
			}
		}

		if isPublicAdminRoute(r) {
			next.ServeHTTP(w, r)
			return
		}

		if sess == nil {
			settings, err := s.store.GetAuthSettings(r.Context())
			if err == nil && settings.EnforceAuth {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"error":          "authentication required",
					"login_required": true,
				})
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		// Authenticated session: enforce RBAC role permissions
		switch sess.Role {
		case "admin":
			next.ServeHTTP(w, r)
			return
		case "operator":
			if isAdminOnlyMutation(r) {
				writeErr(w, http.StatusForbidden, "admin role required for this action")
				return
			}
			next.ServeHTTP(w, r)
			return
		case "viewer":
			// Viewers are strictly read-only and cannot open interactive shells.
			// Allow RustDesk's POST-based read-only address book queries.
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && !isRustDeskReadOnlyQuery(r) {
				writeErr(w, http.StatusForbidden, "viewer role is read-only")
				return
			}
			if strings.HasSuffix(r.URL.Path, "/terminal/ws") {
				writeErr(w, http.StatusForbidden, "viewer role cannot open interactive terminal sessions")
				return
			}
			next.ServeHTTP(w, r)
			return
		default:
			writeErr(w, http.StatusForbidden, "unrecognized role")
		}
	})
}

func isRequestHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if isRequestHTTPS(r) {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if host == "" {
		host = "localhost:8090"
	}
	return scheme + "://" + host
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, rawToken string, ttlSeconds int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   isRequestHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   ttlSeconds,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isRequestHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
