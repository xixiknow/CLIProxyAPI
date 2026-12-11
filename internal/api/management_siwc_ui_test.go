package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInjectManagementSIWCControls(t *testing.T) {
	html := []byte(`<!doctype html><html><head><script>var s="</head>";</script></head><body><div id="app"></div></body></html>`)
	got := string(injectManagementSIWCControls(html))

	if !strings.Contains(got, managementSIWCUIScriptMarker) {
		t.Fatal("injected HTML missing SIWC script marker")
	}
	for _, want := range []string{
		"allow-siwc-for-codex-clients",
		"estimate-siwc-cache-write-tokens",
		"cfg-field-codexResponseSteering",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("injected HTML missing %q", want)
		}
	}
	for _, forbidden := range []string{"position:fixed", "siwc-fab"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("injected SIWC UI must not use floating button %q", forbidden)
		}
	}

	headOpenIdx := strings.Index(got, "<head>")
	scriptIdx := strings.Index(got, managementSIWCUIScriptMarker)
	appScriptIdx := strings.Index(got, `var s="</head>";`)
	if headOpenIdx < 0 || scriptIdx < 0 || appScriptIdx < 0 || !(headOpenIdx < scriptIdx && scriptIdx < appScriptIdx) {
		t.Fatalf("expected SIWC script right after <head> and before bundle script, head=%d siwc=%d app=%d", headOpenIdx, scriptIdx, appScriptIdx)
	}

	// Idempotent: second call must not duplicate the script.
	second := string(injectManagementSIWCControls([]byte(got)))
	if strings.Count(second, managementSIWCUIScriptMarker) != 1 {
		t.Fatalf("expected exactly 1 injected script, got %d", strings.Count(second, managementSIWCUIScriptMarker))
	}
}

func TestServeManagementControlPanelIncludesSIWCToggles(t *testing.T) {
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
	for _, want := range []string{"management app", managementSIWCUIScriptMarker, "allow-siwc-for-codex-clients", "estimate-siwc-cache-write-tokens"} {
		if !strings.Contains(body, want) {
			t.Fatalf("management.html missing %q", want)
		}
	}
}
