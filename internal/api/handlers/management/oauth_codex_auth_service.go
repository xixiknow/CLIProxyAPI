package management

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

type codexAuthServiceRunner interface {
	Authenticate(ctx context.Context, req codex.AuthServiceRequest, expectedState string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error)
	AuthenticateSIWC(ctx context.Context, req codex.AuthServiceRequest, expectedState, expectedRedirectURI string, opts codex.AuthServiceOptions) (*codex.AuthServiceCallbackResult, error)
	CancelTask(ctx context.Context, taskID string) error
}

type codexAuthServiceHealthChecker interface {
	CheckHealth(ctx context.Context) (*codex.AuthServiceHealth, error)
}

var (
	newCodexAuthServiceRunner = func(baseURL, serviceToken string) (codexAuthServiceRunner, error) {
		return codex.NewAuthServiceClient(baseURL, serviceToken)
	}
	newCodexAuthServiceHealthChecker = func(baseURL string) (codexAuthServiceHealthChecker, error) {
		return codex.NewAuthServiceHealthClient(baseURL)
	}
	verifyCodexAuthServiceIDToken     = codex.VerifyCodexIDToken
	verifyCodexAuthServiceSIWCIDToken = codex.VerifyCodexSIWCIDToken
)

type codexAuthServiceConfigView struct {
	BaseURL                    string `json:"base_url"`
	HasServiceToken            bool   `json:"has_service_token"`
	ServiceTokenFile           string `json:"service_token_file"`
	WorkspacePolicy            string `json:"workspace_policy"`
	AutoReloginEnabled         bool   `json:"auto_relogin_enabled"`
	AutoReloginIntervalSeconds int    `json:"auto_relogin_interval_seconds"`
	AutoReloginMaxConcurrency  int    `json:"auto_relogin_max_concurrency"`
	Configured                 bool   `json:"configured"`
	GlobalProxyConfigured      bool   `json:"global_proxy_configured"`
}

func buildCodexAuthServiceConfigView(cfg *config.Config) codexAuthServiceConfigView {
	var authSvcCfg config.CodexAuthServiceConfig
	globalProxyConfigured := false
	if cfg != nil {
		authSvcCfg = cfg.Codex.AuthService
		globalProxyConfigured = strings.TrimSpace(cfg.ProxyURL) != ""
	}
	baseURL := authSvcCfg.EffectiveBaseURL()
	policy := authSvcCfg.EffectiveWorkspacePolicy()
	resolvedToken, errToken := authSvcCfg.ResolveServiceToken()
	hasToken := errToken == nil && strings.TrimSpace(resolvedToken) != ""
	configured := baseURL != "" && hasToken
	return codexAuthServiceConfigView{
		BaseURL:                    baseURL,
		HasServiceToken:            hasToken,
		ServiceTokenFile:           strings.TrimSpace(authSvcCfg.ServiceTokenFile),
		WorkspacePolicy:            policy,
		AutoReloginEnabled:         authSvcCfg.AutoReloginEnabled,
		AutoReloginIntervalSeconds: int(authSvcCfg.EffectiveAutoReloginInterval().Seconds()),
		AutoReloginMaxConcurrency:  authSvcCfg.EffectiveAutoReloginMaxConcurrency(),
		Configured:                 configured,
		GlobalProxyConfigured:      globalProxyConfigured,
	}
}

// GetCodexAuthServiceConfig returns the sanitized codex-auth-service configuration.
// It never returns the raw service token.
func (h *Handler) GetCodexAuthServiceConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, buildCodexAuthServiceConfigView(h.configSnapshot()))
}

type codexAuthServiceConfigUpdateRequest struct {
	BaseURL                    *string `json:"base_url"`
	ServiceToken               *string `json:"service_token"`
	ClearServiceToken          bool    `json:"clear_service_token"`
	ServiceTokenFile           *string `json:"service_token_file"`
	WorkspacePolicy            *string `json:"workspace_policy"`
	AutoReloginEnabled         *bool   `json:"auto_relogin_enabled"`
	AutoReloginIntervalSeconds *int    `json:"auto_relogin_interval_seconds"`
	AutoReloginMaxConcurrency  *int    `json:"auto_relogin_max_concurrency"`
}

// PutCodexAuthServiceConfig updates and persists oauth.providers.codex.auth-service settings.
func (h *Handler) PutCodexAuthServiceConfig(c *gin.Context) {
	rawBody, errRead := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req codexAuthServiceConfigUpdateRequest
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "configuration unavailable"})
		return
	}
	next := h.cfg.Codex.AuthService

	if req.BaseURL != nil {
		trimmed := strings.TrimSpace(*req.BaseURL)
		if trimmed == "" {
			next.BaseURL = ""
		} else {
			validated, errURL := codex.ValidateAuthServiceBaseURL(trimmed)
			if errURL != nil {
				h.mu.Unlock()
				c.JSON(http.StatusBadRequest, gin.H{"error": errURL.Error()})
				return
			}
			next.BaseURL = validated
		}
	}
	if req.ClearServiceToken {
		next.ServiceToken = ""
	} else if req.ServiceToken != nil {
		if trimmed := strings.TrimSpace(*req.ServiceToken); trimmed != "" {
			next.ServiceToken = trimmed
		}
	}
	if req.ServiceTokenFile != nil {
		next.ServiceTokenFile = strings.TrimSpace(*req.ServiceTokenFile)
	}
	if req.WorkspacePolicy != nil {
		policy, errPolicy := codex.NormalizeAuthServiceWorkspacePolicy(*req.WorkspacePolicy)
		if errPolicy != nil {
			h.mu.Unlock()
			c.JSON(http.StatusBadRequest, gin.H{"error": errPolicy.Error()})
			return
		}
		next.WorkspacePolicy = policy
	}
	if req.AutoReloginEnabled != nil {
		next.AutoReloginEnabled = *req.AutoReloginEnabled
	}
	if req.AutoReloginIntervalSeconds != nil {
		secs := *req.AutoReloginIntervalSeconds
		if secs < 15 || secs > 3600 {
			h.mu.Unlock()
			c.JSON(http.StatusBadRequest, gin.H{"error": "auto_relogin_interval_seconds must be between 15 and 3600"})
			return
		}
		next.AutoReloginIntervalSeconds = secs
	}
	if req.AutoReloginMaxConcurrency != nil {
		conc := *req.AutoReloginMaxConcurrency
		if conc < 1 || conc > 16 {
			h.mu.Unlock()
			c.JSON(http.StatusBadRequest, gin.H{"error": "auto_relogin_max_concurrency must be between 1 and 16"})
			return
		}
		next.AutoReloginMaxConcurrency = conc
	}

	prev := h.cfg.Codex.AuthService
	h.cfg.Codex.AuthService = next
	var snapshot configReloadSnapshot
	if strings.TrimSpace(h.configFilePath) != "" {
		var okSave bool
		snapshot, okSave = h.saveConfigAndSnapshotLocked(c)
		if !okSave {
			h.cfg.Codex.AuthService = prev
			h.mu.Unlock()
			return
		}
	}
	view := buildCodexAuthServiceConfigView(h.cfg)
	h.mu.Unlock()

	if snapshot.cfg != nil {
		h.reloadConfigAfterManagementSaveAsync(c.Request.Context(), snapshot)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, view)
}

// CheckCodexAuthServiceHealth probes /healthz and /readyz on the configured (or overridden) codex-auth-service.
func (h *Handler) CheckCodexAuthServiceHealth(c *gin.Context) {
	cfg := h.configSnapshot()
	baseURL := ""
	if cfg != nil {
		baseURL = cfg.Codex.AuthService.EffectiveBaseURL()
	}

	if c.Request != nil && c.Request.Body != nil {
		rawBody, errRead := io.ReadAll(io.LimitReader(c.Request.Body, 16*1024))
		if errRead != nil {
			c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
			return
		}
		if len(strings.TrimSpace(string(rawBody))) > 0 {
			var req struct {
				BaseURL string `json:"base_url"`
			}
			if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
				return
			}
			if trimmed := strings.TrimSpace(req.BaseURL); trimmed != "" {
				baseURL = trimmed
			}
		}
	}

	if baseURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service base_url is not configured"})
		return
	}
	checker, errChecker := newCodexAuthServiceHealthChecker(baseURL)
	if errChecker != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errChecker.Error()})
		return
	}
	health, errHealth := checker.CheckHealth(c.Request.Context())
	if errHealth != nil {
		c.JSON(http.StatusBadGateway, gin.H{"ok": false, "ready": false, "error": errHealth.Error()})
		return
	}
	c.JSON(http.StatusOK, health)
}

type codexAuthServiceLoginRequest struct {
	Email              string `json:"email"`
	Password           string `json:"password"`
	MFASecret          string `json:"mfa_secret"`
	WorkspacePolicy    string `json:"workspace_policy"`
	ExpectedAccountID  string `json:"expected_account_id"`
	LoginCodex         *bool  `json:"login_codex"`
	LoginSIWC          *bool  `json:"login_siwc"`
	BindSIWC           bool   `json:"bind_siwc"`
	SaveForAutoRelogin *bool  `json:"save_for_auto_relogin"`
	AgentName          string `json:"agent_name"`
	ProxyURL           string `json:"proxy_url"`
	ProxyURLKebab      string `json:"proxy-url"`
	Name               string `json:"name"`
	TargetAuthID       string `json:"target_auth_id"`
	AuthID             string `json:"auth_id"`
	AuthIndex          string `json:"auth_index"`
	Verify             bool   `json:"verify"`
	VerifyModel        string `json:"verify_model"`
}

