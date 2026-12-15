package management

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

type codexLoginHealth struct {
	CodexStatus string `json:"codex_status"`
	SIWCStatus  string `json:"siwc_status"`
	NeedsCodex  bool   `json:"needs_relogin_codex"`
	NeedsSIWC   bool   `json:"needs_relogin_siwc"`
}

func codexMetadataString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	v, _ := meta[key].(string)
	return strings.TrimSpace(v)
}

func codexSIWCMetadataString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	sub, ok := meta["siwc"].(map[string]any)
	if !ok || sub == nil {
		return ""
	}
	v, _ := sub[key].(string)
	return strings.TrimSpace(v)
}

// EvaluateCodexLoginHealth inspects a runtime Codex credential and determines whether
// the outer Codex OAuth session and/or nested SIWC session has dropped login and requires re-authentication.
// Normal token expiration without a failed/rejected refresh returns false so cheap refresh_token renewal runs first.
func EvaluateCodexLoginHealth(auth *coreauth.Auth, profile *codex.AuthServiceAccountProfile, now time.Time) codexLoginHealth {
	if auth == nil {
		return codexLoginHealth{CodexStatus: "missing", SIWCStatus: "missing"}
	}
	if auth.Disabled || auth.Status == coreauth.StatusDisabled {
		return codexLoginHealth{CodexStatus: "disabled", SIWCStatus: string(auth.CodexSIWCStatus(now))}
	}
	if now.IsZero() {
		now = time.Now()
	}

	outerAccess := codexMetadataString(auth.Metadata, "access_token")
	outerRefresh := codexMetadataString(auth.Metadata, "refresh_token")
	siwcRefresh := codexSIWCMetadataString(auth.Metadata, "refresh_token")

	outerRefreshRejected := outerRefresh != "" && auth.RejectedRefreshToken != "" && auth.RejectedRefreshToken == outerRefresh
	siwcRefreshRejected := siwcRefresh != "" && auth.RejectedSIWCRefreshToken != "" && auth.RejectedSIWCRefreshToken == siwcRefresh
	outerAccessRejected := outerAccess != "" && auth.RejectedAccessToken != "" && auth.RejectedAccessToken == outerAccess

	outerExpired := false
	if exp, okExp := auth.OuterExpirationTime(); okExp && !exp.IsZero() && !exp.After(now) {
		outerExpired = true
	}

	siwcOnly := outerAccess == "" && outerRefresh == "" && (coreauth.HasCodexSIWCCredentials(auth) || (profile != nil && !profile.MaintainCodex && profile.MaintainSIWC))

	// Determine whether outer Codex login is dropped.
	codexDropped := false
	if !siwcOnly {
		if outerRefreshRejected {
			codexDropped = true
		} else if outerRefresh == "" && (outerAccess == "" || outerExpired || outerAccessRejected) {
			codexDropped = true
		} else if auth.RequiresSignIn {
			// If SIWC refresh was rejected while outer token is still healthy/unexpired, don't force outer relogin.
			siwcOnlyFailure := siwcRefreshRejected && !outerRefreshRejected && !outerAccessRejected && outerAccess != "" && !outerExpired
			if !siwcOnlyFailure {
				codexDropped = true
			}
		}
	}

	siwcStatus := auth.CodexSIWCStatus(now)
	siwcDropped := false
	if (profile != nil && profile.MaintainSIWC) || siwcOnly {
		switch siwcStatus {
		case coreauth.SIWCStatusOff:
			// User opted to maintain SIWC, but SIWC is not bound or disabled.
			if profile != nil && profile.MaintainSIWC {
				siwcDropped = true
			}
		case coreauth.SIWCStatusInvalid:
			// Trigger re-login only when refresh has failed/rejected or refresh token is absent.
			if siwcRefreshRejected || siwcRefresh == "" || auth.RequiresSignIn || auth.RefreshError != nil || auth.Status == coreauth.StatusError {
				siwcDropped = true
			}
		}
	}

	codexStatus := "healthy"
	if siwcOnly {
		codexStatus = "siwc_only"
	} else if codexDropped {
		codexStatus = "dropped"
	}

	needsCodex := codexDropped && (profile == nil || profile.MaintainCodex)
	needsSIWC := siwcDropped && (profile != nil && profile.MaintainSIWC)

	return codexLoginHealth{
		CodexStatus: codexStatus,
		SIWCStatus:  string(siwcStatus),
		NeedsCodex:  needsCodex,
		NeedsSIWC:   needsSIWC,
	}
}

