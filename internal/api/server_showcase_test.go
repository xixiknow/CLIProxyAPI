package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	sdkaccess "github.com/router-for-me/CLIProxyAPI/v8/sdk/access"
)

func TestSmartOpsManagementIsolationWithoutDatabase(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "fixture-admin")
	t.Setenv("CPA_SMARTOPS_DATABASE_URL", "")
	cfg := &config.Config{}
	cfg.SmartOps.Enabled = true
	server := newTestServerWithConfig(t, cfg)
	t.Cleanup(server.smartOps.Close)
	get := func(path, key string, status int) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.RemoteAddr = "127.0.0.1:12345"
		if key != "" {
			request.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		server.engine.ServeHTTP(w, request)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	const capabilities = "/v8/management/smart-ops/capabilities"
	const gallery = "/pelican-showcase/data"
	get("/healthz", "", 200)
	get(capabilities, "", 401)
	get(capabilities, "key-1", 401)
	response := get(capabilities, "fixture-admin", 200)
	if !ojson.Get(response, "enabled").Bool() || ojson.Get(response, "ready").Bool() {
		t.Fatal(response)
	}
	get("/v8/management/smart-ops/accounts", "fixture-admin", 503)
	get(gallery, "fixture-admin", 401)
	get(gallery, "key-1", 401)
	provider := &revocableServerAccessProvider{}
	server.accessManager.SetProviders([]sdkaccess.Provider{provider})
	get(gallery, "key-1", 503)
	get("/v1/models", "key-1", 200)
	provider.revoked.Store(true)
	get(gallery, "key-1", 401)
	get("/healthz", "", 200)
}