func shouldSaveForAutoRelogin(flag *bool) bool {
	return flag == nil || *flag
}

func resolveCodexAuthServiceLoginTargets(req codexAuthServiceLoginRequest) (doCodex bool, doSIWC bool) {
	doCodex = req.LoginCodex == nil || *req.LoginCodex
	doSIWC = req.BindSIWC || (req.LoginSIWC != nil && *req.LoginSIWC)
	return doCodex, doSIWC
}

func buildStandaloneSIWCCodexAuthRecord(tokenData *codex.CodexSIWCTokenData, emailHint, accountIDHint, planTypeHint string) (*coreauth.Auth, string, string, string) {
	if tokenData == nil {
		return nil, "", "", ""
	}
	email := strings.TrimSpace(emailHint)
	accountID := strings.TrimSpace(accountIDHint)
	planType := strings.TrimSpace(planTypeHint)

	for _, rawTok := range []string{tokenData.IDToken, tokenData.AccessToken} {
		rawTok = strings.TrimSpace(rawTok)
		if rawTok == "" {
			continue
		}
		if claims, errParse := codex.ParseJWTToken(rawTok); errParse == nil && claims != nil {
			if email == "" && strings.TrimSpace(claims.Email) != "" {
				email = strings.TrimSpace(claims.Email)
			}
			if accountID == "" && strings.TrimSpace(claims.CodexAuthInfo.ChatgptAccountID) != "" {
				accountID = strings.TrimSpace(claims.CodexAuthInfo.ChatgptAccountID)
			}
			if planType == "" && strings.TrimSpace(claims.CodexAuthInfo.ChatgptPlanType) != "" {
				planType = strings.TrimSpace(claims.CodexAuthInfo.ChatgptPlanType)
			}
		}
	}
	if planType == "" {
		planType = codex.DefaultPlanType
	}
	hashSource := accountID
	if hashSource == "" {
		hashSource = firstNonEmpty(strings.TrimSpace(tokenData.ClientID), strings.TrimSpace(tokenData.DeviceID), email)
	}
	hashAccountID := ""
	if hashSource != "" {
		digest := sha256.Sum256([]byte(hashSource))
		hashAccountID = hex.EncodeToString(digest[:])[:8]
	}
	fileEmail := email
	if fileEmail == "" {
		shortID := hashAccountID
		if shortID == "" {
			shortID = "account"
		}
		fileEmail = "siwc-" + shortID
	}
	fileName := codex.CredentialFileName(fileEmail, planType, hashAccountID, true)
	useSIWC := true
	siwcMap := tokenData.ToMap()
	tokenStorage := &codex.CodexTokenStorage{
		Type:        "codex",
		Email:       email,
		AccountID:   accountID,
		PlanType:    planType,
		LastRefresh: tokenData.LastRefresh,
		UseSIWC:     &useSIWC,
		SIWC:        siwcMap,
	}
	metadata := map[string]any{
		"type":       "codex",
		"email":      email,
		"account_id": accountID,
		"plan_type":  planType,
		"use_siwc":   true,
		"siwc":       siwcMap,
	}
	record := &coreauth.Auth{
		ID:       fileName,
		Provider: "codex",
		FileName: fileName,
		Storage:  tokenStorage,
		Metadata: metadata,
		Attributes: map[string]string{
			"plan_type": planType,
		},
	}
	return record, email, accountID, planType
}