func isTerminalAutoReloginErrorCode(code string) bool {
	switch strings.TrimSpace(code) {
	case "password_rejected",
		"mfa_secret_required",
		"mfa_failed",
		"interaction_required",
		"unsupported_auth_state",
		"workspace_not_found":
		return true
	default:
		return false
	}
}

func autoReloginBackoff(consecutiveFails int, retryAfterSeconds int) time.Duration {
	if retryAfterSeconds > 0 {
		return time.Duration(retryAfterSeconds) * time.Second
	}
	schedule := []time.Duration{
		1 * time.Minute,
		5 * time.Minute,
		15 * time.Minute,
		30 * time.Minute,
		60 * time.Minute,
	}
	idx := consecutiveFails - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(schedule) {
		idx = len(schedule) - 1
	}
	return schedule[idx]
}

type codexAuthServiceMaintainer struct {
	handler *Handler

	mu                sync.Mutex
	vaultDir          string
	vault             *codex.AuthServiceAccountVault
	inFlight          map[string]bool
	globalPausedUntil time.Time
	stopCh            chan struct{}
	doneCh            chan struct{}
	running           bool
	nowFunc           func() time.Time
}

func newCodexAuthServiceMaintainer(h *Handler) *codexAuthServiceMaintainer {
	return &codexAuthServiceMaintainer{
		handler:  h,
		inFlight: make(map[string]bool),
		nowFunc:  time.Now,
	}
}

func (h *Handler) ensureAuthServiceMaintainer() *codexAuthServiceMaintainer {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.authServiceMaintainer == nil {
		h.authServiceMaintainer = newCodexAuthServiceMaintainer(h)
	}
	return h.authServiceMaintainer
}

func (m *codexAuthServiceMaintainer) now() time.Time {
	if m != nil && m.nowFunc != nil {
		return m.nowFunc()
	}
	return time.Now()
}

func (m *codexAuthServiceMaintainer) getVault(cfg *config.Config) (*codex.AuthServiceAccountVault, error) {
	if cfg == nil {
		return nil, errors.New("configuration unavailable")
	}
	dir, errResolve := util.ResolveAuthDir(cfg.AuthDir)
	if errResolve != nil {
		return nil, errResolve
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("auth directory is not configured")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.vault == nil || m.vaultDir != dir {
		m.vault = codex.NewAuthServiceAccountVault(dir)
		m.vaultDir = dir
	}
	return m.vault, nil
}

func (m *codexAuthServiceMaintainer) isInFlight(authID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inFlight[authID]
}

func (m *codexAuthServiceMaintainer) tryMarkInFlight(authID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inFlight[authID] {
		return false
	}
	m.inFlight[authID] = true
	return true
}

func (m *codexAuthServiceMaintainer) clearInFlight(authID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.inFlight, authID)
}

// StartCodexAuthServiceMaintainer launches the background login-state maintenance loop.
func (h *Handler) StartCodexAuthServiceMaintainer(ctx context.Context) {
	if h == nil {
		return
	}
	m := h.ensureAuthServiceMaintainer()
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	m.stopCh = stopCh
	m.doneCh = doneCh
	m.running = true
	m.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	go m.loop(ctx, stopCh, doneCh)
}

// StopCodexAuthServiceMaintainer stops the background login-state maintenance loop.
func (h *Handler) StopCodexAuthServiceMaintainer() {
	if h == nil {
		return
	}
	h.mu.Lock()
	m := h.authServiceMaintainer
	h.mu.Unlock()
	if m == nil {
		return
	}
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	stopCh := m.stopCh
	doneCh := m.doneCh
	m.running = false
	m.mu.Unlock()

	close(stopCh)
	<-doneCh
}

func (m *codexAuthServiceMaintainer) loop(ctx context.Context, stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)

	// Short initial delay to let auth store finish loading on startup.
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-stopCh:
			return
		case <-timer.C:
			cfg := m.handler.configSnapshot()
			interval := 60 * time.Second
			if cfg != nil {
				interval = cfg.Codex.AuthService.EffectiveAutoReloginInterval()
				if !cfg.Home.Enabled && cfg.Codex.AuthService.AutoReloginEnabled {
					m.runSweep(ctx, false)
				}
			}
			timer.Reset(interval)
		}
	}
}

