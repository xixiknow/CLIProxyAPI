package management

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	sdkAuth "github.com/router-for-me/CLIProxyAPI/v8/sdk/auth"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type stubCodexAuthServiceRunner struct {
	mu              sync.Mutex
	capturedReq     codex.AuthServiceRequest
	capturedSIWCReq codex.AuthServiceRequest
	canceledIDs     []string
	fn              func(ctx context.Context, req codex.AuthServiceRequest, expectedState string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error)
	siwcFn          func(ctx context.Context, req codex.AuthServiceRequest, expectedState, expectedRedirectURI string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error)
}

func (s *stubCodexAuthServiceRunner) Authenticate(ctx context.Context, req codex.AuthServiceRequest, expectedState string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error) {
	s.mu.Lock()
	s.capturedReq = req
	fn := s.fn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req, expectedState, opts)
	}
	if opts.OnProgress != nil {
		opts.OnProgress("identifying")
		opts.OnProgress("selecting_workspace")
	}
	return &codex.AuthServiceCallbackResult{
		TaskID:      req.TaskID,
		CallbackURL: "http://localhost:1455/auth/callback?code=auth_code_ok&state=" + expectedState,
		Code:        "auth_code_ok",
		SelectedWorkspace: &codex.AuthServiceWorkspace{
			ID:   "ws_auto_1",
			Kind: "organization",
			Name: "Org One",
		},
		SelectionReason: "organization_preferred",
		CandidateCount:  2,
	}, nil
}

func (s *stubCodexAuthServiceRunner) AuthenticateSIWC(ctx context.Context, req codex.AuthServiceRequest, expectedState, expectedRedirectURI string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error) {
	s.mu.Lock()
	s.capturedSIWCReq = req
	fn := s.siwcFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req, expectedState, expectedRedirectURI, opts)
	}
	if opts.OnProgress != nil {
		opts.OnProgress("selecting_workspace")
		opts.OnProgress("granting_consent")
	}
	if expectedRedirectURI == "" {
		expectedRedirectURI = codex.SIWCRedirectURI
	}
	return &codex.AuthServiceCallbackResult{
		TaskID:      req.TaskID,
		CallbackURL: expectedRedirectURI + "?code=siwc_code_ok&state=" + expectedState + "&iss=https%3A%2F%2Fauth.openai.com&client_id=oaiapp_siwcclient1234",
		Code:        "siwc_code_ok",
		ClientID:    "oaiapp_siwcclient1234",
		SelectedWorkspace: &codex.AuthServiceWorkspace{
			ID:   "ws_auto_1",
			Kind: "organization",
			Name: "Org One",
		},
		SelectionReason: "explicit_id",
		CandidateCount:  1,
	}, nil
}

func (s *stubCodexAuthServiceRunner) CancelTask(_ context.Context, taskID string) error {
	s.mu.Lock()
	s.canceledIDs = append(s.canceledIDs, taskID)
	s.mu.Unlock()
	return nil
}

type stubCodexAuthServiceOAuth struct {
	proxyURL string
}

func (s *stubCodexAuthServiceOAuth) GenerateAuthURL(state string, pkceCodes *codex.PKCECodes) (string, error) {
	return codex.NewCodexAuth(nil).GenerateAuthURL(state, pkceCodes)
}

func (s *stubCodexAuthServiceOAuth) ExchangeCodeForTokens(_ context.Context, code string, _ *codex.PKCECodes) (*codex.CodexAuthBundle, error) {
	return &codex.CodexAuthBundle{
		TokenData: codex.CodexTokenData{
			AccessToken:  "access_" + code,
			RefreshToken: "refresh_" + code,
			IDToken:      "id_token_" + code,
			Email:        "alice@example.com",
			AccountID:    "ws_auto_1",
			PlanType:     "team",
			Expire:       time.Now().Add(time.Hour).Format(time.RFC3339),
		},
		LastRefresh: time.Now().Format(time.RFC3339),
	}, nil
}

func (s *stubCodexAuthServiceOAuth) CreateTokenStorage(bundle *codex.CodexAuthBundle) *codex.CodexTokenStorage {
	return codex.NewCodexAuth(nil).CreateTokenStorage(bundle)
}