// StartCodexAuthServiceLogin initiates an asynchronous browserless Codex OAuth login
// via codex-auth-service (Callback v2). Progress and completion are polled via
// GET /v8/management/oauth/status?state=<state>, and cancellation uses
// DELETE /v8/management/oauth/session?state=<state>.
func (h *Handler) StartCodexAuthServiceLogin(c *gin.Context) {
	rawBody, errRead := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req codexAuthServiceLoginRequest
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
		return
	}

	baseCfg := h.configSnapshot()
	if baseCfg == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "configuration unavailable"})
		return
	}
	authSvcCfg := baseCfg.Codex.AuthService
	baseURL := authSvcCfg.EffectiveBaseURL()
	if baseURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service base_url is not configured"})
		return
	}
	serviceToken, errToken := authSvcCfg.ResolveServiceToken()
	if errToken != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errToken.Error()})
		return
	}
	if strings.TrimSpace(serviceToken) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service service_token is not configured"})
		return
	}

	doCodex, doSIWC := resolveCodexAuthServiceLoginTargets(req)
	if !doCodex && !doSIWC {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one of login_codex or bind_siwc must be enabled"})
		return
	}

	policyInput := strings.TrimSpace(req.WorkspacePolicy)
	if policyInput == "" {
		policyInput = authSvcCfg.EffectiveWorkspacePolicy()
	}
	workspacePolicy, errPolicy := codex.NormalizeAuthServiceWorkspacePolicy(policyInput)
	if errPolicy != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errPolicy.Error()})
		return
	}
	expectedAccountID, errAccount := codex.ValidateAuthServiceExpectedAccountID(req.ExpectedAccountID)
	if errAccount != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errAccount.Error()})
		return
	}
	agentName, errAgent := codex.ValidateAuthServiceAgentName(req.AgentName)
	if errAgent != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errAgent.Error()})
		return
	}

	rawProxySnake := strings.TrimSpace(req.ProxyURL)
	rawProxyKebab := strings.TrimSpace(req.ProxyURLKebab)
	if rawProxySnake != "" && rawProxyKebab != "" && rawProxySnake != rawProxyKebab {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
		return
	}
	rawSessionProxy := rawProxySnake
	if rawSessionProxy == "" {
		rawSessionProxy = rawProxyKebab
	}
	sessionProxyURL, errProxy := validateOAuthSessionProxyURL(rawSessionProxy)
	if errProxy != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
		return
	}

	// Optional targeted credential recovery (matches StartOAuthV8 semantics).
	targetName := firstNonEmpty(strings.TrimSpace(req.Name), strings.TrimSpace(req.TargetAuthID), strings.TrimSpace(req.AuthID))
	targetAuthIndex := strings.TrimSpace(req.AuthIndex)
	var (
		recoveryTarget    oauthRecoveryTarget
		hasRecoveryTarget bool
	)
	if targetName != "" || targetAuthIndex != "" {
		targetAuth, okTarget := h.lookupAuthFile(targetName, targetAuthIndex)
		if !okTarget || targetAuth == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "auth file not found"})
			return
		}
		if !h.oauthTargetAuthMatches(targetAuth, "codex") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "target credential is not a codex credential"})
			return
		}
		targetPath := ""
		if targetAuth.Attributes != nil {
			targetPath = strings.TrimSpace(targetAuth.Attributes[coreauth.AttributePath])
		}
		targetFileName := firstNonEmpty(strings.TrimSpace(targetAuth.FileName), targetAuth.ID)
		effectiveTargetAuth := targetAuth
		diskPath := targetPath
		if diskPath == "" && targetFileName != "" && strings.TrimSpace(baseCfg.AuthDir) != "" {
			diskPath = filepath.Join(baseCfg.AuthDir, targetFileName)
		}
		if diskPath != "" {
			if raw, errDisk := os.ReadFile(diskPath); errDisk == nil && len(raw) > 0 {
				var diskMeta map[string]any
				if json.Unmarshal(raw, &diskMeta) == nil && len(diskMeta) > 0 {
					merged := make(map[string]any, len(diskMeta)+len(targetAuth.Metadata))
					for k, v := range diskMeta {
						merged[k] = v
					}
					for k, v := range targetAuth.Metadata {
						merged[k] = v
					}
					cloned := *targetAuth
					cloned.Metadata = merged
					effectiveTargetAuth = &cloned
				}
			}
		}
		targetEmail, targetAccountID := authIdentityEmailAndAccountID(effectiveTargetAuth)
		targetOrgID := authIdentityOrganizationID(effectiveTargetAuth)
		recoveryTarget = oauthRecoveryTarget{
			AuthID:           targetAuth.ID,
			FileName:         targetFileName,
			Path:             targetPath,
			Provider:         "codex",
			Email:            targetEmail,
			AccountID:        targetAccountID,
			OrganizationID:   targetOrgID,
			VerifyAfterLogin: req.Verify,
			VerifyModel:      strings.TrimSpace(req.VerifyModel),
		}
		hasRecoveryTarget = true
		if expectedAccountID == "" && strings.TrimSpace(targetAccountID) != "" {
			if validated, errTargetAcct := codex.ValidateAuthServiceExpectedAccountID(targetAccountID); errTargetAcct == nil {
				expectedAccountID = validated
			}
		}
	}

	email := strings.TrimSpace(req.Email)
	if email == "" && hasRecoveryTarget {
		email = strings.TrimSpace(recoveryTarget.Email)
	}
	password := req.Password
	mfaSecret := strings.TrimSpace(req.MFASecret)
	if password == "" || mfaSecret == "" || email == "" {
		m := h.ensureAuthServiceMaintainer()
		if vault, errVault := m.getVault(baseCfg); errVault == nil {
			lookupID := targetName
			if hasRecoveryTarget && strings.TrimSpace(recoveryTarget.AuthID) != "" {
				lookupID = recoveryTarget.AuthID
			}
			if vp, vs, errFind := vault.FindMatch(lookupID, email, expectedAccountID, true); errFind == nil && vp != nil {
				if email == "" && strings.TrimSpace(vp.Email) != "" {
					email = strings.TrimSpace(vp.Email)
				}
				if vs != nil {
					if password == "" && vs.Password != "" {
						password = vs.Password
					}
					if mfaSecret == "" && vs.MFASecret != "" {
						mfaSecret = vs.MFASecret
					}
				}
			}
		}
	}
	if email == "" || len(email) > 320 || !strings.Contains(email, "@") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email is required"})
		return
	}
	if password == "" || len(password) > 4096 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password is required"})
		return
	}
	if _, errMFA := codex.NormalizeAuthServiceMFASecret(mfaSecret); errMFA != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errMFA.Error()})
		return
	}

	// Resolve effective proxy: session proxy -> global proxy-url -> direct (proxy: null).
	oauthCfg := h.oauthConfigWithProxy(sessionProxyURL)
	effectiveProxyURL := ""
	if oauthCfg != nil {
		effectiveProxyURL = strings.TrimSpace(oauthCfg.ProxyURL)
	}
	proxyMode := "direct"
	if sessionProxyURL != "" {
		proxyMode = "session_proxy"
	} else if effectiveProxyURL != "" {
		proxyMode = "global_proxy"
	}
	if effectiveProxyURL != "" {
		if _, errResolvedProxy := codex.ResolveAuthServiceProxy(effectiveProxyURL, nil); errResolvedProxy != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "configured proxy URL is unsupported by codex-auth-service"})
			return
		}
	}

	runner, errRunner := newCodexAuthServiceRunner(baseURL, serviceToken)
	if errRunner != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errRunner.Error()})
		return
	}

	bgCtx := PopulateAuthContext(context.Background(), c)
	saveVault := shouldSaveForAutoRelogin(req.SaveForAutoRelogin)

	if !doCodex && doSIWC {
		state, errState := codex.GenerateAuthServiceState()
		if errState != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate oauth session state"})
			return
		}
		taskID := strings.ToLower(uuid.NewString())
		if hasRecoveryTarget {
			RegisterOAuthSessionWithProxy(state, "codex", sessionProxyURL)
			oauthSessions.SetStage(state, "authorizing")
			oauthSessions.MergeDetail(state, map[string]any{
				"task_id":    taskID,
				"proxy_mode": proxyMode,
				"flow":       "siwc_bind",
				"email":      email,
				"account_id": expectedAccountID,
			})
			targetID := recoveryTarget.AuthID
			go func() {
				runCtx, cancelRun := context.WithCancel(bgCtx)
				defer cancelRun()
				go watchOAuthSessionCancel(runCtx, cancelRun, state, "codex")

				tokenData, callbackRes, errBind := h.executeCodexAuthServiceSIWCBind(
					runCtx,
					runner,
					oauthCfg,
					targetID,
					expectedAccountID,
					email,
					password,
					mfaSecret,
					agentName,
					effectiveProxyURL,
					taskID,
					func(stage string) {
						oauthSessions.SetStage(state, stage)
					},
				)
				if errBind != nil {
					if !IsOAuthSessionPending(state, "codex") {
						_ = runner.CancelTask(context.Background(), taskID)
						return
					}
					msg, detail := formatCodexAuthServiceError(errBind, proxyMode, effectiveProxyURL)
					log.Warnf("codex auth-service SIWC-only recovery failed (task_id=%s target=%s): %s", taskID, targetID, msg)
					oauthSessions.SetErrorWithDetail(state, msg, detail)
					return
				}
				if !IsOAuthSessionPending(state, "codex") {
					return
				}
				detail := map[string]any{
					"siwc_bound":     true,
					"siwc_client_id": tokenData.ClientID,
				}
				if callbackRes != nil && callbackRes.SelectedWorkspace != nil {
					detail["selected_workspace"] = callbackRes.SelectedWorkspace
					detail["selection_reason"] = callbackRes.SelectionReason
					detail["candidate_count"] = callbackRes.CandidateCount
				}
				if saveVault {
					m := h.ensureAuthServiceMaintainer()
					if vault, errVault := m.getVault(oauthCfg); errVault == nil {
						pwd := password
						acct := expectedAccountID
						pol := workspacePolicy
						ag := agentName
						maintainSIWC := true
						enabled := true
						upsertIn := codex.AuthServiceAccountUpsert{
							AuthID:          targetID,
							Email:           email,
							Password:        &pwd,
							AccountID:       &acct,
							WorkspacePolicy: &pol,
							AgentName:       &ag,
							MaintainSIWC:    &maintainSIWC,
							Enabled:         &enabled,
							ResetFailure:    true,
						}
						if mfaSecret != "" {
							mfa := mfaSecret
							upsertIn.MFASecret = &mfa
						}
						if sessionProxyURL != "" {
							px := sessionProxyURL
							upsertIn.ProxyURL = &px
						}
						if existingAuth, okAuth := h.lookupAuthFile(targetID, ""); okAuth && existingAuth != nil && !codexMetadataHasOuterTokens(existingAuth.Metadata) {
							maintainCodex := false
							upsertIn.MaintainCodex = &maintainCodex
						}
						if _, errUpsert := vault.Upsert(upsertIn); errUpsert != nil {
							log.Warnf("failed to persist auto-relogin SIWC profile for %s: %v", targetID, errUpsert)
							detail["vault_saved"] = false
							detail["vault_error"] = errUpsert.Error()
						} else {
							detail["vault_saved"] = true
						}
					} else {
						detail["vault_saved"] = false
						detail["vault_error"] = errVault.Error()
					}
				}
				oauthSessions.MergeDetail(state, detail)
				CompleteOAuthSessionWithAuth(state, targetID)
				log.Infof("codex auth-service SIWC-only recovery succeeded (task_id=%s target=%s client_id=%s)", taskID, targetID, tokenData.ClientID)
			}()
			c.JSON(http.StatusOK, gin.H{
				"status":         "ok",
				"state":          state,
				"task_id":        taskID,
				"target_auth_id": targetID,
				"stage":          "authorizing",
				"proxy_mode":     proxyMode,
				"flow":           "siwc_bind",
			})
			return
		}

		h.startStandaloneCodexAuthServiceSIWC(c, bgCtx, runner, oauthCfg, state, taskID, email, password, mfaSecret, workspacePolicy, expectedAccountID, agentName, sessionProxyURL, effectiveProxyURL, proxyMode, saveVault)
		return
	}

	exchangeSession, errSession := codex.NewAuthServiceExchangeSession(time.Now())
	if errSession != nil {
		log.Errorf("Failed to initialize codex auth-service OAuth session: %v", errSession)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate oauth session"})
		return
	}

	openaiAuth := newCodexOAuthService(oauthCfg)
	authURL, errAuthURL := openaiAuth.GenerateAuthURL(exchangeSession.State, exchangeSession.PKCE)
	if errAuthURL != nil {
		log.Errorf("Failed to generate codex authorization URL: %v", errAuthURL)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate authorization url"})
		return
	}

	state := exchangeSession.State
	taskID := strings.ToLower(uuid.NewString())
	RegisterOAuthSessionWithProxy(state, "codex", sessionProxyURL)
	if hasRecoveryTarget {
		SetOAuthSessionTarget(state, recoveryTarget)
	}
	oauthSessions.SetStage(state, "authorizing")
	oauthSessions.MergeDetail(state, map[string]any{
		"task_id":    taskID,
		"proxy_mode": proxyMode,
	})

	authReq := codex.AuthServiceRequest{
		TaskID:            taskID,
		Email:             email,
		Password:          password,
		MFASecret:         mfaSecret,
		AuthURL:           authURL,
		ProxyURL:          effectiveProxyURL,
		WorkspacePolicy:   workspacePolicy,
		ExpectedAccountID: expectedAccountID,
		ExpiresAt:         exchangeSession.ExpiresAt,
	}

	go func() {
		runCtx, cancelRun := context.WithCancel(bgCtx)
		defer cancelRun()
		go watchOAuthSessionCancel(runCtx, cancelRun, state, "codex")

		callbackRes, errAuth := runner.Authenticate(runCtx, authReq, state, codex.AuthServiceOptions{
			OnProgress: func(stage string) {
				oauthSessions.SetStage(state, stage)
			},
		})
		if errAuth != nil {
			if !IsOAuthSessionPending(state, "codex") {
				_ = runner.CancelTask(context.Background(), taskID)
				return
			}
			msg, detail := formatCodexAuthServiceError(errAuth, proxyMode, effectiveProxyURL)
			log.Warnf("codex auth-service login failed (task_id=%s proxy_mode=%s): %s", taskID, proxyMode, msg)
			oauthSessions.SetErrorWithDetail(state, msg, detail)
			return
		}

		if !IsOAuthSessionPending(state, "codex") {
			return
		}

		oauthSessions.SetStage(state, "exchanging_token")
		bundle, errExchange := exchangeSession.Exchange(runCtx, callbackRes.CallbackURL, func(ctx context.Context, code string, pkce *codex.PKCECodes) (*codex.CodexAuthBundle, error) {
			return openaiAuth.ExchangeCodeForTokens(ctx, code, pkce)
		}, time.Now())
		if errExchange != nil {
			if !IsOAuthSessionPending(state, "codex") {
				return
			}
			msg, detail := formatCodexAuthServiceError(errExchange, proxyMode, effectiveProxyURL)
			log.Warnf("codex auth-service token exchange failed (task_id=%s): %s", taskID, msg)
			oauthSessions.SetErrorWithDetail(state, msg, detail)
			return
		}

		if !IsOAuthSessionPending(state, "codex") {
			return
		}

		oauthSessions.SetStage(state, "verifying_identity")
		verifyAccountID := expectedAccountID
		if callbackRes.SelectedWorkspace != nil && strings.TrimSpace(callbackRes.SelectedWorkspace.ID) != "" {
			verifyAccountID = strings.TrimSpace(callbackRes.SelectedWorkspace.ID)
		}
		var verifyHTTPClient *http.Client
		if provider, okClient := openaiAuth.(interface{ HTTPClient() *http.Client }); okClient {
			verifyHTTPClient = provider.HTTPClient()
		}
		verifyCtx, cancelVerify := context.WithTimeout(runCtx, 30*time.Second)
		verifiedIdentity, errVerify := verifyCodexAuthServiceIDToken(verifyCtx, verifyHTTPClient, bundle.TokenData.IDToken, email, verifyAccountID)
		cancelVerify()
		if errVerify != nil {
			if !IsOAuthSessionPending(state, "codex") {
				return
			}
			msg, detail := formatCodexAuthServiceError(errVerify, proxyMode, effectiveProxyURL)
			log.Warnf("codex auth-service identity verification failed (task_id=%s): %s", taskID, msg)
			oauthSessions.SetErrorWithDetail(state, msg, detail)
			return
		}

		if verifiedIdentity != nil {
			if strings.TrimSpace(verifiedIdentity.Email) != "" {
				bundle.TokenData.Email = strings.TrimSpace(verifiedIdentity.Email)
			}
			if strings.TrimSpace(verifiedIdentity.AccountID) != "" {
				bundle.TokenData.AccountID = strings.TrimSpace(verifiedIdentity.AccountID)
			}
			if strings.TrimSpace(verifiedIdentity.PlanType) != "" {
				bundle.TokenData.PlanType = strings.TrimSpace(verifiedIdentity.PlanType)
			}
		}

		oauthSessions.SetStage(state, "saving_credential")
		planType := strings.TrimSpace(bundle.TokenData.PlanType)
		if planType == "" {
			planType = codex.DefaultPlanType
		}
		hashAccountID := ""
		if acctID := strings.TrimSpace(bundle.TokenData.AccountID); acctID != "" {
			digest := sha256.Sum256([]byte(acctID))
			hashAccountID = hex.EncodeToString(digest[:])[:8]
		}

		tokenStorage := openaiAuth.CreateTokenStorage(bundle)
		tokenStorage.PlanType = planType
		fileName := codex.CredentialFileName(tokenStorage.Email, planType, hashAccountID, true)
		metadata := map[string]any{
			"email":      tokenStorage.Email,
			"account_id": tokenStorage.AccountID,
			"plan_type":  planType,
		}
		completionDetail := map[string]any{
			"email":      tokenStorage.Email,
			"account_id": tokenStorage.AccountID,
			"plan_type":  planType,
		}
		if callbackRes.SelectedWorkspace != nil {
			metadata["workspace_kind"] = callbackRes.SelectedWorkspace.Kind
			metadata["workspace_selection_reason"] = callbackRes.SelectionReason
			completionDetail["selected_workspace"] = callbackRes.SelectedWorkspace
			completionDetail["selection_reason"] = callbackRes.SelectionReason
			completionDetail["candidate_count"] = callbackRes.CandidateCount
		}
		oauthSessions.MergeDetail(state, completionDetail)

		record := &coreauth.Auth{
			ID:       fileName,
			Provider: "codex",
			FileName: fileName,
			Storage:  tokenStorage,
			Metadata: metadata,
			Attributes: map[string]string{
				"plan_type": planType,
			},
		}

		saveAutoReloginProfile := func(authID string, maintainSIWC bool) {
			if !saveVault || strings.TrimSpace(authID) == "" {
				return
			}
			m := h.ensureAuthServiceMaintainer()
			vault, errVault := m.getVault(oauthCfg)
			if errVault != nil {
				log.Warnf("failed to open auto-relogin vault for %s: %v", authID, errVault)
				oauthSessions.MergeDetail(state, map[string]any{
					"vault_saved": false,
					"vault_error": errVault.Error(),
				})
				return
			}
			pwd := password
			acct := tokenStorage.AccountID
			pol := workspacePolicy
			ag := agentName
			maintainCodex := true
			enabled := true
			upsertIn := codex.AuthServiceAccountUpsert{
				AuthID:          authID,
				Email:           email,
				Password:        &pwd,
				AccountID:       &acct,
				WorkspacePolicy: &pol,
				AgentName:       &ag,
				MaintainCodex:   &maintainCodex,
				Enabled:         &enabled,
				ResetFailure:    true,
			}
			if mfaSecret != "" {
				mfa := mfaSecret
				upsertIn.MFASecret = &mfa
			}
			if sessionProxyURL != "" {
				px := sessionProxyURL
				upsertIn.ProxyURL = &px
			}
			if maintainSIWC {
				siwcFlag := true
				upsertIn.MaintainSIWC = &siwcFlag
			}
			if _, errUpsert := vault.Upsert(upsertIn); errUpsert != nil {
				log.Warnf("failed to persist auto-relogin profile for %s: %v", authID, errUpsert)
				oauthSessions.MergeDetail(state, map[string]any{
					"vault_saved": false,
					"vault_error": errUpsert.Error(),
				})
				return
			}
			oauthSessions.MergeDetail(state, map[string]any{
				"vault_saved": true,
			})
		}

		// Persist the Codex credential first, then save credentials to the vault before completing
		// the OAuth session so callers immediately observe the enrolled profile on status=ok.
		savedPath, savedGrantHash, hadPrevAuth, prevVersion, prevEpoch, adopted, adoptedVersion, adoptedEpoch, adoptErr, verifyErr, okSaved := h.persistCodexAuthBeforeSIWC(bgCtx, state, sessionProxyURL, record)
		if !okSaved {
			return
		}
		saveAutoReloginProfile(record.ID, doSIWC)

		if !doSIWC {
			if errGuard := claimOAuthSessionCommit(state, "codex"); errGuard != nil {
				return
			}
			CompleteOAuthSessionWithOutcome(state, record.ID, savedGrantHash, strings.TrimSpace(savedPath) != "", adopted, hadPrevAuth, prevVersion, prevEpoch, adoptedVersion, adoptedEpoch, adoptErr, verifyErr)
			log.Infof("codex auth-service login succeeded (task_id=%s account_id=%s saved=%s)", taskID, tokenStorage.AccountID, savedPath)
			return
		}

		if !IsOAuthSessionPending(state, "codex") {
			return
		}
		oauthSessions.SetStage(state, "siwc_authorizing")
		siwcTaskID := strings.ToLower(uuid.NewString())
		siwcTokenData, _, errSIWC := h.executeCodexAuthServiceSIWCBind(
			runCtx,
			runner,
			oauthCfg,
			record.ID,
			tokenStorage.AccountID,
			email,
			password,
			mfaSecret,
			agentName,
			effectiveProxyURL,
			siwcTaskID,
			func(stage string) {
				oauthSessions.SetStage(state, "siwc_"+stage)
			},
		)
		if errSIWC != nil {
			if !IsOAuthSessionPending(state, "codex") {
				_ = runner.CancelTask(context.Background(), siwcTaskID)
				return
			}
			siwcMsg, _ := formatCodexAuthServiceError(errSIWC, proxyMode, effectiveProxyURL)
			log.Warnf("codex auth-service login saved credential %s but SIWC bind failed (siwc_task_id=%s): %s", record.ID, siwcTaskID, siwcMsg)
			oauthSessions.MergeDetail(state, map[string]any{
				"siwc_bound": false,
				"siwc_error": siwcMsg,
			})
		} else {
			oauthSessions.MergeDetail(state, map[string]any{
				"siwc_bound":     true,
				"siwc_client_id": siwcTokenData.ClientID,
			})
		}
		if errGuard := claimOAuthSessionCommit(state, "codex"); errGuard != nil {
			return
		}
		CompleteOAuthSessionWithOutcome(state, record.ID, savedGrantHash, strings.TrimSpace(savedPath) != "", adopted, hadPrevAuth, prevVersion, prevEpoch, adoptedVersion, adoptedEpoch, adoptErr, verifyErr)
		log.Infof("codex auth-service combined login+SIWC completed (task_id=%s siwc_task_id=%s account_id=%s saved=%s siwc_bound=%v)", taskID, siwcTaskID, tokenStorage.AccountID, savedPath, errSIWC == nil)
	}()

	respPayload := gin.H{
		"status":     "ok",
		"state":      state,
		"task_id":    taskID,
		"stage":      "authorizing",
		"proxy_mode": proxyMode,
	}
	if hasRecoveryTarget {
		respPayload["target_auth_id"] = recoveryTarget.AuthID
	}
	c.JSON(http.StatusOK, respPayload)
}