func (m *codexAuthServiceMaintainer) runSweep(ctx context.Context, ignoreBackoff bool) int {
	cfg := m.handler.configSnapshot()
	if cfg == nil || cfg.Home.Enabled {
		return 0
	}
	authSvcCfg := cfg.Codex.AuthService
	baseURL := authSvcCfg.EffectiveBaseURL()
	if baseURL == "" {
		return 0
	}
	token, errTok := authSvcCfg.ResolveServiceToken()
	if errTok != nil || strings.TrimSpace(token) == "" {
		return 0
	}
	now := m.now().UTC()
	m.mu.Lock()
	pausedUntil := m.globalPausedUntil
	m.mu.Unlock()
	if !ignoreBackoff && !pausedUntil.IsZero() && now.Before(pausedUntil) {
		return 0
	}

	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		return 0
	}
	profiles, errList := vault.List()
	if errList != nil || len(profiles) == 0 {
		return 0
	}

	h := m.handler
	h.mu.Lock()
	manager := h.authManager
	h.mu.Unlock()
	if manager == nil {
		return 0
	}

	var due []string
	for _, p := range profiles {
		if p == nil || !p.Enabled || p.StoppedReason != "" {
			continue
		}
		if !ignoreBackoff && !p.NextRetryAfter.IsZero() && now.Before(p.NextRetryAfter) {
			continue
		}
		auth, ok := manager.GetByID(p.AuthID)
		if !ok || auth == nil {
			continue
		}
		health := EvaluateCodexLoginHealth(auth, p, now)
		if health.NeedsCodex || health.NeedsSIWC {
			due = append(due, p.AuthID)
		}
	}
	if len(due) == 0 {
		return 0
	}

	maxConc := authSvcCfg.EffectiveAutoReloginMaxConcurrency()
	sem := make(chan struct{}, maxConc)
	var wg sync.WaitGroup
	started := 0

	for _, authID := range due {
		if !m.tryMarkInFlight(authID) {
			continue
		}
		started++
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			defer m.clearInFlight(id)
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			_ = m.executeRelogin(ctx, id, "auto")
		}(authID)
	}
	wg.Wait()
	return started
}

