package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInjectManagementCodexAuthServiceControls(t *testing.T) {
	html := []byte(`<!doctype html><html><head><script>var s="</head>";</script></head><body><div id="app"></div></body></html>`)
	got := string(injectManagementCodexAuthServiceControls(injectManagementSIWCControls(html)))

	for _, want := range []string{
		managementCodexAuthServiceUIScriptMarker,
		managementSIWCUIScriptMarker,
		"/v8/management/oauth/codex-auth-service/login",
		"/v8/management/oauth/codex-auth-service/siwc-bind",
		"/v8/management/oauth/codex-auth-service/accounts",
		"/v8/management/oauth/codex-auth-service/accounts/relogin",
		"OAuthFlowDialog-module__dialog___",
		"LoginProxyField-module__root___",
		"cfg-field-codexAuthService",
		"批量导入",
		"自动绑定 (Auth Service)",
		"granting_consent",
		"AUTH_ALLOW_DIRECT=true",
		"auto_relogin_enabled",
		"save_for_auto_relogin",
		"登录状态维护列表",
		"批量录入账密/MFA",
		"findVaultAccountForTarget",
		"login_codex",
		"浏览器独立登录 SIWC",
		"__standalone__",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("injected HTML missing %q", want)
		}
	}
	for _, forbidden := range []string{"position:fixed", "cas-fab", "siwc-fab"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("injected UI must not contain floating widget token %q", forbidden)
		}
	}

	headOpenIdx := strings.Index(got, "<head>")
	scriptIdx := strings.Index(got, managementCodexAuthServiceUIScriptMarker)
	appScriptIdx := strings.Index(got, `var s="</head>";`)
	if headOpenIdx < 0 || scriptIdx < 0 || appScriptIdx < 0 || !(headOpenIdx < scriptIdx && scriptIdx < appScriptIdx) {
		t.Fatalf("expected script right after <head> and before bundle script, head=%d script=%d app=%d", headOpenIdx, scriptIdx, appScriptIdx)
	}

	second := string(injectManagementCodexAuthServiceControls([]byte(got)))
	if strings.Count(second, managementCodexAuthServiceUIScriptMarker) != 1 {
		t.Fatalf("expected exactly 1 injected script, got %d", strings.Count(second, managementCodexAuthServiceUIScriptMarker))
	}
}

func TestServeManagementControlPanelIncludesCodexAuthServiceUI(t *testing.T) {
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
		managementCodexAuthServiceUIScriptMarker,
		"/v8/management/oauth/codex-auth-service/login",
		"OAuthFlowDialog-module__dialog___",
		"AUTH_ALLOW_DIRECT=true",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("management.html missing %q", want)
		}
	}
}