func formatCodexAuthServiceError(err error, proxyMode, proxyURL string) (string, map[string]any) {
	detail := map[string]any{}
	if err == nil {
		return "Authentication failed", detail
	}
	var authErr *codex.AuthServiceError
	if errors.As(err, &authErr) {
		if authErr.Code != "" {
			detail["error_code"] = authErr.Code
		}
		if authErr.Stage != "" {
			detail["error_stage"] = authErr.Stage
		}
		detail["retryable"] = authErr.Retryable
		if authErr.RetryAfter > 0 {
			detail["retry_after"] = authErr.RetryAfter
		}
		msg := codexAuthServiceErrorMessage(authErr, proxyMode)
		return redactSessionProxyInString(msg, proxyURL), detail
	}
	return redactSessionProxyInString(err.Error(), proxyURL), detail
}

func codexAuthServiceErrorMessage(err *codex.AuthServiceError, proxyMode string) string {
	switch err.Code {
	case "unauthorized":
		return "codex-auth-service rejected the service token (401)"
	case "capacity_exceeded":
		if err.RetryAfter > 0 {
			return fmt.Sprintf("codex-auth-service capacity exceeded; retry after %ds", err.RetryAfter)
		}
		return "codex-auth-service capacity exceeded"
	case "engine_not_ready", "service_stopping":
		return "codex-auth-service is not ready (" + err.Code + ")"
	case "invalid_request":
		if proxyMode == "direct" {
			return "codex-auth-service rejected request (invalid_request): when no proxy is passed, ensure codex-auth-service is started with AUTH_ALLOW_DIRECT=true"
		}
		return "codex-auth-service rejected request (invalid_request)"
	case "password_rejected":
		return "OpenAI rejected the account password (password_rejected)"
	case "mfa_secret_required":
		return "Account requires TOTP 2FA; provide Base32 mfa_secret (mfa_secret_required)"
	case "mfa_failed":
		return "TOTP verification failed; check mfa_secret and system clock (mfa_failed)"
	case "workspace_not_found":
		return "Specified expected_account_id was not found in available workspaces (workspace_not_found)"
	case "interaction_required", "unsupported_auth_state":
		return "Login requires unsupported interactive step (" + err.Code + ")"
	case "proxy_unreachable":
		return "Proxy connection failed in codex-auth-service (proxy_unreachable)"
	case "upstream_network_error", "upstream_timeout":
		return "Upstream network error or timeout (" + err.Code + ")"
	case "upstream_rate_limited":
		return "Upstream OpenAI rate limit reached (upstream_rate_limited)"
	case "auth_material_unavailable":
		return "codex-auth-service dynamic auth material unavailable; check upstream SDK compatibility (auth_material_unavailable)"
	case "auth_worker_failed":
		return "codex-auth-service worker failed; check service concurrency/memory limits (auth_worker_failed)"
	case "exchange_outcome_unknown":
		return "Token exchange outcome unknown; start a fresh login session (exchange_outcome_unknown)"
	case "token_verification_failed":
		return "ID token signature/claims verification failed (token_verification_failed)"
	case "identity_mismatch":
		return "Verified ID token email or workspace did not match request (identity_mismatch)"
	default:
		if err.Message != "" {
			return fmt.Sprintf("%s: %s", err.Code, err.Message)
		}
		if err.Code != "" {
			return err.Code
		}
		return err.Error()
	}
}