// executeRelogin performs re-authentication for a single managed profile.
// mode may be "auto" (only dropped partitions), "codex", "siwc", or "both".
// Callers must hold the inFlight mark for authID.
func (m *codexAuthServiceMaintainer) executeRelogin(ctx context.Context, authID, mode string) error {
	h := m.handler
	cfg := h.configSnapshot()
	if cfg == nil {
		return errors.New("configuration unavailable")
	}
	authSvcCfg := cfg.Codex.AuthService
	baseURL := authSvcCfg.EffectiveBaseURL()
	if baseURL == "" {
		return errors.New("codex auth-service base_url is not configured")
	}
	serviceToken, errTok := authSvcCfg.ResolveServiceToken()
	if errTok != nil || strings.TrimSpace(serviceToken) == "" {
		return errors.New("codex auth-service service_token is not configured")
	}

	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		return errVault
	}

	h.mu.Lock()
	manager := h.authManager
	h.mu.Unlock()
	if manager == nil {
		return errors.New("auth manager unavailable")
	}
	auth, okAuth := h.lookupAuthFile(authID, "")
	if !okAuth || auth == nil {
		return errors.New("target codex credential not found in runtime")
	}
	targetAuthID := strings.TrimSpace(auth.ID)
	if targetAuthID == "" {
		targetAuthID = authID
	}
	authEmailVal, authAccountID := authIdentityEmailAndAccountID(auth)
	profile, secrets, errGet := vault.FindMatch(targetAuthID, authEmailVal, authAccountID, true)
	if errGet != nil {
		return errGet
	}
	if profile == nil || secrets == nil || secrets.Password == "" {
		return errors.New("managed account profile not found or missing password")
	}
	vaultKey := profile.AuthID

	now := m.now().UTC()
	health := EvaluateCodexLoginHealth(auth, profile, now)

	doCodex := false
	doSIWC := false
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "auto":
		doCodex = health.NeedsCodex
		doSIWC = health.NeedsSIWC
	case "codex":
		doCodex = true
	case "siwc":
		doSIWC = true
	case "both":
		doCodex = true
		doSIWC = true
	default:
		return fmt.Errorf("invalid relogin mode %q", mode)
	}

	_ = vault.UpdateStatus(vaultKey, func(p *codex.AuthServiceAccountProfile) {
		p.LastCheckAt = now
	})
	if !doCodex && !doSIWC {
		return nil
	}

	runner, errRunner := newCodexAuthServiceRunner(baseURL, serviceToken)
	if errRunner != nil {
		return errRunner
	}

	// Proxy resolution: profile explicit proxy -> credential proxy -> global proxy -> direct (null).
	sessionProxyURL := strings.TrimSpace(profile.ProxyURL)
	credProxyURL := strings.TrimSpace(auth.ProxyURL)
	if credProxyURL == "" {
		credProxyURL = codexMetadataString(auth.Metadata, "proxy_url")
	}
	effectiveProxyURL := ""
	proxyMode := "direct"
	if sessionProxyURL != "" {
		effectiveProxyURL = sessionProxyURL
		proxyMode = "session_proxy"
	} else if credProxyURL != "" {
		effectiveProxyURL = credProxyURL
		proxyMode = "credential_proxy"
	} else if globalProxy := strings.TrimSpace(cfg.ProxyURL); globalProxy != "" {
		effectiveProxyURL = globalProxy
		proxyMode = "global_proxy"
	}

	oauthCfg := h.oauthConfigWithProxy(effectiveProxyURL)
	expectedAccountID := strings.TrimSpace(authAccountID)
	if expectedAccountID == "" && profile.AuthID == targetAuthID {
		expectedAccountID = strings.TrimSpace(profile.AccountID)
	}
	workspacePolicy := strings.TrimSpace(profile.WorkspacePolicy)
	if workspacePolicy == "" {
		workspacePolicy = authSvcCfg.EffectiveWorkspacePolicy()
	}

	var completedTargets []string
	var lastErr error

	if doCodex {
		errCodex := m.reloginCodexPartition(ctx, runner, oauthCfg, auth, profile, secrets, expectedAccountID, workspacePolicy, sessionProxyURL, effectiveProxyURL)
		if errCodex != nil {
			lastErr = errCodex
		} else {
			completedTargets = append(completedTargets, "codex")
			// Re-fetch updated auth & account_id before SIWC step.
			if refreshedAuth, okRef := manager.GetByID(targetAuthID); okRef && refreshedAuth != nil {
				auth = refreshedAuth
				if _, acctID := authIdentityEmailAndAccountID(refreshedAuth); strings.TrimSpace(acctID) != "" {
					expectedAccountID = strings.TrimSpace(acctID)
				}
			}
		}
	}

	if lastErr == nil && doSIWC {
		siwcTaskID := strings.ToLower(uuid.NewString())
		_, _, errSIWC := h.executeCodexAuthServiceSIWCBind(
			ctx,
			runner,
			oauthCfg,
			targetAuthID,
			expectedAccountID,
			profile.Email,
			secrets.Password,
			secrets.MFASecret,
			profile.AgentName,
			effectiveProxyURL,
			siwcTaskID,
			nil,
		)
		if errSIWC != nil {
			lastErr = errSIWC
		} else {
			completedTargets = append(completedTargets, "siwc")
		}
	}

	finishedAt := m.now().UTC()
	if lastErr != nil {
		msg, detail := formatCodexAuthServiceError(lastErr, proxyMode, effectiveProxyURL)
		errCode, _ := detail["error_code"].(string)
		retryAfter, _ := detail["retry_after"].(int)
		if errCode == "auth_material_unavailable" {
			m.mu.Lock()
			m.globalPausedUntil = finishedAt.Add(30 * time.Minute)
			m.mu.Unlock()
		}
		_ = vault.UpdateStatus(vaultKey, func(p *codex.AuthServiceAccountProfile) {
			p.LastCheckAt = finishedAt
			p.LastError = msg
			p.LastErrorCode = errCode
			p.ConsecutiveFails++
			if isTerminalAutoReloginErrorCode(errCode) {
				p.StoppedReason = errCode
				p.NextRetryAfter = time.Time{}
			} else {
				p.NextRetryAfter = finishedAt.Add(autoReloginBackoff(p.ConsecutiveFails, retryAfter))
			}
		})
		log.Warnf("codex auth-service auto-relogin failed (auth_id=%s mode=%s code=%s): %s", targetAuthID, mode, errCode, msg)
		return lastErr
	}

	targetSummary := strings.Join(completedTargets, "+")
	if vaultKey != targetAuthID {
		pwd := secrets.Password
		acct := expectedAccountID
		pol := workspacePolicy
		ag := profile.AgentName
		px := profile.ProxyURL
		maintainCodex := profile.MaintainCodex
		maintainSIWC := profile.MaintainSIWC || doSIWC
		enabled := profile.Enabled
		upsertIn := codex.AuthServiceAccountUpsert{
			AuthID:          targetAuthID,
			Email:           firstNonEmpty(strings.TrimSpace(authEmailVal), profile.Email),
			Password:        &pwd,
			AccountID:       &acct,
			WorkspacePolicy: &pol,
			AgentName:       &ag,
			ProxyURL:        &px,
			MaintainCodex:   &maintainCodex,
			MaintainSIWC:    &maintainSIWC,
			Enabled:         &enabled,
			ResetFailure:    true,
		}
		if secrets.MFASecret != "" {
			mfa := secrets.MFASecret
			upsertIn.MFASecret = &mfa
		}
		if _, errBind := vault.Upsert(upsertIn); errBind == nil {
			vaultKey = targetAuthID
		}
	}
	_ = vault.UpdateStatus(vaultKey, func(p *codex.AuthServiceAccountProfile) {
		p.LastCheckAt = finishedAt
		p.LastReloginAt = finishedAt
		p.LastReloginTarget = targetSummary
		p.AccountID = expectedAccountID
		p.LastError = ""
		p.LastErrorCode = ""
		p.ConsecutiveFails = 0
		p.NextRetryAfter = time.Time{}
		p.StoppedReason = ""
	})
	log.Infof("codex auth-service auto-relogin succeeded (auth_id=%s targets=%s)", targetAuthID, targetSummary)
	return nil
}