func TestCodexAuthServiceConfigEndpointsMaskAndPersistToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("config-version: 8\nserver:\n  port: 8317\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(cfg, cfgPath, nil)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(ConfigV8ContextKey, true)
		c.Next()
	})
	router.GET("/v8/management/oauth/codex-auth-service/config", h.GetCodexAuthServiceConfig)
	router.PUT("/v8/management/oauth/codex-auth-service/config", h.PutCodexAuthServiceConfig)

	// Update config with base_url and service_token.
	putBody := `{"base_url":"http://127.0.0.1:8788/","service_token":"secret-token-value-1234567890123456","workspace_policy":"prefer_organization"}`
	req := httptest.NewRequest(http.MethodPut, "/v8/management/oauth/codex-auth-service/config", strings.NewReader(putBody))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "secret-token-value") {
		t.Fatalf("PUT response leaked raw service_token: %s", rr.Body.String())
	}

	// Subsequent PUT with empty service_token must preserve existing token.
	putBody2 := `{"base_url":"http://127.0.0.1:8788","service_token":"","workspace_policy":"auto"}`
	req2 := httptest.NewRequest(http.MethodPut, "/v8/management/oauth/codex-auth-service/config", strings.NewReader(putBody2))
	req2.Header.Set("Content-Type", "application/json")
	rr2 := httptest.NewRecorder()
	router.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("PUT 2 status=%d body=%s", rr2.Code, rr2.Body.String())
	}

	// GET must report configured=true and never expose the raw token.
	reqGet := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/codex-auth-service/config", nil)
	rrGet := httptest.NewRecorder()
	router.ServeHTTP(rrGet, reqGet)
	if rrGet.Code != http.StatusOK {
		t.Fatalf("GET status=%d body=%s", rrGet.Code, rrGet.Body.String())
	}
	if strings.Contains(rrGet.Body.String(), "secret-token-value") {
		t.Fatalf("GET response leaked raw service_token: %s", rrGet.Body.String())
	}
	var view codexAuthServiceConfigView
	if errUnmarshal := json.Unmarshal(rrGet.Body.Bytes(), &view); errUnmarshal != nil {
		t.Fatal(errUnmarshal)
	}
	if !view.Configured || !view.HasServiceToken || view.BaseURL != "http://127.0.0.1:8788" || view.WorkspacePolicy != "auto" {
		t.Fatalf("unexpected view: %#v", view)
	}

	// Verify persisted YAML reloads the token properly.
	reloaded, errReload := config.LoadConfig(cfgPath)
	if errReload != nil {
		t.Fatal(errReload)
	}
	if reloaded.Codex.AuthService.ServiceToken != "secret-token-value-1234567890123456" {
		t.Fatalf("reloaded service token mismatch: %q", reloaded.Codex.AuthService.ServiceToken)
	}
}