func (h *Handler) persistCodexAuthBeforeSIWC(ctx context.Context, state, sessionProxyURL string, record *coreauth.Auth) (
	savedPath, savedGrantHash string,
	hadPrevAuth bool,
	prevVersion, prevEpoch uint64,
	adopted bool,
	adoptedVersion, adoptedEpoch uint64,
	adoptErr, verifyErr string,
	ok bool,
) {
	if record == nil {
		SetOAuthSessionError(state, "Failed to save authentication tokens")
		return "", "", false, 0, 0, false, 0, 0, "", "", false
	}
	target, hasTarget := GetOAuthSessionTarget(state)
	isTargeted := hasTarget && strings.TrimSpace(target.AuthID) != ""
	if isTargeted {
		if strings.TrimSpace(target.Provider) != "" && strings.TrimSpace(record.Provider) != "" &&
			!h.oauthTargetProviderMatches(target.Provider, record.Provider) {
			SetOAuthSessionError(state, "Authenticated account does not match target credential")
			return "", "", false, 0, 0, false, 0, 0, "", "", false
		}
		if !applyOAuthRecoveryTargetToRecord(target, record) {
			SetOAuthSessionError(state, "Authenticated account does not match target credential")
			return "", "", false, 0, 0, false, 0, 0, "", "", false
		}
		ctx = withTargetedOAuthSave(ctx)
	}
	if h != nil && h.authManager != nil {
		if existing, okExisting := h.authManager.GetByID(record.ID); okExisting && existing != nil {
			hadPrevAuth = true
			prevVersion = existing.CredentialVersion
			prevEpoch = existing.RegistrationEpoch
		}
	}
	applySessionProxyToAuthRecord(record, sessionProxyURL)
	var errSave error
	savedPath, errSave = h.saveTokenRecord(ctx, record)
	if errSave != nil && strings.TrimSpace(savedPath) == "" {
		SetOAuthSessionError(state, "Failed to save authentication tokens")
		log.Errorf("Failed to save authentication tokens before SIWC bind: %v", errSave)
		return "", "", false, 0, 0, false, 0, 0, "", "", false
	}
	savedGrantHash = authGrantFingerprint(record)
	if errSave != nil {
		adoptErr = "Credential saved to storage, but runtime adoption failed"
	} else if h != nil && h.authManager != nil {
		if runtimeAuth, okRuntime := h.authManager.GetByID(record.ID); okRuntime && runtimeAuth != nil {
			if authGrantFingerprint(runtimeAuth) == savedGrantHash || runtimeAuth.AdoptedGrantHash == savedGrantHash {
				adopted = true
				adoptedVersion = runtimeAuth.CredentialVersion
				adoptedEpoch = runtimeAuth.RegistrationEpoch
			} else {
				adoptErr = "Credential saved to storage, but runtime did not adopt the new credential version"
			}
		} else {
			adoptErr = "Credential saved to storage, but was not registered in active runtime"
		}
	}
	if adopted && isTargeted && target.VerifyAfterLogin && h != nil && h.authManager != nil {
		if _, errVerify := h.authManager.VerifyInference(ctx, record.ID, target.VerifyModel); errVerify != nil {
			verifyErr = coreauth.SanitizeRenewalMessage(errVerify.Error())
		}
	}
	return savedPath, savedGrantHash, hadPrevAuth, prevVersion, prevEpoch, adopted, adoptedVersion, adoptedEpoch, adoptErr, verifyErr, true
}