func (m *codexAuthServiceMaintainer) reloginCodexPartition(
	ctx context.Context,
	runner codexAuthServiceRunner,
	oauthCfg *config.Config,
	targetAuth *coreauth.Auth,
	profile *codex.AuthServiceAccountProfile,
	secrets *codex.AuthServiceAccountSecrets,
	expectedAccountID, workspacePolicy, sessionProxyURL, effectiveProxyURL string,
) error {
	h := m.handler
	exchangeSession, errSession := codex.NewAuthServiceExchangeSession(m.now())
	if errSession != nil {
		return errSession
	}
	openaiAuth := newCodexOAuthService(oauthCfg)
	authURL, errURL := openaiAuth.GenerateAuthURL(exchangeSession.State, exchangeSession.PKCE)
	if errURL != nil {
		return errURL
	}
	taskID := strings.ToLower(uuid.NewString())
	authReq := codex.AuthServiceRequest{
		TaskID:            taskID,
		Email:             profile.Email,
		Password:          secrets.Password,
		MFASecret:         secrets.MFASecret,
		AuthURL:           authURL,
		ProxyURL:          effectiveProxyURL,
		WorkspacePolicy:   workspacePolicy,
		ExpectedAccountID: expectedAccountID,
		ExpiresAt:         exchangeSession.ExpiresAt,
	}

	callbackRes, errAuth := runner.Authenticate(ctx, authReq, exchangeSession.State, codex.AuthServiceOptions{})
	if errAuth != nil {
		return errAuth
	}

	bundle, errExchange := exchangeSession.Exchange(ctx, callbackRes.CallbackURL, func(exCtx context.Context, code string, pkce *codex.PKCECodes) (*codex.CodexAuthBundle, error) {
		return openaiAuth.ExchangeCodeForTokens(exCtx, code, pkce)
	}, m.now())
	if errExchange != nil {
		return errExchange
	}

	verifyAccountID := expectedAccountID
	if callbackRes.SelectedWorkspace != nil && strings.TrimSpace(callbackRes.SelectedWorkspace.ID) != "" {
		verifyAccountID = strings.TrimSpace(callbackRes.SelectedWorkspace.ID)
	}
	var verifyHTTPClient *http.Client
	if provider, okClient := openaiAuth.(interface{ HTTPClient() *http.Client }); okClient {
		verifyHTTPClient = provider.HTTPClient()
	}
	verifyCtx, cancelVerify := context.WithTimeout(ctx, 30*time.Second)
	verifiedIdentity, errVerify := verifyCodexAuthServiceIDToken(verifyCtx, verifyHTTPClient, bundle.TokenData.IDToken, profile.Email, verifyAccountID)
	cancelVerify()
	if errVerify != nil {
		return errVerify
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

	planType := strings.TrimSpace(bundle.TokenData.PlanType)
	if planType == "" {
		planType = codex.DefaultPlanType
	}
	tokenStorage := openaiAuth.CreateTokenStorage(bundle)
	tokenStorage.PlanType = planType

	targetPath := ""
	if targetAuth.Attributes != nil {
		targetPath = strings.TrimSpace(targetAuth.Attributes[coreauth.AttributePath])
	}
	targetFileName := firstNonEmpty(strings.TrimSpace(targetAuth.FileName), strings.TrimSpace(targetAuth.ID))
	if targetFileName == "" {
		hashAccountID := ""
		if acctID := strings.TrimSpace(tokenStorage.AccountID); acctID != "" {
			digest := sha256.Sum256([]byte(acctID))
			hashAccountID = hex.EncodeToString(digest[:])[:8]
		}
		targetFileName = codex.CredentialFileName(tokenStorage.Email, planType, hashAccountID, true)
	}

	metadata := map[string]any{
		"email":      tokenStorage.Email,
		"account_id": tokenStorage.AccountID,
		"plan_type":  planType,
	}
	attrs := map[string]string{
		"plan_type": planType,
	}
	if targetPath != "" {
		attrs[coreauth.AttributePath] = targetPath
		attrs[coreauth.AttributeSource] = targetPath
	} else {
		attrs[coreauth.AttributeSource] = targetFileName
	}

	record := &coreauth.Auth{
		ID:         targetAuth.ID,
		Provider:   "codex",
		FileName:   targetFileName,
		Storage:    tokenStorage,
		Metadata:   metadata,
		Attributes: attrs,
	}
	if sessionProxyURL != "" {
		applySessionProxyToAuthRecord(record, sessionProxyURL)
	} else if existingProxy := strings.TrimSpace(targetAuth.ProxyURL); existingProxy != "" {
		applySessionProxyToAuthRecord(record, existingProxy)
	}

	_, errSave := h.saveTokenRecord(withTargetedOAuthSave(ctx), record)
	return errSave
}

// ---- Management v8 APIs for auto-relogin account vault & maintenance ----

type codexAuthServiceAccountView struct {
	AuthID            string `json:"auth_id"`
	Email             string `json:"email"`
	AccountID         string `json:"account_id,omitempty"`
	WorkspacePolicy   string `json:"workspace_policy,omitempty"`
	AgentName         string `json:"agent_name,omitempty"`
	ProxyURL          string `json:"proxy_url,omitempty"`
	HasPassword       bool   `json:"has_password"`
	HasMFASecret      bool   `json:"has_mfa_secret"`
	MaintainCodex     bool   `json:"maintain_codex"`
	MaintainSIWC      bool   `json:"maintain_siwc"`
	Enabled           bool   `json:"enabled"`
	CodexStatus       string `json:"codex_status"`
	SIWCStatus        string `json:"siwc_status"`
	NeedsReloginCodex bool   `json:"needs_relogin_codex"`
	NeedsReloginSIWC  bool   `json:"needs_relogin_siwc"`
	InFlight          bool   `json:"in_flight"`
	LastCheckAt       string `json:"last_check_at,omitempty"`
	LastReloginAt     string `json:"last_relogin_at,omitempty"`
	LastReloginTarget string `json:"last_relogin_target,omitempty"`
	LastError         string `json:"last_error,omitempty"`
	LastErrorCode     string `json:"last_error_code,omitempty"`
	ConsecutiveFails  int    `json:"consecutive_fails,omitempty"`
	NextRetryAfter    string `json:"next_retry_after,omitempty"`
	StoppedReason     string `json:"stopped_reason,omitempty"`
}

func (m *codexAuthServiceMaintainer) buildAccountView(p *codex.AuthServiceAccountProfile, now time.Time) codexAuthServiceAccountView {
	var auth *coreauth.Auth
	if m.handler != nil && m.handler.authManager != nil {
		if found, ok := m.handler.lookupAuthFile(p.AuthID, ""); ok {
			auth = found
		}
	}
	health := EvaluateCodexLoginHealth(auth, p, now)
	inFlight := m.isInFlight(p.AuthID)
	if !inFlight && auth != nil && strings.TrimSpace(auth.ID) != "" {
		inFlight = m.isInFlight(strings.TrimSpace(auth.ID))
	}
	view := codexAuthServiceAccountView{
		AuthID:            p.AuthID,
		Email:             p.Email,
		AccountID:         p.AccountID,
		WorkspacePolicy:   p.WorkspacePolicy,
		AgentName:         p.AgentName,
		ProxyURL:          p.ProxyURL,
		HasPassword:       p.PasswordEnc != "",
		HasMFASecret:      p.MFASecretEnc != "",
		MaintainCodex:     p.MaintainCodex,
		MaintainSIWC:      p.MaintainSIWC,
		Enabled:           p.Enabled,
		CodexStatus:       health.CodexStatus,
		SIWCStatus:        health.SIWCStatus,
		NeedsReloginCodex: health.NeedsCodex,
		NeedsReloginSIWC:  health.NeedsSIWC,
		InFlight:          inFlight,
		LastReloginTarget: p.LastReloginTarget,
		LastError:         p.LastError,
		LastErrorCode:     p.LastErrorCode,
		ConsecutiveFails:  p.ConsecutiveFails,
		StoppedReason:     p.StoppedReason,
	}
	if !p.LastCheckAt.IsZero() {
		view.LastCheckAt = p.LastCheckAt.UTC().Format(time.RFC3339)
	}
	if !p.LastReloginAt.IsZero() {
		view.LastReloginAt = p.LastReloginAt.UTC().Format(time.RFC3339)
	}
	if !p.NextRetryAfter.IsZero() {
		view.NextRetryAfter = p.NextRetryAfter.UTC().Format(time.RFC3339)
	}
	return view
}

// ListCodexAuthServiceAccounts returns all managed auto-relogin profiles with live login health.
func (h *Handler) ListCodexAuthServiceAccounts(c *gin.Context) {
	cfg := h.configSnapshot()
	m := h.ensureAuthServiceMaintainer()
	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errVault.Error()})
		return
	}
	profiles, errList := vault.List()
	if errList != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errList.Error()})
		return
	}
	now := m.now().UTC()
	items := make([]codexAuthServiceAccountView, 0, len(profiles))
	for _, p := range profiles {
		items = append(items, m.buildAccountView(p, now))
	}
	m.mu.Lock()
	pausedUntil := m.globalPausedUntil
	m.mu.Unlock()
	resp := gin.H{
		"accounts":             items,
		"auto_relogin_enabled": cfg != nil && cfg.Codex.AuthService.AutoReloginEnabled,
	}
	if !pausedUntil.IsZero() && now.Before(pausedUntil) {
		resp["global_paused_until"] = pausedUntil.UTC().Format(time.RFC3339)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, resp)
}