func TestCodexAuthServiceLoginProxyResolutionAndCompletion(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	origVerifyFn := verifyCodexAuthServiceIDToken
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
		verifyCodexAuthServiceIDToken = origVerifyFn
	})

	tests := []struct {
		name               string
		globalProxy        string
		requestProxy       string
		wantProxyMode      string
		wantSentProxy      string
		wantSavedCredProxy string
	}{
		{
			name:               "direct when both session and global proxy empty",
			globalProxy:        "",
			requestProxy:       "",
			wantProxyMode:      "direct",
			wantSentProxy:      "",
			wantSavedCredProxy: "",
		},
		{
			name:               "falls back to global proxy when session proxy empty",
			globalProxy:        "http://127.0.0.1:7890",
			requestProxy:       "",
			wantProxyMode:      "global_proxy",
			wantSentProxy:      "http://127.0.0.1:7890",
			wantSavedCredProxy: "",
		},
		{
			name:               "prefers session proxy and saves on credential",
			globalProxy:        "http://127.0.0.1:7890",
			requestProxy:       "socks5://127.0.0.1:1080",
			wantProxyMode:      "session_proxy",
			wantSentProxy:      "socks5://127.0.0.1:1080",
			wantSavedCredProxy: "socks5://127.0.0.1:1080",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			authDir := t.TempDir()
			tokenStore := sdkAuth.NewFileTokenStore()
			tokenStore.SetBaseDir(authDir)
			manager := coreauth.NewManager(tokenStore, nil, nil)

			cfg := &config.Config{
				SDKConfig: config.SDKConfig{ProxyURL: tc.globalProxy},
				AuthDir:   authDir,
				Codex: config.CodexConfig{
					AuthService: config.CodexAuthServiceConfig{
						BaseURL:      "http://127.0.0.1:8788",
						ServiceToken: "0123456789abcdef0123456789abcdef",
					},
				},
			}

			runner := &stubCodexAuthServiceRunner{}
			newCodexAuthServiceRunner = func(_, _ string) (codexAuthServiceRunner, error) {
				return runner, nil
			}
			var exchangeProxySeen string
			newCodexOAuthService = func(c *config.Config) codexOAuthService {
				if c != nil {
					exchangeProxySeen = strings.TrimSpace(c.ProxyURL)
				}
				return &stubCodexAuthServiceOAuth{proxyURL: exchangeProxySeen}
			}
			verifyCodexAuthServiceIDToken = func(_ context.Context, _ *http.Client, _ string, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
				return &codex.VerifiedCodexIdentity{
					Subject:   "sub-1",
					Email:     expectedEmail,
					AccountID: expectedAccountID,
					PlanType:  "team",
				}, nil
			}

			h := NewHandler(cfg, "", manager)
			h.tokenStore = tokenStore

			router := gin.New()
			router.POST("/v8/management/oauth/codex-auth-service/login", h.StartCodexAuthServiceLogin)
			router.GET("/v8/management/oauth/status", h.GetAuthStatus)

			payload, _ := json.Marshal(map[string]any{
				"email":     "alice@example.com",
				"password":  "correct-password",
				"proxy_url": tc.requestProxy,
			})
			req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("login status=%d body=%s", rr.Code, rr.Body.String())
			}

			var startResp struct {
				Status    string `json:"status"`
				State     string `json:"state"`
				TaskID    string `json:"task_id"`
				ProxyMode string `json:"proxy_mode"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &startResp); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { CancelOAuthSession(startResp.State) })
			if startResp.Status != "ok" || startResp.State == "" || startResp.ProxyMode != tc.wantProxyMode {
				t.Fatalf("unexpected start response: %#v", startResp)
			}

			// Poll until completed.
			deadline := time.Now().Add(5 * time.Second)
			var statusBody map[string]any
			for time.Now().Before(deadline) {
				pollReq := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+startResp.State, nil)
				pollRR := httptest.NewRecorder()
				router.ServeHTTP(pollRR, pollReq)
				if err := json.Unmarshal(pollRR.Body.Bytes(), &statusBody); err != nil {
					t.Fatal(err)
				}
				if statusBody["status"] != "wait" {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if statusBody["status"] != "ok" {
				t.Fatalf("expected status=ok, got %#v", statusBody)
			}

			runner.mu.Lock()
			gotSentProxy := runner.capturedReq.ProxyURL
			runner.mu.Unlock()
			if gotSentProxy != tc.wantSentProxy {
				t.Fatalf("auth-service request ProxyURL = %q, want %q", gotSentProxy, tc.wantSentProxy)
			}
			if exchangeProxySeen != tc.wantSentProxy {
				t.Fatalf("token exchange ProxyURL = %q, want %q", exchangeProxySeen, tc.wantSentProxy)
			}

			authID, _ := statusBody["auth_id"].(string)
			if authID == "" {
				t.Fatalf("missing auth_id in completion status: %#v", statusBody)
			}
			savedAuth, ok := manager.GetByID(authID)
			if !ok || savedAuth == nil {
				t.Fatalf("expected saved auth %q in manager", authID)
			}
			if savedAuth.ProxyURL != tc.wantSavedCredProxy {
				t.Fatalf("saved credential ProxyURL = %q, want %q", savedAuth.ProxyURL, tc.wantSavedCredProxy)
			}
		})
	}
}

func TestCodexAuthServiceDirectErrorIncludesAllowDirectHint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
	})

	runner := &stubCodexAuthServiceRunner{
		fn: func(_ context.Context, _ codex.AuthServiceRequest, _ string, _ codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error) {
			return nil, &codex.AuthServiceError{Code: "invalid_request", StatusCode: http.StatusUnprocessableEntity}
		},
	}
	newCodexAuthServiceRunner = func(_, _ string) (codexAuthServiceRunner, error) { return runner, nil }
	newCodexOAuthService = func(_ *config.Config) codexOAuthService { return &stubCodexAuthServiceOAuth{} }

	cfg := &config.Config{
		AuthDir: t.TempDir(),
		Codex: config.CodexConfig{
			AuthService: config.CodexAuthServiceConfig{
				BaseURL:      "http://127.0.0.1:8788",
				ServiceToken: "0123456789abcdef0123456789abcdef",
			},
		},
	}
	h := NewHandler(cfg, "", nil)
	router := gin.New()
	router.POST("/v8/management/oauth/codex-auth-service/login", h.StartCodexAuthServiceLogin)
	router.GET("/v8/management/oauth/status", h.GetAuthStatus)

	req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", strings.NewReader(`{"email":"a@b.com","password":"pw"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected status=%d body=%s", rr.Code, rr.Body.String())
	}
	var startResp struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &startResp)
	t.Cleanup(func() { CancelOAuthSession(startResp.State) })

	deadline := time.Now().Add(3 * time.Second)
	var statusBody map[string]any
	for time.Now().Before(deadline) {
		pollReq := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+startResp.State, nil)
		pollRR := httptest.NewRecorder()
		router.ServeHTTP(pollRR, pollReq)
		_ = json.Unmarshal(pollRR.Body.Bytes(), &statusBody)
		if statusBody["status"] != "wait" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	errStr, _ := statusBody["error"].(string)
	if statusBody["status"] != "error" || !strings.Contains(errStr, "AUTH_ALLOW_DIRECT=true") {
		t.Fatalf("expected AUTH_ALLOW_DIRECT=true hint in error status, got %#v", statusBody)
	}
}