func (h *Handler) executeCodexAuthServiceSIWCBind(
	ctx context.Context,
	runner codexAuthServiceRunner,
	cfg *config.Config,
	targetID, expectedAccountID, email, password, mfaSecret, agentName, effectiveProxyURL, taskID string,
	onProgress func(stage string),
) (*codex.CodexSIWCTokenData, *codex.AuthServiceCallbackResult, error) {
	if h == nil || h.authManager == nil {
		return nil, nil, &codex.AuthServiceError{Code: "configuration_invalid", Message: "auth manager unavailable"}
	}
	if cfg == nil {
		return nil, nil, &codex.AuthServiceError{Code: "configuration_invalid", Message: "configuration unavailable"}
	}

	h.siwcCommitMu.Lock()
	h.mu.Lock()
	manager, factory := h.authManager, h.siwcOAuthFactory
	h.mu.Unlock()

	target, okTarget := manager.GetByID(targetID)
	if !okTarget || target == nil {
		for _, auth := range manager.List() {
			if auth.FileName == targetID {
				target = auth
				break
			}
		}
	}
	if target == nil || !siwcBindEligible(target) {
		h.siwcCommitMu.Unlock()
		return nil, nil, &codex.AuthServiceError{Code: "invalid_request", Message: "SIWC binding target is unavailable or not a file-backed Codex credential"}
	}
	path, diskMeta, errPath := resolveSIWCBindFile(cfg.AuthDir, authAttribute(target, "path"))
	if errPath != nil {
		h.siwcCommitMu.Unlock()
		return nil, nil, &codex.AuthServiceError{Code: "invalid_request", Message: "SIWC binding target file is unavailable"}
	}
	targetEpoch := target.RegistrationEpoch
	targetAccountID, _ := target.Metadata["account_id"].(string)
	if strings.TrimSpace(targetAccountID) == "" {
		targetAccountID, _ = diskMeta["account_id"].(string)
	}
	deviceID := ""
	if section, okSection := diskMeta["siwc"].(map[string]any); okSection {
		if existing, _ := section["device_id"].(string); codex.IsValidUUID(existing) {
			deviceID = strings.ToLower(strings.TrimSpace(existing))
		}
	}
	h.siwcCommitMu.Unlock()

	if strings.TrimSpace(expectedAccountID) == "" {
		expectedAccountID = strings.TrimSpace(targetAccountID)
	}

	siwcSession, errSession := codex.NewAuthServiceSIWCExchangeSession(deviceID, codex.SIWCRedirectURI, time.Now())
	if errSession != nil {
		return nil, nil, errSession
	}

	var siwcService siwcOAuthService = codex.NewCodexAuthWithProxyURL(cfg, effectiveProxyURL)
	if factory != nil {
		siwcService = factory(cfg, effectiveProxyURL)
	}
	authURL, errURL := siwcService.GenerateSIWCAuthURL(siwcSession.State, siwcSession.Nonce, siwcSession.DeviceID, siwcSession.RedirectURI, siwcSession.PKCE)
	if errURL != nil {
		return nil, nil, errURL
	}

	siwcReq := codex.AuthServiceRequest{
		TaskID:            taskID,
		Email:             email,
		Password:          password,
		MFASecret:         mfaSecret,
		AuthURL:           authURL,
		ProxyURL:          effectiveProxyURL,
		WorkspacePolicy:   cfg.Codex.AuthService.EffectiveWorkspacePolicy(),
		ExpectedAccountID: expectedAccountID,
		AgentName:         agentName,
		ExpiresAt:         siwcSession.ExpiresAt,
	}

	callbackRes, errAuth := runner.AuthenticateSIWC(ctx, siwcReq, siwcSession.State, siwcSession.RedirectURI, codex.AuthServiceOptions{
		OnProgress: onProgress,
	})
	if errAuth != nil {
		return nil, nil, errAuth
	}

	if onProgress != nil {
		onProgress("exchanging_token")
	}
	tokenData, errExchange := siwcSession.Exchange(ctx, callbackRes.CallbackURL, func(exCtx context.Context, code, issuedClientID, redirectURI, devID string, pkce *codex.PKCECodes) (*codex.CodexSIWCTokenData, error) {
		return siwcService.ExchangeSIWCCodeForTokens(exCtx, code, issuedClientID, redirectURI, devID, pkce)
	}, time.Now())
	if errExchange != nil {
		return nil, callbackRes, errExchange
	}

	if onProgress != nil {
		onProgress("verifying_identity")
	}
	verifyAccountID := expectedAccountID
	if callbackRes.SelectedWorkspace != nil && strings.TrimSpace(callbackRes.SelectedWorkspace.ID) != "" {
		verifyAccountID = strings.TrimSpace(callbackRes.SelectedWorkspace.ID)
	}
	var verifyHTTPClient *http.Client
	if provider, okClient := siwcService.(interface{ HTTPClient() *http.Client }); okClient {
		verifyHTTPClient = provider.HTTPClient()
	}
	verifyCtx, cancelVerify := context.WithTimeout(ctx, 30*time.Second)
	_, errVerify := verifyCodexAuthServiceSIWCIDToken(verifyCtx, verifyHTTPClient, tokenData.IDToken, tokenData.ClientID, siwcSession.Nonce, email, verifyAccountID)
	cancelVerify()
	if errVerify != nil {
		return nil, callbackRes, errVerify
	}

	if onProgress != nil {
		onProgress("binding_siwc")
	}
	h.siwcCommitMu.Lock()
	var persisted *coreauth.Auth
	var errBind error
	latestPath, _, errLatestPath := resolveSIWCBindFile(cfg.AuthDir, path)
	if errLatestPath != nil || latestPath != path {
		h.siwcCommitMu.Unlock()
		return nil, callbackRes, &codex.AuthServiceError{Code: "invalid_request", Message: "SIWC binding target file changed or is no longer available"}
	}
	persisted, errBind = manager.BindCodexSIWC(ctx, target.ID, targetEpoch, targetAccountID, tokenData)
	h.siwcCommitMu.Unlock()
	if errBind != nil {
		return nil, callbackRes, errBind
	}

	if persisted != nil {
		h.mu.Lock()
		hook := h.postAuthPersistHook
		h.mu.Unlock()
		if hook != nil {
			if errHook := hook(context.Background(), persisted); errHook != nil {
				log.Warn("SIWC binding saved via codex-auth-service but post-auth notification failed")
			}
		}
	}
	return tokenData, callbackRes, nil
}

func (h *Handler) executeStandaloneCodexAuthServiceSIWC(
	ctx context.Context,
	runner codexAuthServiceRunner,
	cfg *config.Config,
	email, password, mfaSecret, workspacePolicy, expectedAccountID, agentName, effectiveProxyURL, taskID string,
	onProgress func(stage string),
) (*codex.CodexSIWCTokenData, *codex.VerifiedCodexIdentity, *codex.AuthServiceCallbackResult, error) {
	if cfg == nil {
		return nil, nil, nil, &codex.AuthServiceError{Code: "configuration_invalid", Message: "configuration unavailable"}
	}
	siwcSession, errSession := codex.NewAuthServiceSIWCExchangeSession("", codex.SIWCRedirectURI, time.Now())
	if errSession != nil {
		return nil, nil, nil, errSession
	}
	h.mu.Lock()
	factory := h.siwcOAuthFactory
	h.mu.Unlock()
	var siwcService siwcOAuthService = codex.NewCodexAuthWithProxyURL(cfg, effectiveProxyURL)
	if factory != nil {
		siwcService = factory(cfg, effectiveProxyURL)
	}
	authURL, errURL := siwcService.GenerateSIWCAuthURL(siwcSession.State, siwcSession.Nonce, siwcSession.DeviceID, siwcSession.RedirectURI, siwcSession.PKCE)
	if errURL != nil {
		return nil, nil, nil, errURL
	}
	if strings.TrimSpace(workspacePolicy) == "" {
		workspacePolicy = cfg.Codex.AuthService.EffectiveWorkspacePolicy()
	}
	siwcReq := codex.AuthServiceRequest{
		TaskID:            taskID,
		Email:             email,
		Password:          password,
		MFASecret:         mfaSecret,
		AuthURL:           authURL,
		ProxyURL:          effectiveProxyURL,
		WorkspacePolicy:   workspacePolicy,
		ExpectedAccountID: expectedAccountID,
		AgentName:         agentName,
		ExpiresAt:         siwcSession.ExpiresAt,
	}
	callbackRes, errAuth := runner.AuthenticateSIWC(ctx, siwcReq, siwcSession.State, siwcSession.RedirectURI, codex.AuthServiceOptions{
		OnProgress: onProgress,
	})
	if errAuth != nil {
		return nil, nil, nil, errAuth
	}
	if onProgress != nil {
		onProgress("exchanging_token")
	}
	tokenData, errExchange := siwcSession.Exchange(ctx, callbackRes.CallbackURL, func(exCtx context.Context, code, issuedClientID, redirectURI, devID string, pkce *codex.PKCECodes) (*codex.CodexSIWCTokenData, error) {
		return siwcService.ExchangeSIWCCodeForTokens(exCtx, code, issuedClientID, redirectURI, devID, pkce)
	}, time.Now())
	if errExchange != nil {
		return nil, nil, callbackRes, errExchange
	}
	if onProgress != nil {
		onProgress("verifying_identity")
	}
	verifyAccountID := expectedAccountID
	if callbackRes.SelectedWorkspace != nil && strings.TrimSpace(callbackRes.SelectedWorkspace.ID) != "" {
		verifyAccountID = strings.TrimSpace(callbackRes.SelectedWorkspace.ID)
	}
	var verifyHTTPClient *http.Client
	if provider, okClient := siwcService.(interface{ HTTPClient() *http.Client }); okClient {
		verifyHTTPClient = provider.HTTPClient()
	}
	verifyCtx, cancelVerify := context.WithTimeout(ctx, 30*time.Second)
	verifiedIdentity, errVerify := verifyCodexAuthServiceSIWCIDToken(verifyCtx, verifyHTTPClient, tokenData.IDToken, tokenData.ClientID, siwcSession.Nonce, email, verifyAccountID)
	cancelVerify()
	if errVerify != nil {
		return nil, nil, callbackRes, errVerify
	}
	return tokenData, verifiedIdentity, callbackRes, nil
}

