package api

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:webdist
var embeddedWebDist embed.FS

func (s *Server) serveWebIndex(w http.ResponseWriter, r *http.Request) {
	data, err := embeddedWebDist.ReadFile("webdist/index.html")
	if err != nil || len(data) == 0 {
		http.Error(w, "web console assets are not embedded in this build (run npm --prefix web run build)", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Server) serveWebAsset(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(embeddedWebDist, "webdist")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "" || clean == "." || strings.HasPrefix(clean, "..") {
		s.serveWebIndex(w, r)
		return
	}
	if _, err := fs.Stat(sub, clean); err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(clean, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
}
