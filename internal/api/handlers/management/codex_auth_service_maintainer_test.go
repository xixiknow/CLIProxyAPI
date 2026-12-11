package management

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	sdkAuth "github.com/router-for-me/CLIProxyAPI/v8/sdk/auth"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestEvaluateCodexLoginHealth(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	futureExp := now.Add(2 * time.Hour).Format(time.RFC3339)
	pastExp := now.Add(-10 * time.Minute).Format(time.RFC3339)

	profileBoth := &codex.AuthServiceAccountProfile{
		AuthID:        "codex-a.json",
		MaintainCodex: true,
		MaintainSIWC:  true,
		Enabled:       true,
	}

	t.Run("healthy codex and siwc", func(t *testing.T) {
		a := &coreauth.Auth{
			ID:       "codex-a.json",
			Provider: "codex",
			Metadata: map[string]any{
				"access_token":  "outer-at",
				"refresh_token": "outer-rt",
				"expired":       futureExp,
				"use_siwc":      true,
				"siwc": map[string]any{
					"client_id":     "oaiapp_1234",
					"access_token":  "siwc-at",
					"refresh_token": "siwc-rt",
					"expired":       futureExp,
					"expires_at":    futureExp,
				},
			},
		}
		h := EvaluateCodexLoginHealth(a, profileBoth, now)
		if h.CodexStatus != "healthy" || h.NeedsCodex || h.NeedsSIWC {
			t.Fatalf("expected healthy no relogin, got %#v", h)
		}
	})

	t.Run("normal expiry with intact refresh token does not trigger relogin", func(t *testing.T) {
		a := &coreauth.Auth{
			ID:       "codex-a.json",
			Provider: "codex",
			Metadata: map[string]any{
				"access_token":  "outer-at",
				"refresh_token": "outer-rt",
				"expired":       pastExp,
				"use_siwc":      true,
				"siwc": map[string]any{
					"client_id":     "oaiapp_1234",
					"access_token":  "siwc-at",
					"refresh_token": "siwc-rt",
					"expired":       pastExp,
					"expires_at":    pastExp,
				},
			},
		}
		h := EvaluateCodexLoginHealth(a, profileBoth, now)
		if h.NeedsCodex || h.NeedsSIWC {
			t.Fatalf("normal expiry should let refresh_token run first, got %#v", h)
		}
	})

	t.Run("rejected outer refresh triggers codex only", func(t *testing.T) {
		a := &coreauth.Auth{
			ID:                   "codex-a.json",
			Provider:             "codex",
			RequiresSignIn:       true,
			RejectedRefreshToken: "outer-rt",
			Metadata: map[string]any{
				"access_token":  "outer-at",
				"refresh_token": "outer-rt",
				"expired":       pastExp,
				"use_siwc":      true,
				"siwc": map[string]any{
					"client_id":     "oaiapp_1234",
					"access_token":  "siwc-at",
					"refresh_token": "siwc-rt",
					"expired":       futureExp,
					"expires_at":    futureExp,
				},
			},
		}
		h := EvaluateCodexLoginHealth(a, profileBoth, now)
		if !h.NeedsCodex || h.NeedsSIWC || h.CodexStatus != "dropped" {
			t.Fatalf("expected codex-only relogin, got %#v", h)
		}
	})

	t.Run("siwc-only rejection triggers siwc without touching healthy codex", func(t *testing.T) {
		a := &coreauth.Auth{
			ID:                       "codex-a.json",
			Provider:                 "codex",
			RequiresSignIn:           true,
			RejectedSIWCRefreshToken: "siwc-rt",
			Metadata: map[string]any{
				"access_token":  "outer-at",
				"refresh_token": "outer-rt",
				"expired":       futureExp,
				"use_siwc":      true,
				"siwc": map[string]any{
					"client_id":     "oaiapp_1234",
					"access_token":  "siwc-at",
					"refresh_token": "siwc-rt",
					"expired":       pastExp,
					"expires_at":    pastExp,
				},
			},
		}
		h := EvaluateCodexLoginHealth(a, profileBoth, now)
		if h.NeedsCodex || !h.NeedsSIWC {
			t.Fatalf("expected siwc-only relogin, got %#v", h)
		}
	})

	t.Run("siwc unbound triggers siwc when maintain_siwc is enabled", func(t *testing.T) {
		a := &coreauth.Auth{
			ID:       "codex-a.json",
			Provider: "codex",
			Metadata: map[string]any{
				"access_token":  "outer-at",
				"refresh_token": "outer-rt",
				"expired":       futureExp,
			},
		}
		h := EvaluateCodexLoginHealth(a, profileBoth, now)
		if h.NeedsCodex || !h.NeedsSIWC {
			t.Fatalf("expected siwc relogin for unbound credential when maintain_siwc=true, got %#v", h)
		}
	})

	t.Run("disabled credential is skipped", func(t *testing.T) {
		a := &coreauth.Auth{
			ID:                   "codex-a.json",
			Provider:             "codex",
			Disabled:             true,
			RequiresSignIn:       true,
			RejectedRefreshToken: "outer-rt",
			Metadata:             map[string]any{"refresh_token": "outer-rt"},
		}
		h := EvaluateCodexLoginHealth(a, profileBoth, now)
		if h.CodexStatus != "disabled" || h.NeedsCodex || h.NeedsSIWC {
			t.Fatalf("disabled credential must not relogin, got %#v", h)
		}
	})
}