func (h *Handler) startStandaloneCodexAuthServiceSIWC(
	c *gin.Context,
	bgCtx context.Context,
	runner codexAuthServiceRunner,
	oauthCfg *config.Config,
	state, taskID, email, password, mfaSecret, workspacePolicy, expectedAccountID, agentName, sessionProxyURL, effectiveProxyURL, proxyMode string,
	saveVault bool,
) {
	RegisterOAuthSessionWithProxy(state, "codex", sessionProxyURL)
	oauthSessions.SetStage(state, "authorizing")
	oauthSessions.MergeDetail(state, map[string]any{
		"task_id":    taskID,
		"proxy_mode": proxyMode,
		"flow":       "siwc_only",
		"email":      email,
	})

	go func() {
		runCtx, cancelRun := context.WithCancel(bgCtx)
		defer cancelRun()
		go watchOAuthSessionCancel(runCtx, cancelRun, state, "codex")

		tokenData, verifiedIdentity, callbackRes, errAuth := h.executeStandaloneCodexAuthServiceSIWC(
			runCtx,
			runner,
			oauthCfg,
			email,
			password,
			mfaSecret,
			workspacePolicy,
			expectedAccountID,
			agentName,
			effectiveProxyURL,
			taskID,
			func(stage string) {
				oauthSessions.SetStage(state, stage)
			},
		)
		if errAuth != nil {
			if !IsOAuthSessionPending(state, "codex") {
				_ = runner.CancelTask(context.Background(), taskID)
				return
			}
			msg, detail := formatCodexAuthServiceError(errAuth, proxyMode, effectiveProxyURL)
			log.Warnf("codex auth-service standalone SIWC login failed (task_id=%s proxy_mode=%s): %s", taskID, proxyMode, msg)
			oauthSessions.SetErrorWithDetail(state, msg, detail)
			return
		}
		if !IsOAuthSessionPending(state, "codex") {
			return
		}

		oauthSessions.SetStage(state, "saving_credential")
		emailHint := email
		accountHint := expectedAccountID
		planHint := ""
		if callbackRes != nil && callbackRes.SelectedWorkspace != nil && strings.TrimSpace(callbackRes.SelectedWorkspace.ID) != "" {
			accountHint = strings.TrimSpace(callbackRes.SelectedWorkspace.ID)
		}
		if verifiedIdentity != nil {
			if strings.TrimSpace(verifiedIdentity.Email) != "" {
				emailHint = strings.TrimSpace(verifiedIdentity.Email)
			}
			if strings.TrimSpace(verifiedIdentity.AccountID) != "" {
				accountHint = strings.TrimSpace(verifiedIdentity.AccountID)
			}
			if strings.TrimSpace(verifiedIdentity.PlanType) != "" {
				planHint = strings.TrimSpace(verifiedIdentity.PlanType)
			}
		}

		record, resolvedEmail, resolvedAccountID, resolvedPlanType := buildStandaloneSIWCCodexAuthRecord(tokenData, emailHint, accountHint, planHint)
		if record == nil {
			oauthSessions.SetErrorWithDetail(state, "Failed to build standalone SIWC credential", nil)
			return
		}
		if callbackRes != nil && callbackRes.SelectedWorkspace != nil {
			record.Metadata["workspace_kind"] = callbackRes.SelectedWorkspace.Kind
			record.Metadata["workspace_selection_reason"] = callbackRes.SelectionReason
		}

		detail := map[string]any{
			"flow":           "siwc_only",
			"email":          resolvedEmail,
			"account_id":     resolvedAccountID,
			"plan_type":      resolvedPlanType,
			"siwc_bound":     true,
			"siwc_client_id": tokenData.ClientID,
		}
		if callbackRes != nil && callbackRes.SelectedWorkspace != nil {
			detail["selected_workspace"] = callbackRes.SelectedWorkspace
			detail["selection_reason"] = callbackRes.SelectionReason
			detail["candidate_count"] = callbackRes.CandidateCount
		}
		oauthSessions.MergeDetail(state, detail)

		savedPath, savedGrantHash, hadPrevAuth, prevVersion, prevEpoch, adopted, adoptedVersion, adoptedEpoch, adoptErr, verifyErr, okSaved := h.persistCodexAuthBeforeSIWC(bgCtx, state, sessionProxyURL, record)
		if !okSaved {
			return
		}

		if saveVault {
			m := h.ensureAuthServiceMaintainer()
			if vault, errVault := m.getVault(oauthCfg); errVault == nil {
				pwd := password
				acct := resolvedAccountID
				pol := workspacePolicy
				ag := agentName
				maintainCodex := false
				maintainSIWC := true
				enabled := true
				upsertIn := codex.AuthServiceAccountUpsert{
					AuthID:          record.ID,
					Email:           firstNonEmpty(resolvedEmail, email),
					Password:        &pwd,
					AccountID:       &acct,
					WorkspacePolicy: &pol,
					AgentName:       &ag,
					MaintainCodex:   &maintainCodex,
					MaintainSIWC:    &maintainSIWC,
					Enabled:         &enabled,
					ResetFailure:    true,
				}
				if mfaSecret != "" {
					mfa := mfaSecret
					upsertIn.MFASecret = &mfa
				}
				if sessionProxyURL != "" {
					px := sessionProxyURL
					upsertIn.ProxyURL = &px
				}
				if _, errUpsert := vault.Upsert(upsertIn); errUpsert != nil {
					log.Warnf("failed to persist standalone SIWC vault profile for %s: %v", record.ID, errUpsert)
					oauthSessions.MergeDetail(state, map[string]any{
						"vault_saved": false,
						"vault_error": errUpsert.Error(),
					})
				} else {
					oauthSessions.MergeDetail(state, map[string]any{
						"vault_saved": true,
					})
				}
			} else {
				oauthSessions.MergeDetail(state, map[string]any{
					"vault_saved": false,
					"vault_error": errVault.Error(),
				})
			}
		}

		if errGuard := claimOAuthSessionCommit(state, "codex"); errGuard != nil {
			return
		}
		CompleteOAuthSessionWithOutcome(state, record.ID, savedGrantHash, strings.TrimSpace(savedPath) != "", adopted, hadPrevAuth, prevVersion, prevEpoch, adoptedVersion, adoptedEpoch, adoptErr, verifyErr)
		log.Infof("codex auth-service standalone SIWC login succeeded (task_id=%s account_id=%s saved=%s client_id=%s)", taskID, resolvedAccountID, savedPath, tokenData.ClientID)
	}()

	c.JSON(http.StatusOK, gin.H{
		"status":     "ok",
		"state":      state,
		"task_id":    taskID,
		"stage":      "authorizing",
		"proxy_mode": proxyMode,
		"flow":       "siwc_only",
		"standalone": true,
	})
}

type codexAuthServiceSIWCBindRequest struct {
	Name               string `json:"name"`
	TargetAuthID       string `json:"target_auth_id"`
	AuthID             string `json:"auth_id"`
	AuthIndex          string `json:"auth_index"`
	Standalone         bool   `json:"standalone"`
	Email              string `json:"email"`
	Password           string `json:"password"`
	MFASecret          string `json:"mfa_secret"`
	WorkspacePolicy    string `json:"workspace_policy"`
	ExpectedAccountID  string `json:"expected_account_id"`
	AgentName          string `json:"agent_name"`
	SaveForAutoRelogin *bool  `json:"save_for_auto_relogin"`
	ProxyURL           string `json:"proxy_url"`
	ProxyURLKebab      string `json:"proxy-url"`
}

