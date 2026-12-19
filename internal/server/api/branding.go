package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/ivan/rmm/internal/server/db"
)

const maxBrandingAssetBytes = 512 * 1024 // 512 KiB

var hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type uiBrandingResponse struct {
	LightPrimary   string `json:"light_primary"`
	LightSecondary string `json:"light_secondary"`
	DarkPrimary    string `json:"dark_primary"`
	DarkSecondary  string `json:"dark_secondary"`
	HasIcon        bool   `json:"has_icon"`
	IconURL        string `json:"icon_url,omitempty"`
	HasFavicon     bool   `json:"has_favicon"`
	FaviconURL     string `json:"favicon_url,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

func formatBrandingResponse(b *db.UIBranding) uiBrandingResponse {
	if b == nil {
		return uiBrandingResponse{
			LightPrimary:   db.DefaultLightPrimary,
			LightSecondary: db.DefaultLightSecondary,
			DarkPrimary:    db.DefaultDarkPrimary,
			DarkSecondary:  db.DefaultDarkSecondary,
		}
	}
	resp := uiBrandingResponse{
		LightPrimary:   b.LightPrimary,
		LightSecondary: b.LightSecondary,
		DarkPrimary:    b.DarkPrimary,
		DarkSecondary:  b.DarkSecondary,
		HasIcon:        b.HasIcon,
		HasFavicon:     b.HasFavicon,
	}
	ver := int64(0)
	if !b.UpdatedAt.IsZero() {
		ver = b.UpdatedAt.UnixMilli()
		resp.UpdatedAt = b.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	if b.HasIcon {
		resp.IconURL = fmt.Sprintf("/api/v1/ui/branding/icon?v=%d", ver)
	}
	if b.HasFavicon {
		resp.FaviconURL = fmt.Sprintf("/api/v1/ui/branding/favicon?v=%d", ver)
	}
	return resp
}

func normalizeHexColor(v, fallback string) (string, bool) {
	t := strings.TrimSpace(v)
	if t == "" {
		return fallback, true
	}
	if !hexColorPattern.MatchString(t) {
		return "", false
	}
	return strings.ToLower(t), true
}

func sniffBrandingImageMIME(data []byte, declared string) (string, bool) {
	if len(data) == 0 {
		return "", false
	}
	// Check ICO magic (00 00 01 00)
	if len(data) >= 4 && data[0] == 0x00 && data[1] == 0x00 && data[2] == 0x01 && data[3] == 0x00 {
		return "image/x-icon", true
	}
	// Check SVG (reject script/foreignObject? served with CSP sandbox + nosniff)
	head := bytes.ToLower(bytes.TrimSpace(data[:min(len(data), 1024)]))
	if bytes.Contains(head, []byte("<svg")) && !bytes.Contains(head, []byte("<script")) && !bytes.Contains(head, []byte("javascript:")) {
		return "image/svg+xml", true
	}
	// Standard magic sniff for PNG / JPEG / WebP
	sniffed := http.DetectContentType(data)
	switch sniffed {
	case "image/png", "image/jpeg", "image/webp":
		return sniffed, true
	}
	// Allow explicit ICO declaration only when header looks binary and starts with 0x00 0x00
	if (declared == "image/x-icon" || declared == "image/vnd.microsoft.icon") && len(data) >= 4 && data[0] == 0 && data[1] == 0 {
		return "image/x-icon", true
	}
	return "", false
}

// GET /api/v1/ui/branding (public so login screen inherits colors, icon & favicon)
func (s *Server) handleGetUIBranding(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.GetUIBranding(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, formatBrandingResponse(b))
}

// POST /api/v1/ui/branding (admin-only when auth enforced)
func (s *Server) handleUpdateUIBranding(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LightPrimary   string `json:"light_primary"`
		LightSecondary string `json:"light_secondary"`
		DarkPrimary    string `json:"dark_primary"`
		DarkSecondary  string `json:"dark_secondary"`
		Reset          bool   `json:"reset"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Reset {
		b, err := s.store.UpdateUIBrandingColors(
			r.Context(),
			db.DefaultLightPrimary,
			db.DefaultLightSecondary,
			db.DefaultDarkPrimary,
			db.DefaultDarkSecondary,
		)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, formatBrandingResponse(b))
		return
	}

	lp, ok := normalizeHexColor(req.LightPrimary, db.DefaultLightPrimary)
	if !ok {
		writeErr(w, http.StatusBadRequest, "light_primary must be a #RRGGBB hex color")
		return
	}
	ls, ok := normalizeHexColor(req.LightSecondary, db.DefaultLightSecondary)
	if !ok {
		writeErr(w, http.StatusBadRequest, "light_secondary must be a #RRGGBB hex color")
		return
	}
	dp, ok := normalizeHexColor(req.DarkPrimary, db.DefaultDarkPrimary)
	if !ok {
		writeErr(w, http.StatusBadRequest, "dark_primary must be a #RRGGBB hex color")
		return
	}
	ds, ok := normalizeHexColor(req.DarkSecondary, db.DefaultDarkSecondary)
	if !ok {
		writeErr(w, http.StatusBadRequest, "dark_secondary must be a #RRGGBB hex color")
		return
	}

	b, err := s.store.UpdateUIBrandingColors(r.Context(), lp, ls, dp, ds)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, formatBrandingResponse(b))
}

func (s *Server) readUploadedBrandingAsset(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBrandingAssetBytes+64*1024)
	if err := r.ParseMultipartForm(maxBrandingAssetBytes + 64*1024); err != nil {
		writeErr(w, http.StatusBadRequest, "upload exceeds 512 KB limit or is invalid multipart data")
		return nil, "", false
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing 'file' form field")
		return nil, "", false
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxBrandingAssetBytes+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read uploaded file")
		return nil, "", false
	}
	if len(data) > maxBrandingAssetBytes {
		writeErr(w, http.StatusBadRequest, "file exceeds 512 KB maximum size")
		return nil, "", false
	}
	mimeType, ok := sniffBrandingImageMIME(data, hdr.Header.Get("Content-Type"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "unsupported image format (allowed: PNG, SVG without scripts, ICO, WebP, JPEG)")
		return nil, "", false
	}
	return data, mimeType, true
}

func serveBrandingAsset(w http.ResponseWriter, asset *db.BrandingAsset) {
	if asset == nil || len(asset.Data) == 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", asset.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	if asset.MIME == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(asset.Data)
}

func (s *Server) handleUploadUIBrandingIcon(w http.ResponseWriter, r *http.Request) {
	data, mimeType, ok := s.readUploadedBrandingAsset(w, r)
	if !ok {
		return
	}
	b, err := s.store.SetUIBrandingIcon(r.Context(), data, mimeType)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, formatBrandingResponse(b))
}

func (s *Server) handleDeleteUIBrandingIcon(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.ClearUIBrandingIcon(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, formatBrandingResponse(b))
}

func (s *Server) handleGetUIBrandingIcon(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetUIBrandingIcon(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	serveBrandingAsset(w, a)
}

func (s *Server) handleUploadUIBrandingFavicon(w http.ResponseWriter, r *http.Request) {
	data, mimeType, ok := s.readUploadedBrandingAsset(w, r)
	if !ok {
		return
	}
	b, err := s.store.SetUIBrandingFavicon(r.Context(), data, mimeType)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, formatBrandingResponse(b))
}

func (s *Server) handleDeleteUIBrandingFavicon(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.ClearUIBrandingFavicon(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, formatBrandingResponse(b))
}

func (s *Server) handleGetUIBrandingFavicon(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetUIBrandingFavicon(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	serveBrandingAsset(w, a)
}