type stubCodexAuthServiceSIWC struct{}

func (s *stubCodexAuthServiceSIWC) GenerateSIWCAuthURL(state, nonce, deviceID, redirectURI string, pkce *codex.PKCECodes) (string, error) {
	return codex.NewCodexAuth(nil).GenerateSIWCAuthURL(state, nonce, deviceID, redirectURI, pkce)
}

func (s *stubCodexAuthServiceSIWC) ExchangeSIWCCodeForTokens(_ context.Context, code, clientID, _, deviceID string, _ *codex.PKCECodes) (*codex.CodexSIWCTokenData, error) {
	now := time.Now()
	return &codex.CodexSIWCTokenData{
		AccessToken:  "siwc_access_" + code,
		RefreshToken: "siwc_refresh_" + code,
		IDToken:      "siwc_id_" + code,
		ClientID:     clientID,
		Scope:        codex.SIWCScope,
		Scopes:       strings.Fields(codex.SIWCScope),
		Expire:       now.Add(55 * time.Minute).Format(time.RFC3339),
		ExpiresAt:    now.Add(60 * time.Minute).Format(time.RFC3339),
		LastRefresh:  now.Format(time.RFC3339),
		DeviceID:     deviceID,
	}, nil
}

func TestCodexAuthServiceSIWCBindEndpointAndCombinedLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	origVerifyFn := verifyCodexAuthServiceIDToken
	origSIWCVerifyFn := verifyCodexAuthServiceSIWCIDToken
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
		verifyCodexAuthServiceIDToken = origVerifyFn
		verifyCodexAuthServiceSIWCIDToken = origSIWCVerifyFn
	})

	authDir := t.TempDir()
	tokenStore := sdkAuth.NewFileTokenStore()
	tokenStore.SetBaseDir(authDir)
	manager := coreauth.NewManager(tokenStore, nil, nil)

	cfg := &config.Config{
		AuthDir: authDir,
		Codex: config.CodexConfig{
			AuthService: config.CodexAuthServiceConfig{
				BaseURL:      "http://127.0.0.1:8788",
				ServiceToken: "0123456789abcdef0123456789abcdef",
			},
		},
	}
	manager.SetConfig(cfg)

	runner := &stubCodexAuthServiceRunner{}
	newCodexAuthServiceRunner = func(_, _ string) (codexAuthServiceRunner, error) { return runner, nil }
	newCodexOAuthService = func(_ *config.Config) codexOAuthService { return &stubCodexAuthServiceOAuth{} }
	verifyCodexAuthServiceIDToken = func(_ context.Context, _ *http.Client, _ string, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{Subject: "sub-1", Email: expectedEmail, AccountID: expectedAccountID, PlanType: "team"}, nil
	}
	verifyCodexAuthServiceSIWCIDToken = func(_ context.Context, _ *http.Client, _, issuedClientID, expectedNonce, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		if issuedClientID != "oaiapp_siwcclient1234" || expectedNonce == "" {
			t.Errorf("unexpected SIWC verify args: clientID=%q nonce=%q", issuedClientID, expectedNonce)
		}
		return &codex.VerifiedCodexIdentity{Subject: "sub-1", Email: expectedEmail, AccountID: expectedAccountID, PlanType: "team"}, nil
	}

	h := NewHandler(cfg, "", manager)
	h.tokenStore = tokenStore
	h.siwcOAuthFactory = func(_ *config.Config, _ string) siwcOAuthService { return &stubCodexAuthServiceSIWC{} }

	router := gin.New()
	router.POST("/v8/management/oauth/codex-auth-service/login", h.StartCodexAuthServiceLogin)
	router.POST("/v8/management/oauth/codex-auth-service/siwc-bind", h.StartCodexAuthServiceSIWCBind)
	router.GET("/v8/management/oauth/status", h.GetAuthStatus)

	// 1) Combined Codex login + SIWC bind in one shot.
	loginPayload := `{"email":"alice@example.com","password":"secret","bind_siwc":true,"agent_name":"CLIProxyAPI"}`
	req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", strings.NewReader(loginPayload))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("combined login status=%d body=%s", rr.Code, rr.Body.String())
	}
	var startResp struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &startResp)
	t.Cleanup(func() { CancelOAuthSession(startResp.State) })

	deadline := time.Now().Add(5 * time.Second)
	var statusBody map[string]any
	for time.Now().Before(deadline) {
		pollReq := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+startResp.State, nil)
		pollRR := httptest.NewRecorder()
		router.ServeHTTP(pollRR, pollReq)
		_ = json.Unmarshal(pollRR.Body.Bytes(), &statusBody)
		if statusBody["status"] != "wait" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if statusBody["status"] != "ok" || statusBody["siwc_bound"] != true || statusBody["siwc_client_id"] != "oaiapp_siwcclient1234" {
		t.Fatalf("expected combined login+SIWC ok, got %#v", statusBody)
	}
	authID, _ := statusBody["auth_id"].(string)
	savedAuth, ok := manager.GetByID(authID)
	if !ok || savedAuth == nil || savedAuth.Metadata["use_siwc"] != true {
		t.Fatalf("expected saved auth %q to have use_siwc=true, got %#v", authID, savedAuth)
	}

	// 2) Standalone SIWC bind on existing credential (omitting email and proxy -> uses credential email and direct proxy).
	bindPayload, _ := json.Marshal(map[string]any{
		"name":     authID,
		"password": "secret",
	})
	reqBind := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/siwc-bind", bytes.NewReader(bindPayload))
	reqBind.Header.Set("Content-Type", "application/json")
	rrBind := httptest.NewRecorder()
	router.ServeHTTP(rrBind, reqBind)
	if rrBind.Code != http.StatusOK {
		t.Fatalf("standalone siwc-bind status=%d body=%s", rrBind.Code, rrBind.Body.String())
	}
	var bindStart struct {
		State     string `json:"state"`
		ProxyMode string `json:"proxy_mode"`
	}
	_ = json.Unmarshal(rrBind.Body.Bytes(), &bindStart)
	t.Cleanup(func() { CancelOAuthSession(bindStart.State) })
	if bindStart.ProxyMode != "direct" {
		t.Fatalf("expected direct proxy_mode, got %q", bindStart.ProxyMode)
	}

	deadline = time.Now().Add(5 * time.Second)
	var bindStatus map[string]any
	for time.Now().Before(deadline) {
		pollReq := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+bindStart.State, nil)
		pollRR := httptest.NewRecorder()
		router.ServeHTTP(pollRR, pollReq)
		_ = json.Unmarshal(pollRR.Body.Bytes(), &bindStatus)
		if bindStatus["status"] != "wait" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bindStatus["status"] != "ok" || bindStatus["siwc_bound"] != true || bindStatus["siwc_client_id"] != "oaiapp_siwcclient1234" {
		t.Fatalf("expected standalone SIWC bind ok, got %#v", bindStatus)
	}
	runner.mu.Lock()
	gotSIWCEmail := runner.capturedSIWCReq.Email
	gotSIWCAccount := runner.capturedSIWCReq.ExpectedAccountID
	runner.mu.Unlock()
	if gotSIWCEmail != "alice@example.com" || gotSIWCAccount != "ws_auto_1" {
		t.Fatalf("expected SIWC bind request email=alice@example.com expected_account_id=ws_auto_1, got (%q, %q)", gotSIWCEmail, gotSIWCAccount)
	}
}