// StartCodexAuthServiceSIWCBind initiates an asynchronous browserless SIWC binding
// for an existing file-backed Codex OAuth credential (or standalone SIWC-only credential
// when standalone=true) via codex-auth-service (POST /v2/siwc).
func (h *Handler) StartCodexAuthServiceSIWCBind(c *gin.Context) {
	rawBody, errRead := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req codexAuthServiceSIWCBindRequest
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
		return
	}

	baseCfg := h.configSnapshot()
	if baseCfg == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "configuration unavailable"})
		return
	}
	authSvcCfg := baseCfg.Codex.AuthService
	baseURL := authSvcCfg.EffectiveBaseURL()
	if baseURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service base_url is not configured"})
		return
	}
	serviceToken, errToken := authSvcCfg.ResolveServiceToken()
	if errToken != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errToken.Error()})
		return
	}
	if strings.TrimSpace(serviceToken) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service service_token is not configured"})
		return
	}

	targetName := firstNonEmpty(strings.TrimSpace(req.Name), strings.TrimSpace(req.TargetAuthID), strings.TrimSpace(req.AuthID))
	targetAuthIndex := strings.TrimSpace(req.AuthIndex)
	if targetName == "" && targetAuthIndex == "" && !req.Standalone {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name or auth_index is required"})
		return
	}
	if req.Standalone && (targetName != "" || targetAuthIndex != "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "standalone cannot be combined with name or auth_index"})
		return
	}

	if req.Standalone {
		policyInput := strings.TrimSpace(req.WorkspacePolicy)
		if policyInput == "" {
			policyInput = authSvcCfg.EffectiveWorkspacePolicy()
		}
		workspacePolicy, errPolicy := codex.NormalizeAuthServiceWorkspacePolicy(policyInput)
		if errPolicy != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": errPolicy.Error()})
			return
		}
		expectedAccountID, errAccount := codex.ValidateAuthServiceExpectedAccountID(req.ExpectedAccountID)
		if errAccount != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": errAccount.Error()})
			return
		}
		agentName, errAgent := codex.ValidateAuthServiceAgentName(req.AgentName)
		if errAgent != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": errAgent.Error()})
			return
		}
		rawProxySnake := strings.TrimSpace(req.ProxyURL)
		rawProxyKebab := strings.TrimSpace(req.ProxyURLKebab)
		if rawProxySnake != "" && rawProxyKebab != "" && rawProxySnake != rawProxyKebab {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
			return
		}
		rawSessionProxy := rawProxySnake
		if rawSessionProxy == "" {
			rawSessionProxy = rawProxyKebab
		}
		sessionProxyURL, errProxy := validateOAuthSessionProxyURL(rawSessionProxy)
		if errProxy != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
			return
		}

		email := strings.TrimSpace(req.Email)
		password := req.Password
		mfaSecret := strings.TrimSpace(req.MFASecret)
		if password == "" || mfaSecret == "" {
			m := h.ensureAuthServiceMaintainer()
			if vault, errVault := m.getVault(baseCfg); errVault == nil {
				if vp, vs, errFind := vault.FindMatch("", email, expectedAccountID, true); errFind == nil && vp != nil && vs != nil {
					if password == "" && vs.Password != "" {
						password = vs.Password
					}
					if mfaSecret == "" && vs.MFASecret != "" {
						mfaSecret = vs.MFASecret
					}
				}
			}
		}
		if email == "" || len(email) > 320 || !strings.Contains(email, "@") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "valid email is required"})
			return
		}
		if password == "" || len(password) > 4096 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "password is required"})
			return
		}
		if _, errMFA := codex.NormalizeAuthServiceMFASecret(mfaSecret); errMFA != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": errMFA.Error()})
			return
		}

		oauthCfg := h.oauthConfigWithProxy(sessionProxyURL)
		effectiveProxyURL := ""
		if oauthCfg != nil {
			effectiveProxyURL = strings.TrimSpace(oauthCfg.ProxyURL)
		}
		proxyMode := "direct"
		if sessionProxyURL != "" {
			proxyMode = "session_proxy"
		} else if effectiveProxyURL != "" {
			proxyMode = "global_proxy"
		}
		if effectiveProxyURL != "" {
			if _, errResolved := codex.ResolveAuthServiceProxy(effectiveProxyURL, nil); errResolved != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "configured proxy URL is unsupported by codex-auth-service"})
				return
			}
		}

		runner, errRunner := newCodexAuthServiceRunner(baseURL, serviceToken)
		if errRunner != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": errRunner.Error()})
			return
		}
		state, errState := codex.GenerateAuthServiceState()
		if errState != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate oauth session state"})
			return
		}
		taskID := strings.ToLower(uuid.NewString())
		bgCtx := PopulateAuthContext(context.Background(), c)
		h.startStandaloneCodexAuthServiceSIWC(c, bgCtx, runner, oauthCfg, state, taskID, email, password, mfaSecret, workspacePolicy, expectedAccountID, agentName, sessionProxyURL, effectiveProxyURL, proxyMode, shouldSaveForAutoRelogin(req.SaveForAutoRelogin))
		return
	}

	h.mu.Lock()
	manager := h.authManager
	h.mu.Unlock()
	if manager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth manager unavailable"})
		return
	}

	target, okTarget := h.lookupAuthFile(targetName, targetAuthIndex)
	if !okTarget || target == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "auth file not found"})
		return
	}
	if !siwcBindEligible(target) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "SIWC binding requires a file-backed Codex OAuth credential"})
		return
	}
	_, diskMeta, errPath := resolveSIWCBindFile(baseCfg.AuthDir, authAttribute(target, "path"))
	if errPath != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "SIWC binding target is unavailable or invalid"})
		return
	}

	targetAccountID, _ := target.Metadata["account_id"].(string)
	if strings.TrimSpace(targetAccountID) == "" {
		targetAccountID, _ = diskMeta["account_id"].(string)
	}
	targetAccountID = strings.TrimSpace(targetAccountID)

	email := strings.TrimSpace(req.Email)
	if email == "" {
		targetEmail, _ := authIdentityEmailAndAccountID(target)
		if targetEmail == "" {
			targetEmail, _ = diskMeta["email"].(string)
		}
		email = strings.TrimSpace(targetEmail)
	}
	password := req.Password
	mfaSecret := strings.TrimSpace(req.MFASecret)
	if password == "" || mfaSecret == "" || email == "" {
		m := h.ensureAuthServiceMaintainer()
		if vault, errVault := m.getVault(baseCfg); errVault == nil {
			if vp, vs, errFind := vault.FindMatch(target.ID, email, targetAccountID, true); errFind == nil && vp != nil {
				if email == "" && strings.TrimSpace(vp.Email) != "" {
					email = strings.TrimSpace(vp.Email)
				}
				if vs != nil {
					if password == "" && vs.Password != "" {
						password = vs.Password
					}
					if mfaSecret == "" && vs.MFASecret != "" {
						mfaSecret = vs.MFASecret
					}
				}
			}
		}
	}
	if email == "" || len(email) > 320 || !strings.Contains(email, "@") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email is required"})
		return
	}
	if password == "" || len(password) > 4096 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password is required"})
		return
	}
	if _, errMFA := codex.NormalizeAuthServiceMFASecret(mfaSecret); errMFA != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errMFA.Error()})
		return
	}
	agentName, errAgent := codex.ValidateAuthServiceAgentName(req.AgentName)
	if errAgent != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errAgent.Error()})
		return
	}

	rawProxySnake := strings.TrimSpace(req.ProxyURL)
	rawProxyKebab := strings.TrimSpace(req.ProxyURLKebab)
	if rawProxySnake != "" && rawProxyKebab != "" && rawProxySnake != rawProxyKebab {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
		return
	}
	rawSessionProxy := rawProxySnake
	if rawSessionProxy == "" {
		rawSessionProxy = rawProxyKebab
	}
	sessionProxyURL, errProxy := validateOAuthSessionProxyURL(rawSessionProxy)
	if errProxy != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
		return
	}

	credProxyURL, errCredProxy := resolveSIWCBindProxyURL(target, diskMeta)
	if errCredProxy != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "SIWC binding target has invalid proxy_url"})
		return
	}

	effectiveProxyURL := ""
	proxyMode := "direct"
	if sessionProxyURL != "" {
		effectiveProxyURL = sessionProxyURL
		proxyMode = "session_proxy"
	} else if credProxyURL != "" {
		effectiveProxyURL = credProxyURL
		proxyMode = "credential_proxy"
	} else if globalProxy := strings.TrimSpace(baseCfg.ProxyURL); globalProxy != "" {
		effectiveProxyURL = globalProxy
		proxyMode = "global_proxy"
	}
	if effectiveProxyURL != "" {
		if _, errResolved := codex.ResolveAuthServiceProxy(effectiveProxyURL, nil); errResolved != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "configured proxy URL is unsupported by codex-auth-service"})
			return
		}
	}

	runner, errRunner := newCodexAuthServiceRunner(baseURL, serviceToken)
	if errRunner != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errRunner.Error()})
		return
	}

	state, errState := codex.GenerateAuthServiceState()
	if errState != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate oauth session state"})
		return
	}
	taskID := strings.ToLower(uuid.NewString())

	RegisterOAuthSessionWithProxy(state, "codex", sessionProxyURL)
	oauthSessions.SetStage(state, "authorizing")
	oauthSessions.MergeDetail(state, map[string]any{
		"task_id":    taskID,
		"proxy_mode": proxyMode,
		"flow":       "siwc_bind",
		"email":      email,
		"account_id": targetAccountID,
	})

	bgCtx := PopulateAuthContext(context.Background(), c)
	targetID := target.ID
	oauthCfg := h.oauthConfigWithProxy(effectiveProxyURL)
	saveVault := shouldSaveForAutoRelogin(req.SaveForAutoRelogin)

	go func() {
		runCtx, cancelRun := context.WithCancel(bgCtx)
		defer cancelRun()
		go watchOAuthSessionCancel(runCtx, cancelRun, state, "codex")

		tokenData, callbackRes, errBind := h.executeCodexAuthServiceSIWCBind(
			runCtx,
			runner,
			oauthCfg,
			targetID,
			targetAccountID,
			email,
			password,
			mfaSecret,
			agentName,
			effectiveProxyURL,
			taskID,
			func(stage string) {
				oauthSessions.SetStage(state, stage)
			},
		)
		if errBind != nil {
			if !IsOAuthSessionPending(state, "codex") {
				_ = runner.CancelTask(context.Background(), taskID)
				return
			}
			msg, detail := formatCodexAuthServiceError(errBind, proxyMode, effectiveProxyURL)
			log.Warnf("codex auth-service SIWC bind failed (task_id=%s target=%s): %s", taskID, targetID, msg)
			oauthSessions.SetErrorWithDetail(state, msg, detail)
			return
		}
		if !IsOAuthSessionPending(state, "codex") {
			return
		}
		detail := map[string]any{
			"siwc_bound":     true,
			"siwc_client_id": tokenData.ClientID,
		}
		if callbackRes != nil && callbackRes.SelectedWorkspace != nil {
			detail["selected_workspace"] = callbackRes.SelectedWorkspace
			detail["selection_reason"] = callbackRes.SelectionReason
			detail["candidate_count"] = callbackRes.CandidateCount
		}
		if saveVault {
			m := h.ensureAuthServiceMaintainer()
			if vault, errVault := m.getVault(oauthCfg); errVault == nil {
				pwd := password
				acct := targetAccountID
				ag := agentName
				maintainSIWC := true
				enabled := true
				upsertIn := codex.AuthServiceAccountUpsert{
					AuthID:       targetID,
					Email:        email,
					Password:     &pwd,
					AccountID:    &acct,
					AgentName:    &ag,
					MaintainSIWC: &maintainSIWC,
					Enabled:      &enabled,
					ResetFailure: true,
				}
				if mfaSecret != "" {
					mfa := mfaSecret
					upsertIn.MFASecret = &mfa
				}
				if sessionProxyURL != "" {
					px := sessionProxyURL
					upsertIn.ProxyURL = &px
				}
				if _, errUpsert := vault.Upsert(upsertIn); errUpsert != nil {
					log.Warnf("failed to persist auto-relogin SIWC profile for %s: %v", targetID, errUpsert)
					detail["vault_saved"] = false
					detail["vault_error"] = errUpsert.Error()
				} else {
					detail["vault_saved"] = true
				}
			} else {
				detail["vault_saved"] = false
				detail["vault_error"] = errVault.Error()
			}
		}
		oauthSessions.MergeDetail(state, detail)
		CompleteOAuthSessionWithAuth(state, targetID)
		log.Infof("codex auth-service SIWC bind succeeded (task_id=%s target=%s client_id=%s)", taskID, targetID, tokenData.ClientID)
	}()

	c.JSON(http.StatusOK, gin.H{
		"status":     "ok",
		"state":      state,
		"task_id":    taskID,
		"auth_id":    targetID,
		"stage":      "authorizing",
		"proxy_mode": proxyMode,
		"flow":       "siwc_bind",
	})
}
