package api

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

const localeCookieName = "rmm_locale"

type uiLocaleSettings struct {
	DefaultLocale string
	Enabled       []string
}

func currentLocaleSettings() uiLocaleSettings {
	enabled := parseEnabledLocales(os.Getenv("RMM_ENABLED_LOCALES"))
	if len(enabled) == 0 {
		enabled = []string{"en", "es"}
	}
	def := matchEnabledLocale(os.Getenv("RMM_DEFAULT_LOCALE"), enabled)
	if def == "" {
		def = enabled[0]
	}
	return uiLocaleSettings{
		DefaultLocale: def,
		Enabled:       enabled,
	}
}

func parseEnabledLocales(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{"en", "es"}
	}
	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(raw, ",") {
		loc := normalizeLocaleCode(part)
		if loc == "" || seen[loc] {
			continue
		}
		seen[loc] = true
		out = append(out, loc)
	}
	return out
}

func normalizeLocaleCode(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "_", "-")
	if s == "" {
		return ""
	}
	if idx := strings.IndexByte(s, ';'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func matchEnabledLocale(raw string, enabled []string) string {
	norm := normalizeLocaleCode(raw)
	if norm == "" {
		return ""
	}
	for _, e := range enabled {
		if e == norm {
			return e
		}
	}
	// Primary language subtag fallback (e.g. "es-ES" or "es-419" -> "es").
	if dash := strings.IndexByte(norm, '-'); dash > 0 {
		base := norm[:dash]
		for _, e := range enabled {
			if e == base {
				return e
			}
		}
	}
	return ""
}

func matchAcceptLanguage(header string, enabled []string) string {
	if strings.TrimSpace(header) == "" {
		return ""
	}
	type candidate struct {
		lang string
		q    float64
		idx  int
	}
	var cands []candidate
	for idx, part := range strings.Split(header, ",") {
		segs := strings.Split(strings.TrimSpace(part), ";")
		if len(segs) == 0 {
			continue
		}
		lang := strings.TrimSpace(segs[0])
		if lang == "" || lang == "*" {
			continue
		}
		q := 1.0
		for _, param := range segs[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64); err == nil {
					q = parsed
				}
			}
		}
		if q <= 0 {
			continue
		}
		cands = append(cands, candidate{lang: lang, q: q, idx: idx})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].q != cands[j].q {
			return cands[i].q > cands[j].q
		}
		return cands[i].idx < cands[j].idx
	})
	for _, c := range cands {
		if matched := matchEnabledLocale(c.lang, enabled); matched != "" {
			return matched
		}
	}
	return ""
}

// resolveRequestLocale applies the fixed resolution chain:
// ?locale= -> user DB preference -> rmm_locale cookie -> Accept-Language -> default.
func resolveRequestLocale(r *http.Request, userLocale string, cfg uiLocaleSettings) (locale, source string) {
	if r != nil {
		if q := matchEnabledLocale(r.URL.Query().Get("locale"), cfg.Enabled); q != "" {
			return q, "query"
		}
	}
	if u := matchEnabledLocale(userLocale, cfg.Enabled); u != "" {
		return u, "user"
	}
	if r != nil {
		if c, err := r.Cookie(localeCookieName); err == nil {
			if ck := matchEnabledLocale(c.Value, cfg.Enabled); ck != "" {
				return ck, "cookie"
			}
		}
		if al := matchAcceptLanguage(r.Header.Get("Accept-Language"), cfg.Enabled); al != "" {
			return al, "accept_language"
		}
	}
	return cfg.DefaultLocale, "default"
}

func (s *Server) currentUserLocale(r *http.Request) string {
	sess := sessionFromCtx(r.Context())
	if sess == nil || strings.TrimSpace(sess.UserID) == "" || s.store == nil {
		return ""
	}
	u, err := s.store.GetUser(r.Context(), sess.UserID)
	if err != nil || u == nil {
		return ""
	}
	return u.Locale
}

// GET /api/v1/ui/prefs (public)
func (s *Server) handleGetUIPrefs(w http.ResponseWriter, r *http.Request) {
	cfg := currentLocaleSettings()
	userLocale := s.currentUserLocale(r)
	locale, source := resolveRequestLocale(r, userLocale, cfg)
	writeJSON(w, http.StatusOK, map[string]any{
		"locale":         locale,
		"default_locale": cfg.DefaultLocale,
		"enabled":        cfg.Enabled,
		"source":         source,
	})
}

// POST /api/v1/ui/prefs (public; also persists users.locale when authenticated)
func (s *Server) handleUpdateUIPrefs(w http.ResponseWriter, r *http.Request) {
	cfg := currentLocaleSettings()
	var req struct {
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	matched := matchEnabledLocale(req.Locale, cfg.Enabled)
	if matched == "" {
		writeErr(w, http.StatusBadRequest, "unsupported locale")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     localeCookieName,
		Value:    matched,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	})

	persistedToUser := false
	if sess := sessionFromCtx(r.Context()); sess != nil && strings.TrimSpace(sess.UserID) != "" && s.store != nil {
		if err := s.store.UpdateUserLocale(r.Context(), sess.UserID, matched); err == nil {
			persistedToUser = true
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"locale":            matched,
		"default_locale":    cfg.DefaultLocale,
		"enabled":           cfg.Enabled,
		"persisted_to_user": persistedToUser,
	})
}