func TestCodexAuthServiceLoginAutoSavesToVaultAndAllowsPasswordlessRelogin(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	origVerifyFn := verifyCodexAuthServiceIDToken
	origSIWCVerifyFn := verifyCodexAuthServiceSIWCIDToken
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
		verifyCodexAuthServiceIDToken = origVerifyFn
		verifyCodexAuthServiceSIWCIDToken = origSIWCVerifyFn
	})

	authDir := t.TempDir()
	tokenStore := sdkAuth.NewFileTokenStore()
	tokenStore.SetBaseDir(authDir)
	manager := coreauth.NewManager(tokenStore, nil, nil)
	cfg := &config.Config{
		AuthDir: authDir,
		Codex: config.CodexConfig{
			AuthService: config.CodexAuthServiceConfig{
				BaseURL:      "http://127.0.0.1:8788",
				ServiceToken: "0123456789abcdef0123456789abcdef",
			},
		},
	}
	manager.SetConfig(cfg)

	runner := &stubCodexAuthServiceRunner{}
	newCodexAuthServiceRunner = func(_, _ string) (codexAuthServiceRunner, error) { return runner, nil }
	newCodexOAuthService = func(_ *config.Config) codexOAuthService { return &stubCodexAuthServiceOAuth{} }
	verifyCodexAuthServiceIDToken = func(_ context.Context, _ *http.Client, _ string, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{Subject: "sub-1", Email: expectedEmail, AccountID: "ws_auto_1", PlanType: "team"}, nil
	}
	verifyCodexAuthServiceSIWCIDToken = func(_ context.Context, _ *http.Client, _, _, _, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{Subject: "sub-1", Email: expectedEmail, AccountID: expectedAccountID, PlanType: "team"}, nil
	}

	h := NewHandler(cfg, "", manager)
	h.tokenStore = tokenStore
	h.siwcOAuthFactory = func(_ *config.Config, _ string) siwcOAuthService { return &stubCodexAuthServiceSIWC{} }

	router := gin.New()
	router.POST("/v8/management/oauth/codex-auth-service/login", h.StartCodexAuthServiceLogin)
	router.POST("/v8/management/oauth/codex-auth-service/siwc-bind", h.StartCodexAuthServiceSIWCBind)
	router.GET("/v8/management/oauth/status", h.GetAuthStatus)

	pollUntilDone := func(state string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		var body map[string]any
		for time.Now().Before(deadline) {
			req := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+state, nil)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["status"] != "wait" {
				return body
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for oauth state %s", state)
		return nil
	}

	// 1) Initial import omitting save_for_auto_relogin must still record password + MFA into the vault before completing.
	importPayload := `{"email":"alice@example.com","password":"ImportSecret!2026","mfa_secret":"JBSWY3DPEHPK3PXP"}`
	reqImport := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", strings.NewReader(importPayload))
	reqImport.Header.Set("Content-Type", "application/json")
	rrImport := httptest.NewRecorder()
	router.ServeHTTP(rrImport, reqImport)
	if rrImport.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", rrImport.Code, rrImport.Body.String())
	}
	var importStart struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rrImport.Body.Bytes(), &importStart)
	t.Cleanup(func() { CancelOAuthSession(importStart.State) })
	importStatus := pollUntilDone(importStart.State)
	if importStatus["status"] != "ok" || importStatus["vault_saved"] != true {
		t.Fatalf("expected import ok with vault_saved=true, got %#v", importStatus)
	}
	authID, _ := importStatus["auth_id"].(string)
	if authID == "" {
		t.Fatalf("missing auth_id: %#v", importStatus)
	}

	// Immediately verify the vault already has both password and MFA secret (no race after status=ok).
	vault := codex.NewAuthServiceAccountVault(authDir)
	prof, secrets, errGet := vault.Get(authID, true)
	if errGet != nil || prof == nil || secrets == nil {
		t.Fatalf("vault.Get failed: prof=%#v secrets=%#v err=%v", prof, secrets, errGet)
	}
	if secrets.Password != "ImportSecret!2026" || secrets.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("unexpected vaulted secrets: %#v", secrets)
	}

	// 2) Targeted re-login with empty password & empty mfa_secret must reuse vaulted credentials automatically.
	reloginBody, _ := json.Marshal(map[string]any{
		"name": authID,
	})
	reqRelogin := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", bytes.NewReader(reloginBody))
	reqRelogin.Header.Set("Content-Type", "application/json")
	rrRelogin := httptest.NewRecorder()
	router.ServeHTTP(rrRelogin, reqRelogin)
	if rrRelogin.Code != http.StatusOK {
		t.Fatalf("passwordless relogin status=%d body=%s", rrRelogin.Code, rrRelogin.Body.String())
	}
	var reloginStart struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rrRelogin.Body.Bytes(), &reloginStart)
	t.Cleanup(func() { CancelOAuthSession(reloginStart.State) })
	reloginStatus := pollUntilDone(reloginStart.State)
	if reloginStatus["status"] != "ok" || reloginStatus["vault_saved"] != true {
		t.Fatalf("expected passwordless relogin ok, got %#v", reloginStatus)
	}
	runner.mu.Lock()
	gotReloginPwd := runner.capturedReq.Password
	gotReloginMFA := runner.capturedReq.MFASecret
	runner.mu.Unlock()
	if gotReloginPwd != "ImportSecret!2026" || gotReloginMFA != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("relogin did not reuse vaulted credentials: pwd=%q mfa=%q", gotReloginPwd, gotReloginMFA)
	}

	// 3) Standalone SIWC bind with empty password & empty mfa_secret must also reuse vaulted credentials.
	siwcBody, _ := json.Marshal(map[string]any{
		"name": authID,
	})
	reqSIWC := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/siwc-bind", bytes.NewReader(siwcBody))
	reqSIWC.Header.Set("Content-Type", "application/json")
	rrSIWC := httptest.NewRecorder()
	router.ServeHTTP(rrSIWC, reqSIWC)
	if rrSIWC.Code != http.StatusOK {
		t.Fatalf("passwordless siwc-bind status=%d body=%s", rrSIWC.Code, rrSIWC.Body.String())
	}
	var siwcStart struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rrSIWC.Body.Bytes(), &siwcStart)
	t.Cleanup(func() { CancelOAuthSession(siwcStart.State) })
	siwcStatus := pollUntilDone(siwcStart.State)
	if siwcStatus["status"] != "ok" || siwcStatus["siwc_bound"] != true || siwcStatus["vault_saved"] != true {
		t.Fatalf("expected passwordless siwc bind ok, got %#v", siwcStatus)
	}
	runner.mu.Lock()
	gotSIWCPwd := runner.capturedSIWCReq.Password
	gotSIWCMFA := runner.capturedSIWCReq.MFASecret
	runner.mu.Unlock()
	if gotSIWCPwd != "ImportSecret!2026" || gotSIWCMFA != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("siwc-bind did not reuse vaulted credentials: pwd=%q mfa=%q", gotSIWCPwd, gotSIWCMFA)
	}

	// 4) Explicitly passing save_for_auto_relogin=false opts out of vault creation.
	_, _ = vault.Delete(authID)
	optOutBody := `{"email":"alice@example.com","password":"OptOutPassword!","save_for_auto_relogin":false}`
	reqOptOut := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", strings.NewReader(optOutBody))
	reqOptOut.Header.Set("Content-Type", "application/json")
	rrOptOut := httptest.NewRecorder()
	router.ServeHTTP(rrOptOut, reqOptOut)
	if rrOptOut.Code != http.StatusOK {
		t.Fatalf("opt-out login status=%d body=%s", rrOptOut.Code, rrOptOut.Body.String())
	}
	var optOutStart struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rrOptOut.Body.Bytes(), &optOutStart)
	t.Cleanup(func() { CancelOAuthSession(optOutStart.State) })
	optOutStatus := pollUntilDone(optOutStart.State)
	if optOutStatus["status"] != "ok" {
		t.Fatalf("expected opt-out login ok, got %#v", optOutStatus)
	}
	profAfterOptOut, _, errGetOptOut := vault.Get(authID, false)
	if errGetOptOut != nil || profAfterOptOut != nil {
		t.Fatalf("expected no vault profile when save_for_auto_relogin=false, got prof=%#v err=%v", profAfterOptOut, errGetOptOut)
	}
}