type codexAuthServiceAccountUpsertRequest struct {
	AuthID          string  `json:"auth_id"`
	Name            string  `json:"name"`
	Email           string  `json:"email"`
	Password        *string `json:"password"`
	MFASecret       *string `json:"mfa_secret"`
	AccountID       *string `json:"account_id"`
	WorkspacePolicy *string `json:"workspace_policy"`
	AgentName       *string `json:"agent_name"`
	ProxyURL        *string `json:"proxy_url"`
	MaintainCodex   *bool   `json:"maintain_codex"`
	MaintainSIWC    *bool   `json:"maintain_siwc"`
	Enabled         *bool   `json:"enabled"`
	ResetFailure    bool    `json:"reset_failure"`
}

// UpsertCodexAuthServiceAccount creates or updates an encrypted auto-relogin account profile.
func (h *Handler) UpsertCodexAuthServiceAccount(c *gin.Context) {
	rawBody, errRead := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req codexAuthServiceAccountUpsertRequest
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
		return
	}
	authID := firstNonEmpty(strings.TrimSpace(req.AuthID), strings.TrimSpace(req.Name))
	if authID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "auth_id is required"})
		return
	}

	if req.ProxyURL != nil && strings.TrimSpace(*req.ProxyURL) != "" {
		validated, errProxy := validateOAuthSessionProxyURL(*req.ProxyURL)
		if errProxy != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proxy_url"})
			return
		}
		req.ProxyURL = &validated
	}

	cfg := h.configSnapshot()
	m := h.ensureAuthServiceMaintainer()
	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errVault.Error()})
		return
	}

	email := strings.TrimSpace(req.Email)
	var acctPtr *string = req.AccountID
	if h.authManager != nil {
		if existingAuth, ok := h.lookupAuthFile(authID, ""); ok && existingAuth != nil {
			if strings.TrimSpace(existingAuth.ID) != "" {
				authID = strings.TrimSpace(existingAuth.ID)
			}
			authEmail, authAcct := authIdentityEmailAndAccountID(existingAuth)
			if email == "" && strings.TrimSpace(authEmail) != "" {
				email = strings.TrimSpace(authEmail)
			}
			if acctPtr == nil && strings.TrimSpace(authAcct) != "" {
				acctCopy := strings.TrimSpace(authAcct)
				acctPtr = &acctCopy
			}
		}
	}

	profile, errUpsert := vault.Upsert(codex.AuthServiceAccountUpsert{
		AuthID:          authID,
		Email:           email,
		Password:        req.Password,
		MFASecret:       req.MFASecret,
		AccountID:       acctPtr,
		WorkspacePolicy: req.WorkspacePolicy,
		AgentName:       req.AgentName,
		ProxyURL:        req.ProxyURL,
		MaintainCodex:   req.MaintainCodex,
		MaintainSIWC:    req.MaintainSIWC,
		Enabled:         req.Enabled,
		ResetFailure:    req.ResetFailure,
	})
	if errUpsert != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errUpsert.Error()})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, m.buildAccountView(profile, m.now().UTC()))
}