func TestCodexAuthServiceMaintainerAutoReloginAndCircuitBreaker(t *testing.T) {
	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	origVerifyFn := verifyCodexAuthServiceIDToken
	origVerifySIWCFn := verifyCodexAuthServiceSIWCIDToken
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
		verifyCodexAuthServiceIDToken = origVerifyFn
		verifyCodexAuthServiceSIWCIDToken = origVerifySIWCFn
	})

	authDir := t.TempDir()
	tokenStore := sdkAuth.NewFileTokenStore()
	tokenStore.SetBaseDir(authDir)
	manager := coreauth.NewManager(tokenStore, nil, nil)

	cfg := &config.Config{
		AuthDir: authDir,
		Codex: config.CodexConfig{
			AuthService: config.CodexAuthServiceConfig{
				BaseURL:                    "http://127.0.0.1:8788",
				ServiceToken:               "service-token-auto-relogin-test",
				AutoReloginEnabled:         true,
				AutoReloginIntervalSeconds: 30,
				AutoReloginMaxConcurrency:  2,
			},
		},
	}
	manager.SetConfig(cfg)

	fixedNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	pastExp := fixedNow.Add(-30 * time.Minute).Format(time.RFC3339)

	// Seed a dropped Codex credential with expired+rejected SIWC as well.
	authID := "codex-ws1-alice@example.com-team.json"
	credPath := filepath.Join(authDir, authID)
	initialStorage := &codex.CodexTokenStorage{
		AccessToken:  "old-outer-at",
		RefreshToken: "old-outer-rt",
		IDToken:      "old-id-token",
		AccountID:    "ws_auto_1",
		Email:        "alice@example.com",
		PlanType:     "team",
		Expire:       pastExp,
		SIWC: map[string]any{
			"enabled":       true,
			"client_id":     "oaiapp_oldclient",
			"access_token":  "old-siwc-at",
			"refresh_token": "old-siwc-rt",
			"expired":       pastExp,
		},
	}
	if errSave := initialStorage.SaveTokenToFile(credPath); errSave != nil {
		t.Fatal(errSave)
	}
	if _, errReg := manager.Register(context.Background(), &coreauth.Auth{
		ID:                       authID,
		Provider:                 "codex",
		FileName:                 authID,
		RequiresSignIn:           true,
		RejectedRefreshToken:     "old-outer-rt",
		RejectedSIWCRefreshToken: "old-siwc-rt",
		Storage:                  initialStorage,
		Metadata: map[string]any{
			"email":         "alice@example.com",
			"account_id":    "ws_auto_1",
			"plan_type":     "team",
			"access_token":  "old-outer-at",
			"refresh_token": "old-outer-rt",
			"expired":       pastExp,
			"siwc": map[string]any{
				"enabled":       true,
				"client_id":     "oaiapp_oldclient",
				"access_token":  "old-siwc-at",
				"refresh_token": "old-siwc-rt",
				"expired":       pastExp,
			},
		},
		Attributes: map[string]string{
			coreauth.AttributePath:   credPath,
			coreauth.AttributeSource: credPath,
		},
	}); errReg != nil {
		t.Fatal(errReg)
	}

	stubRunner := &stubCodexAuthServiceRunner{}
	newCodexAuthServiceRunner = func(baseURL, serviceToken string) (codexAuthServiceRunner, error) {
		return stubRunner, nil
	}
	newCodexOAuthService = func(c *config.Config) codexOAuthService {
		return &stubCodexAuthServiceOAuth{}
	}
	verifyCodexAuthServiceIDToken = func(_ context.Context, _ *http.Client, _ string, expectedEmail, expectedAccountID string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{
			Email:     expectedEmail,
			AccountID: "ws_auto_1",
			PlanType:  "team",
		}, nil
	}
	verifyCodexAuthServiceSIWCIDToken = func(_ context.Context, _ *http.Client, _, _, _, _, _ string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{
			Email:     "alice@example.com",
			AccountID: "ws_auto_1",
			PlanType:  "team",
		}, nil
	}

	h := NewHandler(cfg, "", manager)
	h.tokenStore = tokenStore
	h.siwcOAuthFactory = func(_ *config.Config, _ string) siwcOAuthService { return &stubCodexAuthServiceSIWC{} }
	m := h.ensureAuthServiceMaintainer()
	m.nowFunc = func() time.Time { return fixedNow }

	// Enroll the account in the encrypted vault.
	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		t.Fatal(errVault)
	}
	pwd := "AliceMaintPass123"
	maintainSIWC := true
	if _, errUp := vault.Upsert(codex.AuthServiceAccountUpsert{
		AuthID:       authID,
		Email:        "alice@example.com",
		Password:     &pwd,
		MaintainSIWC: &maintainSIWC,
	}); errUp != nil {
		t.Fatal(errUp)
	}

	// Run sweep: both Codex and SIWC are dropped so both must re-login.
	started := m.runSweep(context.Background(), false)
	if started != 1 {
		t.Fatalf("expected 1 relogin started, got %d", started)
	}

	profAfter, _, errGet := vault.Get(authID, false)
	if errGet != nil || profAfter == nil {
		t.Fatalf("vault.Get failed: %v", errGet)
	}
	if profAfter.LastReloginTarget != "codex+siwc" || profAfter.LastError != "" || profAfter.ConsecutiveFails != 0 {
		t.Fatalf("expected clean codex+siwc relogin status, got %#v", profAfter)
	}

	// Verify updated credential on disk has fresh outer token AND fresh SIWC binding.
	rawDisk, errDisk := os.ReadFile(credPath)
	if errDisk != nil {
		t.Fatal(errDisk)
	}
	if !strings.Contains(string(rawDisk), "access_auth_code_ok") || !strings.Contains(string(rawDisk), "siwc_access_siwc_code_ok") {
		t.Fatalf("expected refreshed outer and SIWC tokens on disk, got: %s", string(rawDisk))
	}

	// Now simulate a dropped login with a terminal error (password_rejected) -> must trip circuit breaker.
	if updatedAuth, ok := manager.GetByID(authID); ok && updatedAuth != nil {
		updatedAuth.RequiresSignIn = true
		updatedAuth.RejectedRefreshToken = "refresh_auth_code_ok"
		if updatedAuth.Metadata == nil {
			updatedAuth.Metadata = map[string]any{}
		}
		updatedAuth.Metadata["refresh_token"] = "refresh_auth_code_ok"
		_, _ = manager.Update(context.Background(), updatedAuth)
	}
	stubRunner.fn = func(ctx context.Context, req codex.AuthServiceRequest, expectedState string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error) {
		return nil, &codex.AuthServiceError{
			Code:      "password_rejected",
			Message:   "invalid password",
			Retryable: false,
		}
	}

	started2 := m.runSweep(context.Background(), false)
	if started2 != 1 {
		t.Fatalf("expected 1 relogin attempt on second sweep, got %d", started2)
	}
	profBreaker, _, _ := vault.Get(authID, false)
	if profBreaker.StoppedReason != "password_rejected" {
		t.Fatalf("expected circuit breaker stopped_reason=password_rejected, got %#v", profBreaker)
	}

	// Subsequent sweep must NOT retry while stopped_reason is set.
	started3 := m.runSweep(context.Background(), false)
	if started3 != 0 {
		t.Fatalf("expected 0 attempts while circuit breaker tripped, got %d", started3)
	}
}