func TestCodexAuthServiceStandaloneSIWCAndSelectableTargets(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	origVerifyFn := verifyCodexAuthServiceIDToken
	origSIWCVerifyFn := verifyCodexAuthServiceSIWCIDToken
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
		verifyCodexAuthServiceIDToken = origVerifyFn
		verifyCodexAuthServiceSIWCIDToken = origSIWCVerifyFn
	})

	authDir := t.TempDir()
	tokenStore := sdkAuth.NewFileTokenStore()
	tokenStore.SetBaseDir(authDir)
	manager := coreauth.NewManager(tokenStore, nil, nil)
	cfg := &config.Config{
		AuthDir: authDir,
		Codex: config.CodexConfig{
			AuthService: config.CodexAuthServiceConfig{
				BaseURL:      "http://127.0.0.1:8788",
				ServiceToken: "0123456789abcdef0123456789abcdef",
			},
		},
	}
	manager.SetConfig(cfg)

	runner := &stubCodexAuthServiceRunner{}
	newCodexAuthServiceRunner = func(_, _ string) (codexAuthServiceRunner, error) { return runner, nil }
	newCodexOAuthService = func(_ *config.Config) codexOAuthService { return &stubCodexAuthServiceOAuth{} }
	verifyCodexAuthServiceIDToken = func(_ context.Context, _ *http.Client, _ string, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{Subject: "sub-1", Email: expectedEmail, AccountID: "ws_auto_1", PlanType: "team"}, nil
	}
	verifyCodexAuthServiceSIWCIDToken = func(_ context.Context, _ *http.Client, _, _, _, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{Subject: "sub-1", Email: expectedEmail, AccountID: "ws_auto_1", PlanType: "team"}, nil
	}

	h := NewHandler(cfg, "", manager)
	h.tokenStore = tokenStore
	h.siwcOAuthFactory = func(_ *config.Config, _ string) siwcOAuthService { return &stubCodexAuthServiceSIWC{} }

	router := gin.New()
	router.POST("/v8/management/oauth/codex-auth-service/login", h.StartCodexAuthServiceLogin)
	router.POST("/v8/management/oauth/codex-auth-service/siwc-bind", h.StartCodexAuthServiceSIWCBind)
	router.GET("/v8/management/oauth/status", h.GetAuthStatus)

	pollUntilDone := func(state string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		var body map[string]any
		for time.Now().Before(deadline) {
			req := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+state, nil)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			_ = json.Unmarshal(rr.Body.Bytes(), &body)
			if body["status"] != "wait" {
				return body
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for state %s", state)
		return nil
	}

	// 1) Neither codex nor siwc selected -> 400.
	reqBad := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", strings.NewReader(`{"email":"siwc@example.com","password":"pw","login_codex":false,"bind_siwc":false}`))
	reqBad.Header.Set("Content-Type", "application/json")
	rrBad := httptest.NewRecorder()
	router.ServeHTTP(rrBad, reqBad)
	if rrBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when neither codex nor siwc selected, got %d body=%s", rrBad.Code, rrBad.Body.String())
	}

	// 2) Standalone SIWC-only login via /login (login_codex=false, bind_siwc=true).
	reqSIWCOnly := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", strings.NewReader(`{"email":"siwc-only@example.com","password":"SiwcOnlyPass!","mfa_secret":"JBSWY3DPEHPK3PXP","login_codex":false,"bind_siwc":true}`))
	reqSIWCOnly.Header.Set("Content-Type", "application/json")
	rrSIWCOnly := httptest.NewRecorder()
	router.ServeHTTP(rrSIWCOnly, reqSIWCOnly)
	if rrSIWCOnly.Code != http.StatusOK {
		t.Fatalf("siwc-only login status=%d body=%s", rrSIWCOnly.Code, rrSIWCOnly.Body.String())
	}
	var startResp struct {
		State      string `json:"state"`
		Flow       string `json:"flow"`
		Standalone bool   `json:"standalone"`
	}
	_ = json.Unmarshal(rrSIWCOnly.Body.Bytes(), &startResp)
	t.Cleanup(func() { CancelOAuthSession(startResp.State) })
	if startResp.Flow != "siwc_only" || !startResp.Standalone {
		t.Fatalf("expected siwc_only standalone start response, got %#v", startResp)
	}
	st := pollUntilDone(startResp.State)
	if st["status"] != "ok" || st["siwc_bound"] != true || st["vault_saved"] != true {
		t.Fatalf("expected siwc-only completion ok, got %#v", st)
	}
	authID, _ := st["auth_id"].(string)
	savedAuth, ok := manager.GetByID(authID)
	if !ok || savedAuth == nil {
		t.Fatalf("expected saved siwc-only auth %q in manager", authID)
	}
	if !coreauth.IsCodexUseSIWC(savedAuth) || codexMetadataHasOuterTokens(savedAuth.Metadata) || !codexMetadataHasSIWCTokens(savedAuth.Metadata) {
		t.Fatalf("expected SIWC-only credential without outer tokens, got meta=%#v", savedAuth.Metadata)
	}
	if !siwcBindEligible(savedAuth) {
		t.Fatal("expected SIWC-only credential to remain eligible for future SIWC re-bind")
	}

	// Vault must record MaintainCodex=false, MaintainSIWC=true and maintainer must report codex_status=siwc_only.
	vault := codex.NewAuthServiceAccountVault(authDir)
	prof, secrets, errGet := vault.Get(authID, true)
	if errGet != nil || prof == nil || secrets == nil {
		t.Fatalf("vault.Get failed: %v", errGet)
	}
	if prof.MaintainCodex || !prof.MaintainSIWC || secrets.Password != "SiwcOnlyPass!" || secrets.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("unexpected vault profile for siwc-only account: prof=%#v secrets=%#v", prof, secrets)
	}
	health := EvaluateCodexLoginHealth(savedAuth, prof, time.Now())
	if health.CodexStatus != "siwc_only" || health.NeedsCodex {
		t.Fatalf("expected codex_status=siwc_only and needs_codex=false, got %#v", health)
	}

	// 3) Targeted SIWC-only relogin on the SIWC-only credential without re-entering password/MFA.
	reloginBody, _ := json.Marshal(map[string]any{
		"name":        authID,
		"login_codex": false,
		"bind_siwc":   true,
	})
	reqRelogin := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", bytes.NewReader(reloginBody))
	reqRelogin.Header.Set("Content-Type", "application/json")
	rrRelogin := httptest.NewRecorder()
	router.ServeHTTP(rrRelogin, reqRelogin)
	if rrRelogin.Code != http.StatusOK {
		t.Fatalf("targeted siwc-only relogin status=%d body=%s", rrRelogin.Code, rrRelogin.Body.String())
	}
	var reloginStart struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rrRelogin.Body.Bytes(), &reloginStart)
	t.Cleanup(func() { CancelOAuthSession(reloginStart.State) })
	reloginSt := pollUntilDone(reloginStart.State)
	if reloginSt["status"] != "ok" || reloginSt["siwc_bound"] != true {
		t.Fatalf("expected targeted siwc-only relogin ok, got %#v", reloginSt)
	}

	// 4) Standalone SIWC via /siwc-bind with standalone=true.
	reqStandaloneBind := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/siwc-bind", strings.NewReader(`{"standalone":true,"email":"standalone-bind@example.com","password":"BindPass!"}`))
	reqStandaloneBind.Header.Set("Content-Type", "application/json")
	rrStandaloneBind := httptest.NewRecorder()
	router.ServeHTTP(rrStandaloneBind, reqStandaloneBind)
	if rrStandaloneBind.Code != http.StatusOK {
		t.Fatalf("standalone siwc-bind status=%d body=%s", rrStandaloneBind.Code, rrStandaloneBind.Body.String())
	}
	var sbStart struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rrStandaloneBind.Body.Bytes(), &sbStart)
	t.Cleanup(func() { CancelOAuthSession(sbStart.State) })
	sbSt := pollUntilDone(sbStart.State)
	if sbSt["status"] != "ok" || sbSt["siwc_bound"] != true {
		t.Fatalf("expected standalone siwc-bind ok, got %#v", sbSt)
	}
}
