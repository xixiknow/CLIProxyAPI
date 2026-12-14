package management

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/proxypool"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type mockPoolProber struct {
	fn func(ctx context.Context, proxyURL string) proxypool.ProbeResult
}

func (m mockPoolProber) Probe(ctx context.Context, proxyURL string) proxypool.ProbeResult {
	return m.fn(ctx, proxyURL)
}

func newProxyTestRouter(t *testing.T, auths []*coreauth.Auth) (*gin.Engine, *Handler) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.yaml")
	cfg := &config.Config{
		AuthDir: tmpDir,
		SDKConfig: config.SDKConfig{
			ProxyURL: "",
		},
	}
	if errSave := config.SaveConfigPreserveComments(cfgPath, cfg, true); errSave != nil {
		// Seed a minimal v8 config file when SaveConfigPreserveComments expects an existing file.
		cfgPath = filepath.Join(tmpDir, "config.yaml")
	}

	authMgr := coreauth.NewManager(nil, nil, nil)
	for _, a := range auths {
		if _, errReg := authMgr.Register(context.Background(), a); errReg != nil {
			t.Fatalf("register auth %s: %v", a.ID, errReg)
		}
	}

	h := NewHandler(cfg, cfgPath, authMgr)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc := proxypool.NewService(
		proxypool.NewFileStore(filepath.Join(tmpDir, "proxies.json")),
		proxypool.WithNowFunc(func() time.Time { return now }),
		proxypool.WithProber(mockPoolProber{fn: func(_ context.Context, _ string) proxypool.ProbeResult {
			return proxypool.ProbeResult{
				Success:     true,
				LatencyMs:   75,
				ExitIP:      "209.39.16.46",
				Country:     "United States",
				CountryCode: "US",
				TestedAt:    now.Unix(),
			}
		}}),
	)
	h.SetProxyPoolService(svc)

	r := gin.New()
	v8 := r.Group("/v8/management")
	v8.Use(func(c *gin.Context) {
		c.Set(ConfigV8ContextKey, true)
	})
	v8.GET("/proxies", h.ListProxies)
	v8.GET("/proxies/options", h.ListProxyOptions)
	v8.GET("/proxies/export", h.ExportProxies)
	v8.POST("/proxies", h.CreateProxy)
	v8.POST("/proxies/batch", h.BatchCreateProxies)
	v8.POST("/proxies/batch-delete", h.BatchDeleteProxies)
	v8.POST("/proxies/batch-test", h.BatchTestProxies)
	v8.POST("/proxies/import", h.ImportProxies)
	v8.GET("/proxies/:id", h.GetProxy)
	v8.PUT("/proxies/:id", h.UpdateProxy)
	v8.DELETE("/proxies/:id", h.DeleteProxy)
	v8.POST("/proxies/:id/test", h.TestProxy)
	v8.GET("/proxies/:id/accounts", h.GetProxyAccounts)
	v8.POST("/proxies/:id/set-global", h.SetGlobalProxy)
	v8.POST("/oauth/auth-url", h.StartOAuthV8)
	return r, h
}

func doProxyJSONReq(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		raw, errMarshal := json.Marshal(body)
		if errMarshal != nil {
			t.Fatalf("marshal body: %v", errMarshal)
		}
		buf.Write(raw)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestProxyEndpointsCRUDRedactionAndBindings(t *testing.T) {
	boundAuth := &coreauth.Auth{
		ID:       "codex-acc-1.json",
		FileName: "codex-acc-1.json",
		Provider: "codex",
		Label:    "work",
		ProxyURL: "socks5://user1:supersecretpw@209.39.16.46:443",
		Status:   coreauth.StatusActive,
	}
	r, _ := newProxyTestRouter(t, []*coreauth.Auth{boundAuth})

	// 1. Create proxy with secret password.
	createRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/proxies", map[string]any{
		"name":     "salt-lake",
		"protocol": "socks5",
		"host":     "209.39.16.46",
		"port":     443,
		"username": "user1",
		"password": "supersecretpw",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), "supersecretpw") {
		t.Fatalf("create response leaked plaintext password: %s", createRec.Body.String())
	}
	var created ProxyDTO
	if errUnmarshal := json.Unmarshal(createRec.Body.Bytes(), &created); errUnmarshal != nil {
		t.Fatalf("unmarshal created: %v", errUnmarshal)
	}
	if !created.HasPassword || created.AccountCount != 1 {
		t.Fatalf("expected has_password=true and account_count=1, got %+v", created)
	}

	// 2. List and Options must never leak plaintext password.
	listRec := doProxyJSONReq(t, r, http.MethodGet, "/v8/management/proxies", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d", listRec.Code)
	}
	if strings.Contains(listRec.Body.String(), "supersecretpw") {
		t.Fatalf("list response leaked plaintext password")
	}

	optRec := doProxyJSONReq(t, r, http.MethodGet, "/v8/management/proxies/options", nil)
	if optRec.Code != http.StatusOK || strings.Contains(optRec.Body.String(), "supersecretpw") {
		t.Fatalf("options failed or leaked password: code=%d body=%s", optRec.Code, optRec.Body.String())
	}

	// 3. Test proxy connectivity.
	testRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/proxies/"+created.ID+"/test", nil)
	if testRec.Code != http.StatusOK || !strings.Contains(testRec.Body.String(), `"latency_ms":75`) {
		t.Fatalf("test proxy unexpected response: code=%d body=%s", testRec.Code, testRec.Body.String())
	}

	// 4. Get bound accounts.
	accRec := doProxyJSONReq(t, r, http.MethodGet, "/v8/management/proxies/"+created.ID+"/accounts", nil)
	if accRec.Code != http.StatusOK || !strings.Contains(accRec.Body.String(), "codex-acc-1.json") {
		t.Fatalf("get accounts unexpected response: code=%d body=%s", accRec.Code, accRec.Body.String())
	}

	// 5. Delete without force must return 409 because 1 credential is bound.
	delRec := doProxyJSONReq(t, r, http.MethodDelete, "/v8/management/proxies/"+created.ID, nil)
	if delRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict for bound proxy delete, got %d body=%s", delRec.Code, delRec.Body.String())
	}

	// 6. Force delete succeeds.
	forceRec := doProxyJSONReq(t, r, http.MethodDelete, "/v8/management/proxies/"+created.ID+"?force=true", nil)
	if forceRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on force delete, got %d body=%s", forceRec.Code, forceRec.Body.String())
	}
}