// DeleteCodexAuthServiceAccount removes a managed profile from the encrypted vault.
func (h *Handler) DeleteCodexAuthServiceAccount(c *gin.Context) {
	authID := firstNonEmpty(strings.TrimSpace(c.Query("auth_id")), strings.TrimSpace(c.Query("name")))
	if authID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "auth_id is required"})
		return
	}
	cfg := h.configSnapshot()
	m := h.ensureAuthServiceMaintainer()
	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errVault.Error()})
		return
	}
	deleted, errDel := vault.Delete(authID)
	if errDel != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errDel.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "deleted": deleted})
}

// TriggerCodexAuthServiceRelogin manually triggers re-login for a specific managed account
// (mode: "auto"|"codex"|"siwc"|"both") or runs an immediate sweep for all due accounts when auth_id is empty.
func (h *Handler) TriggerCodexAuthServiceRelogin(c *gin.Context) {
	var req struct {
		AuthID string `json:"auth_id"`
		Name   string `json:"name"`
		Mode   string `json:"mode"`
	}
	if c.Request != nil && c.Request.Body != nil {
		rawBody, errRead := io.ReadAll(io.LimitReader(c.Request.Body, 16*1024))
		if errRead != nil {
			c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
			return
		}
		if len(strings.TrimSpace(string(rawBody))) > 0 {
			if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
				return
			}
		}
	}

	cfg := h.configSnapshot()
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "configuration unavailable"})
		return
	}
	if cfg.Codex.AuthService.EffectiveBaseURL() == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service base_url is not configured"})
		return
	}
	if token, errTok := cfg.Codex.AuthService.ResolveServiceToken(); errTok != nil || strings.TrimSpace(token) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codex auth-service service_token is not configured"})
		return
	}

	m := h.ensureAuthServiceMaintainer()
	authID := firstNonEmpty(strings.TrimSpace(req.AuthID), strings.TrimSpace(req.Name))
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "auto"
	}

	if authID == "" {
		go m.runSweep(context.Background(), true)
		c.JSON(http.StatusOK, gin.H{"status": "ok", "triggered": "sweep"})
		return
	}

	resolvedAuthID := authID
	var authEmailVal, authAccountID string
	if existingAuth, ok := h.lookupAuthFile(authID, ""); ok && existingAuth != nil {
		if strings.TrimSpace(existingAuth.ID) != "" {
			resolvedAuthID = strings.TrimSpace(existingAuth.ID)
		}
		authEmailVal, authAccountID = authIdentityEmailAndAccountID(existingAuth)
	}
	vault, errVault := m.getVault(cfg)
	if errVault != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errVault.Error()})
		return
	}
	profile, secrets, errFind := vault.FindMatch(resolvedAuthID, authEmailVal, authAccountID, true)
	if errFind != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": errFind.Error()})
		return
	}
	if profile == nil || secrets == nil || secrets.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "managed account profile not found or missing password"})
		return
	}

	if !m.tryMarkInFlight(resolvedAuthID) {
		c.JSON(http.StatusConflict, gin.H{"error": "relogin is already in progress for this account"})
		return
	}
	go func() {
		defer m.clearInFlight(resolvedAuthID)
		_ = m.executeRelogin(context.Background(), resolvedAuthID, mode)
	}()
	c.JSON(http.StatusOK, gin.H{"status": "ok", "triggered": resolvedAuthID, "mode": mode})
}
