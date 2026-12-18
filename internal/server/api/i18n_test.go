package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveRequestLocaleChain(t *testing.T) {
	cfg := uiLocaleSettings{
		DefaultLocale: "en",
		Enabled:       []string{"en", "es"},
	}

	// 1. Default fallback
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ui/prefs", nil)
	loc, src := resolveRequestLocale(req, "", cfg)
	if loc != "en" || src != "default" {
		t.Fatalf("got (%q,%q), want (en,default)", loc, src)
	}

	// 2. Accept-Language with quality weights and regional subtag
	req.Header.Set("Accept-Language", "fr-FR,fr;q=0.9,es-ES;q=0.8,en;q=0.7")
	loc, src = resolveRequestLocale(req, "", cfg)
	if loc != "es" || src != "accept_language" {
		t.Fatalf("got (%q,%q), want (es,accept_language)", loc, src)
	}

	// 3. Cookie beats Accept-Language
	req.AddCookie(&http.Cookie{Name: localeCookieName, Value: "en"})
	loc, src = resolveRequestLocale(req, "", cfg)
	if loc != "en" || src != "cookie" {
		t.Fatalf("got (%q,%q), want (en,cookie)", loc, src)
	}

	// 4. User DB preference beats cookie
	loc, src = resolveRequestLocale(req, "es", cfg)
	if loc != "es" || src != "user" {
		t.Fatalf("got (%q,%q), want (es,user)", loc, src)
	}

	// 5. Query param beats user preference
	reqQ := httptest.NewRequest(http.MethodGet, "/api/v1/ui/prefs?locale=en", nil)
	reqQ.AddCookie(&http.Cookie{Name: localeCookieName, Value: "es"})
	loc, src = resolveRequestLocale(reqQ, "es", cfg)
	if loc != "en" || src != "query" {
		t.Fatalf("got (%q,%q), want (en,query)", loc, src)
	}
}

func TestHandleUIPrefsGetAndPost(t *testing.T) {
	srv := &Server{}

	// GET with Accept-Language: es-ES
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/ui/prefs", nil)
	getReq.Header.Set("Accept-Language", "es-ES,es;q=0.9")
	rec := httptest.NewRecorder()
	srv.handleGetUIPrefs(rec, getReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if body["locale"] != "es" {
		t.Fatalf("GET locale = %v, want es", body["locale"])
	}

	// POST valid locale sets cookie
	postReq := httptest.NewRequest(http.MethodPost, "/api/v1/ui/prefs", bytes.NewBufferString(`{"locale":"es"}`))
	postRec := httptest.NewRecorder()
	srv.handleUpdateUIPrefs(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST status = %d, want 200", postRec.Code)
	}
	cookies := postRec.Result().Cookies()
	foundCookie := false
	for _, c := range cookies {
		if c.Name == localeCookieName && c.Value == "es" {
			foundCookie = true
		}
	}
	if !foundCookie {
		t.Fatalf("expected %s=es cookie, got %+v", localeCookieName, cookies)
	}

	// POST unsupported locale returns 400
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/ui/prefs", bytes.NewBufferString(`{"locale":"zz"}`))
	badRec := httptest.NewRecorder()
	srv.handleUpdateUIPrefs(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("POST unsupported locale status = %d, want 400", badRec.Code)
	}
}
