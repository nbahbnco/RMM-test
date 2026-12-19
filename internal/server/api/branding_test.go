package api

import "testing"

func TestNormalizeHexColor(t *testing.T) {
	if got, ok := normalizeHexColor("#0F62FE", "#000000"); !ok || got != "#0f62fe" {
		t.Fatalf("got (%q, %v), want (#0f62fe, true)", got, ok)
	}
	if got, ok := normalizeHexColor("", "#393939"); !ok || got != "#393939" {
		t.Fatalf("got (%q, %v), want (#393939, true)", got, ok)
	}
	for _, bad := range []string{"red", "#fff", "#12345z", "0f62fe"} {
		if _, ok := normalizeHexColor(bad, "#000000"); ok {
			t.Errorf("expected %q to fail validation", bad)
		}
	}
}

func TestSniffBrandingImageMIME(t *testing.T) {
	// Valid PNG magic
	png := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0}
	if mime, ok := sniffBrandingImageMIME(png, "application/octet-stream"); !ok || mime != "image/png" {
		t.Fatalf("PNG sniff = (%q, %v)", mime, ok)
	}

	// Valid ICO magic
	ico := []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}
	if mime, ok := sniffBrandingImageMIME(ico, ""); !ok || mime != "image/x-icon" {
		t.Fatalf("ICO sniff = (%q, %v)", mime, ok)
	}

	// Valid SVG
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16"/></svg>`)
	if mime, ok := sniffBrandingImageMIME(svg, "image/svg+xml"); !ok || mime != "image/svg+xml" {
		t.Fatalf("SVG sniff = (%q, %v)", mime, ok)
	}

	// Reject SVG containing <script>
	evilSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if _, ok := sniffBrandingImageMIME(evilSVG, "image/svg+xml"); ok {
		t.Fatal("expected SVG with <script> to be rejected")
	}

	// Reject plain HTML
	html := []byte(`<html><body>hello</body></html>`)
	if _, ok := sniffBrandingImageMIME(html, "text/html"); ok {
		t.Fatal("expected HTML to be rejected")
	}
}
