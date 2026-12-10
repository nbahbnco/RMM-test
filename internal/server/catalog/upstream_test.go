package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAllBuiltinPackagesHaveValidUpstreamConfig(t *testing.T) {
	all, err := ResolveAll(nil)
	if err != nil {
		t.Fatalf("ResolveAll failed: %v", err)
	}
	pkgCount := 0
	for _, tmpl := range all {
		if tmpl.Kind != KindPackage {
			continue
		}
		pkgCount++
		if tmpl.Upstream == nil {
			t.Fatalf("built-in package %q is missing upstream config", tmpl.Slug)
		}
		if tmpl.Upstream.AutoInferred {
			t.Errorf("built-in package %q should have an explicit upstream block, not auto-inferred", tmpl.Slug)
		}
		if err := validateUpstreamConfig(tmpl.Upstream); err != nil {
			t.Errorf("built-in package %q has invalid upstream config: %v", tmpl.Slug, err)
		}
	}
	if pkgCount != 22 {
		t.Fatalf("expected 22 built-in package templates, got %d", pkgCount)
	}
}

func TestUpstreamResolverProvidersAndPinning(t *testing.T) {
	mux := http.NewServeMux()

	// 1. GitHub release mock: /releases/latest has empty assets (like PowerShell v7.7.0),
	//    while /releases?per_page=15 has v7.6.10 with a matching MSI asset!
	mux.HandleFunc("/repos/PowerShell/PowerShell/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"tag_name":"v7.7.0","draft":false,"prerelease":false,"assets":[]}`)
	})
	mux.HandleFunc("/repos/PowerShell/PowerShell/releases", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `[
			{"tag_name":"v7.7.0","draft":false,"prerelease":false,"assets":[]},
			{"tag_name":"v7.7.0-rc.1","draft":false,"prerelease":true,"assets":[{"name":"PowerShell-7.7.0-rc.1-win-x64.msi","browser_download_url":"https://mock/ps-rc.msi"}]},
			{"tag_name":"v7.6.10","draft":false,"prerelease":false,"assets":[{"name":"PowerShell-7.6.10-win-x64.msi","browser_download_url":"https://mock/PowerShell-7.6.10-win-x64.msi"}]},
			{"tag_name":"v7.5.4","draft":false,"prerelease":false,"assets":[{"name":"PowerShell-7.5.4-win-x64.msi","browser_download_url":"https://mock/PowerShell-7.5.4-win-x64.msi"}]}
		]`)
	})
	mux.HandleFunc("/repos/PowerShell/PowerShell/releases/tags/v7.4.6", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"tag_name":"v7.4.6","draft":false,"prerelease":false,"assets":[{"name":"PowerShell-7.4.6-win-x64.msi","browser_download_url":"https://mock/PowerShell-7.4.6-win-x64.msi"}]}`)
	})

	// 2. Web regex mock: unsorted version strings (ensuring semantic max 7.0.32 beats 7.0.9!)
	mux.HandleFunc("/zabbix/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `<a href="7.0.8/">7.0.8/</a> <a href="7.0.32/">7.0.32/</a> <a href="7.0.9/">7.0.9/</a>`)
	})
	mux.HandleFunc("/7zip/download.html", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `<h2>Download 7-Zip 26.06 (2026)</h2> <p>Download 7-Zip 19.00</p>`)
	})

	// 3. JSON API mock (Chrome evergreen & Firefox ESR)
	mux.HandleFunc("/chrome/releases", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"releases":[{"version":"159.0.8200.12"}]}`)
	})
	mux.HandleFunc("/firefox_versions.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"FIREFOX_ESR":"153.9.0esr"}`)
	})

	// 4. Custom template added later WITHOUT `upstream:` block:
	//    (a) GitHub release URL -> auto-inferred github_release
	mux.HandleFunc("/repos/acme/custom-agent/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"tag_name":"v2.4.0","draft":false,"prerelease":false,"assets":[{"name":"custom-agent-2.4.0-x64.msi","browser_download_url":"https://mock/custom-agent-2.4.0-x64.msi"}]}`)
	})
	//    (b) Winget custom template -> auto-inferred winget
	mux.HandleFunc("/repos/microsoft/winget-pkgs/contents/manifests/v/Vendor/Tool", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `[{"name":"1.9.0","type":"dir"},{"name":"1.12.3","type":"dir"},{"name":"1.13.0-beta1","type":"dir"}]`)
	})
	//    (c) Static vendor directory listing -> auto-inferred auto_url discovers newer version AND supports pinning!
	mux.HandleFunc("/vendor-releases/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `<a href="mytool-1.0.0-x64.msi">1.0.0</a> <a href="mytool-1.4.2-x64.msi">1.4.2</a>`)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	resolver := &Resolver{
		HTTPClient:       srv.Client(),
		GitHubAPIBaseURL: srv.URL,
		CacheTTL:         0,
	}
	ctx := context.Background()

	// Test 1: PowerShell empty-assets /releases/latest fallback + pinned tag lookup
	psTmpl, _ := Get("powershell-7")
	psRes, err := resolver.Resolve(ctx, psTmpl, "", true)
	if err != nil {
		t.Fatalf("PowerShell latest failed: %v", err)
	}
	if psRes.Version != "7.6.10" || psRes.DownloadURL != "https://mock/PowerShell-7.6.10-win-x64.msi" {
		t.Fatalf("unexpected PowerShell latest resolution: %+v", psRes)
	}
	psPin, err := resolver.Resolve(ctx, psTmpl, "7.4.6", true)
	if err != nil {
		t.Fatalf("PowerShell pin failed: %v", err)
	}
	if psPin.Mode != "pinned" || psPin.Version != "7.4.6" || psPin.DownloadURL != "https://mock/PowerShell-7.4.6-win-x64.msi" {
		t.Fatalf("unexpected PowerShell pin resolution: %+v", psPin)
	}

	// Test 2: Web regex semantic max sorting & {{version_compact}} pinning
	zbxCopy := *mustGetTemplate(t, "zabbix-agent2")
	zbxUp := *zbxCopy.Upstream
	zbxUp.CheckURL = srv.URL + "/zabbix/"
	zbxCopy.Upstream = &zbxUp
	zbxRes, err := resolver.Resolve(ctx, &zbxCopy, "", true)
	if err != nil {
		t.Fatalf("zabbix latest failed: %v", err)
	}
	if zbxRes.Version != "7.0.32" {
		t.Fatalf("expected semantic max 7.0.32 (not alphabetical 7.0.9), got %s", zbxRes.Version)
	}
	zbxPin, err := resolver.Resolve(ctx, &zbxCopy, "7.0.28", true)
	if err != nil {
		t.Fatalf("zabbix pin failed: %v", err)
	}
	if zbxPin.DownloadURL != "https://cdn.zabbix.com/zabbix/binaries/stable/7.0/7.0.28/zabbix_agent2-7.0.28-windows-amd64-openssl.msi" {
		t.Fatalf("unexpected zabbix pin URL: %s", zbxPin.DownloadURL)
	}

	szCopy := *mustGetTemplate(t, "7zip")
	szUp := *szCopy.Upstream
	szUp.CheckURL = srv.URL + "/7zip/download.html"
	szCopy.Upstream = &szUp
	szPin, err := resolver.Resolve(ctx, &szCopy, "24.09", true)
	if err != nil {
		t.Fatalf("7zip pin failed: %v", err)
	}
	if szPin.DownloadURL != "https://www.7-zip.org/a/7z2409-x64.msi" || szPin.Filename != "7z2409-x64.msi" {
		t.Fatalf("unexpected 7zip pin resolution: %+v", szPin)
	}

	// Test 3: JSON API (Firefox ESR clean + archive pin; Chrome evergreen pin guard)
	ffCopy := *mustGetTemplate(t, "firefox-esr")
	ffUp := *ffCopy.Upstream
	ffUp.CheckURL = srv.URL + "/firefox_versions.json"
	ffCopy.Upstream = &ffUp
	ffRes, err := resolver.Resolve(ctx, &ffCopy, "", true)
	if err != nil || ffRes.Version != "153.9.0" {
		t.Fatalf("firefox latest failed: res=%+v err=%v", ffRes, err)
	}
	ffPin, err := resolver.Resolve(ctx, &ffCopy, "128.5.0", true)
	if err != nil || ffPin.DownloadURL != "https://archive.mozilla.org/pub/firefox/releases/128.5.0esr/win64/en-US/Firefox%20Setup%20128.5.0esr.msi" {
		t.Fatalf("firefox pin failed: res=%+v err=%v", ffPin, err)
	}

	chCopy := *mustGetTemplate(t, "google-chrome")
	chUp := *chCopy.Upstream
	chUp.CheckURL = srv.URL + "/chrome/releases"
	chCopy.Upstream = &chUp
	// Pinning current evergreen version succeeds so it can be frozen in SeaweedFS
	if chPinCur, err := resolver.Resolve(ctx, &chCopy, "159.0.8200.12", true); err != nil || chPinCur.Mode != "pinned" {
		t.Fatalf("expected pinning current evergreen Chrome version to succeed, got %+v / %v", chPinCur, err)
	}
	// Pinning unarchived historical Chrome version without uploading binary returns clear actionable error
	if _, err := resolver.Resolve(ctx, &chCopy, "120.0.1.1", true); err == nil {
		t.Fatal("expected error when pinning unarchived Chrome version without source_url or upload")
	}

	// Test 4: Custom templates added later WITHOUT `upstream:` block!
	customGH, err := PreviewAndValidate(`
slug: custom-gh-agent
extends: msi
name: Custom GitHub Agent
version: "1.0.0"
download_url: https://github.com/acme/custom-agent/releases/download/v1.0.0/custom-agent-1.0.0-x64.msi
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Agent
`, nil, true)
	if err != nil {
		t.Fatalf("customGH PreviewAndValidate: %v", err)
	}
	if customGH.Upstream == nil || !customGH.Upstream.AutoInferred || customGH.Upstream.Provider != UpstreamGitHubRelease {
		t.Fatalf("expected auto-inferred github_release upstream, got %+v", customGH.Upstream)
	}
	ghAutoRes, err := resolver.Resolve(ctx, customGH, "", true)
	if err != nil || ghAutoRes.Version != "2.4.0" || ghAutoRes.DownloadURL != "https://mock/custom-agent-2.4.0-x64.msi" {
		t.Fatalf("auto-inferred custom GitHub latest failed: res=%+v err=%v", ghAutoRes, err)
	}

	customWinget, err := PreviewAndValidate(`
slug: custom-winget-tool
extends: winget
name: Custom Winget Tool
winget_id: Vendor.Tool
detection_rule:
  type: registry_uninstall
  display_name_contains: Vendor Tool
`, nil, true)
	if err != nil {
		t.Fatalf("customWinget PreviewAndValidate: %v", err)
	}
	wgRes, err := resolver.Resolve(ctx, customWinget, "", true)
	if err != nil || wgRes.Version != "1.12.3" {
		t.Fatalf("auto-inferred winget latest failed: res=%+v err=%v", wgRes, err)
	}

	customDir, err := PreviewAndValidate(fmt.Sprintf(`
slug: custom-vendor-tool
extends: msi
name: Custom Vendor Tool
version: "1.0.0"
download_url: %s/vendor-releases/mytool-1.0.0-x64.msi
filename: mytool-1.0.0-x64.msi
detection_rule:
  type: registry_uninstall
  display_name_contains: MyTool
`, srv.URL), nil, true)
	if err != nil {
		t.Fatalf("customDir PreviewAndValidate: %v", err)
	}
	dirRes, err := resolver.Resolve(ctx, customDir, "", true)
	if err != nil || dirRes.Version != "1.4.2" || dirRes.DownloadURL != srv.URL+"/vendor-releases/mytool-1.4.2-x64.msi" {
		t.Fatalf("auto-inferred directory listing latest failed: res=%+v err=%v", dirRes, err)
	}
	dirPin, err := resolver.Resolve(ctx, customDir, "1.2.5", true)
	if err != nil || dirPin.DownloadURL != srv.URL+"/vendor-releases/mytool-1.2.5-x64.msi" {
		t.Fatalf("auto-inferred directory template pin failed: res=%+v err=%v", dirPin, err)
	}
}

func mustGetTemplate(t *testing.T, slug string) *Template {
	t.Helper()
	tmpl, ok := Get(slug)
	if !ok {
		t.Fatalf("template %q not found", slug)
	}
	return tmpl
}