func TestCodexAuthServiceAccountsEndpointsAndSaveOnLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRunnerFactory := newCodexAuthServiceRunner
	origOAuthFactory := newCodexOAuthService
	origVerifyFn := verifyCodexAuthServiceIDToken
	t.Cleanup(func() {
		newCodexAuthServiceRunner = origRunnerFactory
		newCodexOAuthService = origOAuthFactory
		verifyCodexAuthServiceIDToken = origVerifyFn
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
				ServiceToken: "service-token-accounts-api-test",
			},
		},
	}
	manager.SetConfig(cfg)

	newCodexAuthServiceRunner = func(baseURL, serviceToken string) (codexAuthServiceRunner, error) {
		return &stubCodexAuthServiceRunner{}, nil
	}
	newCodexOAuthService = func(c *config.Config) codexOAuthService {
		return &stubCodexAuthServiceOAuth{}
	}
	verifyCodexAuthServiceIDToken = func(_ context.Context, _ *http.Client, _ string, expectedEmail, _ string) (*codex.VerifiedCodexIdentity, error) {
		return &codex.VerifiedCodexIdentity{
			Email:     expectedEmail,
			AccountID: "ws_auto_1",
			PlanType:  "team",
		}, nil
	}

	h := NewHandler(cfg, "", manager)
	h.tokenStore = tokenStore
	router := gin.New()
	router.POST("/v8/management/oauth/codex-auth-service/login", h.StartCodexAuthServiceLogin)
	router.GET("/v8/management/oauth/status", h.GetAuthStatus)
	router.GET("/v8/management/oauth/codex-auth-service/accounts", h.ListCodexAuthServiceAccounts)
	router.PUT("/v8/management/oauth/codex-auth-service/accounts", h.UpsertCodexAuthServiceAccount)
	router.DELETE("/v8/management/oauth/codex-auth-service/accounts", h.DeleteCodexAuthServiceAccount)

	// Start login with save_for_auto_relogin=true.
	loginBody := `{"email":"alice@example.com","password":"SecretVaultPassword!","save_for_auto_relogin":true}`
	req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/codex-auth-service/login", bytes.NewBufferString(loginBody))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("login start status=%d body=%s", rr.Code, rr.Body.String())
	}
	var startResp map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &startResp); err != nil {
		t.Fatal(err)
	}
	stateID, _ := startResp["state"].(string)

	// Wait for completion via oauth/status.
	var authID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		reqSt := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/status?state="+stateID, nil)
		rrSt := httptest.NewRecorder()
		router.ServeHTTP(rrSt, reqSt)
		var st map[string]any
		_ = json.Unmarshal(rrSt.Body.Bytes(), &st)
		if st["status"] == "ok" {
			authID, _ = st["auth_id"].(string)
			break
		}
		if st["status"] == "error" {
			t.Fatalf("login failed: %v", st["error"])
		}
		time.Sleep(10 * time.Millisecond)
	}
	if authID == "" {
		t.Fatalf("timed out waiting for login completion")
	}

	// GET /accounts must list the enrolled account without ever exposing the password.
	reqList := httptest.NewRequest(http.MethodGet, "/v8/management/oauth/codex-auth-service/accounts", nil)
	rrList := httptest.NewRecorder()
	router.ServeHTTP(rrList, reqList)
	if rrList.Code != http.StatusOK {
		t.Fatalf("GET /accounts status=%d body=%s", rrList.Code, rrList.Body.String())
	}
	if strings.Contains(rrList.Body.String(), "SecretVaultPassword!") {
		t.Fatalf("GET /accounts leaked password: %s", rrList.Body.String())
	}
	var listResp struct {
		Accounts []codexAuthServiceAccountView `json:"accounts"`
	}
	if err := json.Unmarshal(rrList.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Accounts) != 1 || listResp.Accounts[0].AuthID != authID || !listResp.Accounts[0].HasPassword {
		t.Fatalf("unexpected accounts list: %#v", listResp.Accounts)
	}

	// PUT /accounts can enable maintain_siwc.
	putBody := `{"auth_id":"` + authID + `","maintain_siwc":true}`
	reqPut := httptest.NewRequest(http.MethodPut, "/v8/management/oauth/codex-auth-service/accounts", strings.NewReader(putBody))
	reqPut.Header.Set("Content-Type", "application/json")
	rrPut := httptest.NewRecorder()
	router.ServeHTTP(rrPut, reqPut)
	if rrPut.Code != http.StatusOK {
		t.Fatalf("PUT /accounts status=%d body=%s", rrPut.Code, rrPut.Body.String())
	}
	var updated codexAuthServiceAccountView
	if err := json.Unmarshal(rrPut.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if !updated.MaintainSIWC {
		t.Fatalf("expected maintain_siwc=true after PUT: %#v", updated)
	}

	// DELETE /accounts removes the managed profile.
	reqDel := httptest.NewRequest(http.MethodDelete, "/v8/management/oauth/codex-auth-service/accounts?auth_id="+authID, nil)
	rrDel := httptest.NewRecorder()
	router.ServeHTTP(rrDel, reqDel)
	if rrDel.Code != http.StatusOK {
		t.Fatalf("DELETE /accounts status=%d body=%s", rrDel.Code, rrDel.Body.String())
	}
}
