package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInjectManagementAuthFilesListControls(t *testing.T) {
	html := []byte(`<!doctype html><html><head><script>var s="</head>";</script></head><body><div id="app"></div></body></html>`)
	got := string(injectManagementAuthFilesListControls(
		injectManagementCodexAuthServiceControls(
			injectManagementSIWCControls(html),
		),
	))

	for _, want := range []string{
		managementAuthFilesListUIScriptMarker,
		managementCodexAuthServiceUIScriptMarker,
		managementSIWCUIScriptMarker,
		"AuthFilesToolbar-module__toolbar___",
		"AuthFilesPage-module__workbench___",
		"ProviderTabs-module__tabs___",
		"/v8/management/credentials",
		"/v8/management/credentials/status",
		"/v8/management/credentials/fields",
		"/v8/management/credentials/models",
		"/v8/management/credentials/download",
		"/v8/management/credentials/refresh",
		"/v8/management/credentials/verify",
		"/v8/management/credentials/codex-quota/refresh",
		"/v8/management/credentials/codex-quota/reset",
		"/v8/management/oauth/codex-auth-service/login",
		"/v8/management/oauth/codex-auth-service/accounts/relogin",
		"/v8/management/oauth/callback",
		"/v8/management/routing/cooldown/reset",
		"cpa_auth_files_list_prefs_v1",
		"每个 5H 窗口花费",
		"托管一键重登",
		"账密自动重登",
		"matchVaultProfileForFile",
		"prefer_personal",
		"prefer_organization",
		"留空使用已保存密码",
		"重登 Codex OAuth",
		"仅 SIWC",
		"按状态分组",
		"批量重置冷却",
		"批量查配额",
		"标准行",
		"超紧凑",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("injected HTML missing %q", want)
		}
	}

	headOpenIdx := strings.Index(got, "<head>")
	scriptIdx := strings.Index(got, managementAuthFilesListUIScriptMarker)
	appScriptIdx := strings.Index(got, `var s="</head>";`)
	if headOpenIdx < 0 || scriptIdx < 0 || appScriptIdx < 0 || !(headOpenIdx < scriptIdx && scriptIdx < appScriptIdx) {
		t.Fatalf("expected script right after <head> and before bundle script, head=%d script=%d app=%d", headOpenIdx, scriptIdx, appScriptIdx)
	}

	second := string(injectManagementAuthFilesListControls([]byte(got)))
	if strings.Count(second, managementAuthFilesListUIScriptMarker) != 1 {
		t.Fatalf("expected exactly 1 injected script, got %d", strings.Count(second, managementAuthFilesListUIScriptMarker))
	}
}

func TestInjectManagementAuthFilesListControlsFallbackPositions(t *testing.T) {
	bodyOnly := []byte(`<div>hello</div></body>`)
	gotBody := string(injectManagementAuthFilesListControls(bodyOnly))
	if !strings.Contains(gotBody, managementAuthFilesListUIScriptMarker) {
		t.Fatal("expected script injected before </body>")
	}
	if strings.Index(gotBody, managementAuthFilesListUIScriptMarker) > strings.Index(gotBody, "</body>") {
		t.Fatal("expected script before </body>")
	}

	plain := []byte(`<div>plain</div>`)
	gotPlain := string(injectManagementAuthFilesListControls(plain))
	if !strings.Contains(gotPlain, managementAuthFilesListUIScriptMarker) {
		t.Fatal("expected script appended when no head or body tag exists")
	}

	if len(injectManagementAuthFilesListControls(nil)) != 0 {
		t.Fatal("expected empty input to stay empty")
	}
}

func TestServeManagementControlPanelIncludesAuthFilesListUI(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-key")
	staticDir := t.TempDir()
	t.Setenv("MANAGEMENT_STATIC_PATH", staticDir)
	if err := os.WriteFile(filepath.Join(staticDir, "management.html"), []byte("<html><head></head><body><div>management app</div></body></html>"), 0o600); err != nil {
		t.Fatalf("failed to write management asset: %v", err)
	}

	server := newTestServerWithOptions(t)
	req := httptest.NewRequest(http.MethodGet, "/management.html", nil)
	rr := httptest.NewRecorder()
	server.engine.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rr.Code, http.StatusOK, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"management app",
		managementAuthFilesListUIScriptMarker,
		"AuthFilesToolbar-module__toolbar___",
		"/v8/management/credentials",
		"cpa-afl-view-switch",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("management.html missing %q", want)
		}
	}
}