func TestProxyImportSub2APIAndStartOAuthV8ProxyID(t *testing.T) {
	r, _ := newProxyTestRouter(t, nil)

	sub2apiPayload := map[string]any{
		"exported_at": "2026-12-10T13:32:15Z",
		"proxies": []map[string]any{
			{
				"proxy_key":     "socks5|161.77.70.195|50101|Uhfs7i2B|Tvr5UWxBdZ",
				"name":          "default",
				"protocol":      "socks5",
				"host":          "161.77.70.195",
				"port":          50101,
				"username":      "Uhfs7i2B",
				"password":      "Tvr5UWxBdZ",
				"status":        "active",
				"fallback_mode": "none",
			},
			{
				"proxy_key":     "socks5|204.245.141.14|4000|u2|p2",
				"name":          "inactive-node",
				"protocol":      "socks5",
				"host":          "204.245.141.14",
				"port":          4000,
				"username":      "u2",
				"password":      "p2",
				"status":        "inactive",
				"fallback_mode": "none",
			},
		},
		"accounts": []any{},
	}

	impRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/proxies/import", sub2apiPayload)
	if impRec.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", impRec.Code, impRec.Body.String())
	}
	var impRes proxypool.ImportResult
	if errUnmarshal := json.Unmarshal(impRec.Body.Bytes(), &impRes); errUnmarshal != nil {
		t.Fatalf("unmarshal import result: %v", errUnmarshal)
	}
	if impRes.Created != 2 || impRes.Failed != 0 {
		t.Fatalf("unexpected import result: %+v", impRes)
	}

	// Query options (only active).
	optRec := doProxyJSONReq(t, r, http.MethodGet, "/v8/management/proxies/options", nil)
	var optResp struct {
		Items []ProxyOptionDTO `json:"items"`
	}
	if errUnmarshal := json.Unmarshal(optRec.Body.Bytes(), &optResp); errUnmarshal != nil {
		t.Fatalf("unmarshal options: %v", errUnmarshal)
	}
	if len(optResp.Items) != 1 || optResp.Items[0].Name != "default" {
		t.Fatalf("expected 1 active option 'default', got %+v", optResp.Items)
	}
	activeID := optResp.Items[0].ID

	// StartOAuthV8 must reject proxy_id in query string.
	qRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/oauth/auth-url?proxy_id="+activeID, map[string]any{"provider": "codex"})
	if qRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when proxy_id is in query string, got %d", qRec.Code)
	}

	// StartOAuthV8 must reject conflicting proxy_id and proxy_url.
	cRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/oauth/auth-url", map[string]any{
		"provider":  "codex",
		"proxy_id":  activeID,
		"proxy_url": "socks5://1.2.3.4:1080",
	})
	if cRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for conflicting proxy_id and proxy_url, got %d", cRec.Code)
	}

	// StartOAuthV8 must reject unknown proxy_id with 404.
	nfRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/oauth/auth-url", map[string]any{
		"provider": "codex",
		"proxy_id": "nonexistent-id",
	})
	if nfRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown proxy_id, got %d body=%s", nfRec.Code, nfRec.Body.String())
	}

	// Find inactive proxy ID and ensure StartOAuthV8 rejects it with 400.
	allRec := doProxyJSONReq(t, r, http.MethodGet, "/v8/management/proxies/options?status=all", nil)
	var allResp struct {
		Items []ProxyOptionDTO `json:"items"`
	}
	_ = json.Unmarshal(allRec.Body.Bytes(), &allResp)
	var inactiveID string
	for _, item := range allResp.Items {
		if item.Status == proxypool.StatusInactive {
			inactiveID = item.ID
		}
	}
	if inactiveID == "" {
		t.Fatalf("inactive proxy not found in status=all options")
	}
	inactRec := doProxyJSONReq(t, r, http.MethodPost, "/v8/management/oauth/auth-url", map[string]any{
		"provider": "codex",
		"proxy_id": inactiveID,
	})
	if inactRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for inactive proxy_id, got %d body=%s", inactRec.Code, inactRec.Body.String())
	}
}
