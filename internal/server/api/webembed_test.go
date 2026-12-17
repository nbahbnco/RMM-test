package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebEmbedAndPublicRoutes(t *testing.T) {
	srv := &Server{}

	t.Run("root serves HTML", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		srv.serveWebIndex(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("unexpected content-type %q", ct)
		}
		if !strings.Contains(rec.Body.String(), "RMM Console") {
			t.Fatalf("expected RMM Console title in HTML response")
		}
	})

	t.Run("legacy route serves legacy console", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/legacy", nil)
		srv.serveLegacyConsole(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "data-theme=\"carbon\"") {
			t.Fatalf("expected Carbon theme marker in legacy HTML")
		}
	})

	t.Run("static SPA routes are public", func(t *testing.T) {
		for _, p := range []string{"/", "/legacy", "/favicon.svg", "/assets/index.js"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			if !isPublicAdminRoute(req) {
				t.Errorf("expected %s to be public", p)
			}
		}
		reqAPI := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
		if isPublicAdminRoute(reqAPI) {
			t.Errorf("expected /api/v1/agents to require auth when enforced")
		}
	})
}
