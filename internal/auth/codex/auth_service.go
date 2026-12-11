package codex

import (
	"bufio"
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

const (
	// AuthServiceProtocolVersion is the supported codex-auth-service Callback v2 protocol version.
	AuthServiceProtocolVersion = 2
	// OpenAIAuthIssuer is the expected OpenAI OIDC issuer for callback and ID token verification.
	OpenAIAuthIssuer = "https://auth.openai.com"

	authServiceDefaultSessionTTL = 10 * time.Minute
	authServiceDefaultIdleTimout = 60 * time.Second
	authServiceMaxLineBytes      = 64 * 1024
	authServiceMaxStreamBytes    = 1024 * 1024
	authServiceMaxURLLength      = 16384
	authServiceMaxProxyLength    = 4096
	authServiceMaxEmailLength    = 320
	authServiceMaxPasswordLength = 4096
	authServiceClockSkew         = 5 * time.Second
)

var (
	authServiceMFARegex         = regexp.MustCompile(`^[A-Za-z2-7]{16,128}$`)
	authServiceAccountIDRegex   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	authServiceUUIDRegex        = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	authServiceCodeBadChar      = regexp.MustCompile(`[\s\x00-\x1f]`)
	authServiceSIWCClientIDRe   = regexp.MustCompile(`^oaiapp_[A-Za-z0-9_-]{8,128}$`)
	authServiceAgentNameBadChar = regexp.MustCompile(`[\x00-\x1f\x7f\x{200b}-\x{200f}\x{202a}-\x{202e}\x{2060}-\x{206f}\x{feff}]`)
)

// AuthServiceProxyChain represents a two-hop proxy configuration (HTTP/HTTPS entry -> SOCKS5 exit).
type AuthServiceProxyChain struct {
	Entry string `json:"entry"`
	Exit  string `json:"exit"`
}

// AuthServiceWorkspace describes the workspace selected by codex-auth-service.
type AuthServiceWorkspace struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// AuthServiceError represents a structured error returned by codex-auth-service or protocol verification.
type AuthServiceError struct {
	Code       string
	Stage      string
	StatusCode int
	Retryable  bool
	RetryAfter int
	Message    string
}

func (e *AuthServiceError) Error() string {
	if e == nil {
		return ""
	}
	var parts []string
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	if e.Stage != "" {
		parts = append(parts, "stage="+e.Stage)
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	if len(parts) == 0 {
		return "codex auth service error"
	}
	return "codex auth service: " + strings.Join(parts, ": ")
}

// AuthServiceHealth reports healthz and readyz status of a codex-auth-service instance.
type AuthServiceHealth struct {
	OK     bool   `json:"ok"`
	Ready  bool   `json:"ready"`
	Engine string `json:"engine,omitempty"`
	Error  string `json:"error,omitempty"`
}

// AuthServiceRequest defines inputs for POST /v2/authenticate and POST /v2/siwc.
type AuthServiceRequest struct {
	TaskID            string
	Email             string
	Password          string
	MFASecret         string
	AuthURL           string
	ProxyURL          string
	ProxyChain        *AuthServiceProxyChain
	WorkspacePolicy   string
	ExpectedAccountID string
	AgentName         string
	ExpiresAt         time.Time
}

// AuthServiceOptions configures optional stream handling behavior.
type AuthServiceOptions struct {
	OnProgress  func(stage string)
	IdleTimeout time.Duration
	Now         func() time.Time
}

// AuthServiceCallbackResult holds the validated callback URL and optional workspace selection metadata.
type AuthServiceCallbackResult struct {
	TaskID            string                `json:"task_id"`
	CallbackURL       string                `json:"callback_url"`
	Code              string                `json:"-"`
	ClientID          string                `json:"client_id,omitempty"`
	SelectedWorkspace *AuthServiceWorkspace `json:"selected_workspace,omitempty"`
	SelectionReason   string                `json:"selection_reason,omitempty"`
	CandidateCount    int                   `json:"candidate_count,omitempty"`
}

// VerifiedCodexIdentity holds verified claims extracted from an OpenAI ID token.
type VerifiedCodexIdentity struct {
	Subject   string
	Email     string
	AccountID string
	PlanType  string
}

// AuthServiceClient communicates with an external codex-auth-service (Callback v2) instance.
type AuthServiceClient struct {
	baseURL      string
	serviceToken string
	httpClient   *http.Client
	oidcIssuer   string
}

// NewAuthServiceClient creates a validated client targeting codex-auth-service.
// It intentionally disables upstream HTTP proxies on the transport connecting to codex-auth-service.
func NewAuthServiceClient(baseURL, serviceToken string) (*AuthServiceClient, error) {
	normalized, errURL := ValidateAuthServiceBaseURL(baseURL)
	if errURL != nil {
		return nil, errURL
	}
	token := strings.TrimSpace(serviceToken)
	if token == "" {
		return nil, &AuthServiceError{Code: "configuration_invalid", Message: "service token is required"}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &AuthServiceClient{
		baseURL:      normalized,
		serviceToken: token,
		httpClient:   client,
		oidcIssuer:   OpenAIAuthIssuer,
	}, nil
}

// NewAuthServiceHealthClient creates a client that only calls unauthenticated /healthz and /readyz endpoints.
func NewAuthServiceHealthClient(baseURL string) (*AuthServiceClient, error) {
	normalized, errURL := ValidateAuthServiceBaseURL(baseURL)
	if errURL != nil {
		return nil, errURL
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &AuthServiceClient{
		baseURL: normalized,
		httpClient: &http.Client{
			Transport: transport,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		oidcIssuer: OpenAIAuthIssuer,
	}, nil
}

// ValidateAuthServiceBaseURL validates and normalizes the codex-auth-service base URL.
// Only https:// or loopback http:// (127.0.0.1, ::1, localhost) URLs are allowed.
func ValidateAuthServiceBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || len(trimmed) > authServiceMaxProxyLength || strings.ContainsAny(trimmed, "\r\n\\") {
		return "", &AuthServiceError{Code: "configuration_invalid", Message: "base URL is required"}
	}
	u, errParse := url.Parse(trimmed)
	if errParse != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", &AuthServiceError{Code: "configuration_invalid", Message: "invalid base URL"}
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	switch scheme {
	case "https":
		// Allowed for remote or local HTTPS endpoints.
	case "http":
		if host != "127.0.0.1" && host != "::1" && host != "localhost" {
			return "", &AuthServiceError{Code: "configuration_invalid", Message: "non-loopback HTTP base URL is not allowed; use HTTPS"}
		}
	default:
		return "", &AuthServiceError{Code: "configuration_invalid", Message: "base URL must use https or loopback http"}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// GenerateAuthServiceState generates a 43-char Base64URL random state compatible with codex-auth-service (32-256 chars).
func GenerateAuthServiceState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate codex oauth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// NormalizeAuthServiceMFASecret cleans and validates an optional Base32 TOTP secret.
// Empty input returns nil so it encodes as JSON null.
func NormalizeAuthServiceMFASecret(raw string) (*string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil, nil
	}
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.ReplaceAll(cleaned, "\t", "")
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	cleaned = strings.TrimRight(cleaned, "=")
	cleaned = strings.ToUpper(cleaned)
	if !authServiceMFARegex.MatchString(cleaned) {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "mfa_secret must be 16-128 Base32 characters (A-Z, 2-7)"}
	}
	return &cleaned, nil
}

// NormalizeAuthServiceWorkspacePolicy validates and defaults workspace_policy.
func NormalizeAuthServiceWorkspacePolicy(raw string) (string, error) {
	policy := strings.TrimSpace(raw)
	if policy == "" {
		return "auto", nil
	}
	switch policy {
	case "auto", "prefer_organization", "prefer_personal":
		return policy, nil
	default:
		return "", &AuthServiceError{Code: "invalid_request", Message: "workspace_policy must be auto, prefer_organization, or prefer_personal"}
	}
}

// ValidateAuthServiceExpectedAccountID validates an optional expected_account_id.
func ValidateAuthServiceExpectedAccountID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if !authServiceAccountIDRegex.MatchString(trimmed) {
		return "", &AuthServiceError{Code: "invalid_request", Message: "expected_account_id must be 1-256 characters of letters, digits, _, or -"}
	}
	return trimmed, nil
}

// ValidateAuthServiceAgentName validates an optional SIWC dynamic agent_name override.
func ValidateAuthServiceAgentName(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if authServiceAgentNameBadChar.MatchString(raw) {
		return "", &AuthServiceError{Code: "invalid_request", Message: "agent_name contains forbidden control or invisible characters"}
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len([]rune(trimmed)) > 128 {
		return "", &AuthServiceError{Code: "invalid_request", Message: "agent_name must be at most 128 characters"}
	}
	return trimmed, nil
}

func validateAuthServiceProxyURL(raw string, allowedSchemes map[string]bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > authServiceMaxProxyLength || strings.ContainsAny(trimmed, "\r\n\\") {
		return "", &AuthServiceError{Code: "invalid_request", Message: "invalid proxy URL"}
	}
	u, errParse := url.Parse(trimmed)
	if errParse != nil || u.Hostname() == "" || u.Fragment != "" || u.RawQuery != "" || (u.Path != "" && u.Path != "/") {
		return "", &AuthServiceError{Code: "invalid_request", Message: "invalid proxy URL"}
	}
	scheme := strings.ToLower(u.Scheme)
	if !allowedSchemes[scheme] {
		return "", &AuthServiceError{Code: "invalid_request", Message: "unsupported proxy scheme"}
	}
	if scheme == "socks5" {
		u.Scheme = "socks5h"
		scheme = "socks5h"
	}
	if scheme == "socks5h" && u.User != nil {
		if len(u.User.Username()) > 255 {
			return "", &AuthServiceError{Code: "invalid_request", Message: "proxy username exceeds 255 bytes"}
		}
		if pwd, hasPwd := u.User.Password(); hasPwd && len(pwd) > 255 {
			return "", &AuthServiceError{Code: "invalid_request", Message: "proxy password exceeds 255 bytes"}
		}
	}
	return u.String(), nil
}

// ResolveAuthServiceProxy resolves the wire proxy value (string, *AuthServiceProxyChain, or nil for JSON null).
func ResolveAuthServiceProxy(proxyURL string, chain *AuthServiceProxyChain) (any, error) {
	if chain != nil {
		entry, errEntry := validateAuthServiceProxyURL(chain.Entry, map[string]bool{"http": true, "https": true})
		if errEntry != nil {
			return nil, errEntry
		}
		exit, errExit := validateAuthServiceProxyURL(chain.Exit, map[string]bool{"socks5": true, "socks5h": true})
		if errExit != nil {
			return nil, errExit
		}
		return &AuthServiceProxyChain{Entry: entry, Exit: exit}, nil
	}
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return nil, nil
	}
	validated, errVal := validateAuthServiceProxyURL(trimmed, map[string]bool{"http": true, "https": true, "socks5": true, "socks5h": true})
	if errVal != nil {
		return nil, errVal
	}
	return validated, nil
}

// ValidateAuthServiceCallbackURL strictly validates a Callback v2 callback_url against expectedState.
func ValidateAuthServiceCallbackURL(rawURL, expectedState string) (string, error) {
	code, _, err := validateAuthServiceCallback(rawURL, expectedState, RedirectURI, false)
	return code, err
}

// ValidateAuthServiceSIWCCallbackURL strictly validates a Callback v2 SIWC callback_url,
// returning both the authorization code and the issued dynamic client_id (oaiapp_*).
func ValidateAuthServiceSIWCCallbackURL(rawURL, expectedState, expectedRedirectURI string) (string, string, error) {
	if strings.TrimSpace(expectedRedirectURI) == "" {
		expectedRedirectURI = SIWCRedirectURI
	}
	return validateAuthServiceCallback(rawURL, expectedState, expectedRedirectURI, true)
}

func validateAuthServiceCallback(rawURL, expectedState, expectedRedirectURI string, requireClientID bool) (string, string, error) {
	if len(rawURL) == 0 || len(rawURL) > authServiceMaxURLLength || strings.ContainsAny(rawURL, "\\\r\n\t") {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: "malformed callback URL"}
	}
	u, errParse := url.Parse(rawURL)
	if errParse != nil || u.User != nil || u.Fragment != "" {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: "malformed callback URL"}
	}
	base, errBase := url.Parse(expectedRedirectURI)
	if errBase != nil || base.Host == "" {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: "invalid expected redirect URI"}
	}
	if !strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) || u.Path != base.Path {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: "callback origin or path mismatch"}
	}

	params, errQuery := parseUniqueQueryParams(u.RawQuery)
	if errQuery != nil {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: errQuery.Error()}
	}

	gotState, hasState := params["state"]
	if !hasState || gotState == "" || subtle.ConstantTimeCompare([]byte(gotState), []byte(expectedState)) != 1 {
		return "", "", &AuthServiceError{Code: "state_mismatch", Message: "callback state mismatch"}
	}
	if iss, hasIss := params["iss"]; hasIss && iss != OpenAIAuthIssuer {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: "unexpected callback issuer"}
	}
	if _, hasErr := params["error"]; hasErr {
		return "", "", &AuthServiceError{Code: "oauth_authorization_error", Message: "upstream returned oauth error"}
	}
	code := params["code"]
	if code == "" || authServiceCodeBadChar.MatchString(code) {
		return "", "", &AuthServiceError{Code: "callback_invalid", Message: "invalid authorization code"}
	}
	clientID := ""
	if requireClientID {
		clientID = params["client_id"]
		if !authServiceSIWCClientIDRe.MatchString(clientID) {
			return "", "", &AuthServiceError{Code: "callback_invalid", Message: "invalid or missing SIWC dynamic client_id"}
		}
	}
	return code, clientID, nil
}

func parseUniqueQueryParams(rawQuery string) (map[string]string, error) {
	out := make(map[string]string)
	if rawQuery == "" {
		return out, nil
	}
	for _, pair := range strings.Split(rawQuery, "&") {
		if pair == "" {
			continue
		}
		kRaw, vRaw, _ := strings.Cut(pair, "=")
		key, errKey := url.QueryUnescape(kRaw)
		if errKey != nil {
			return nil, fmt.Errorf("invalid query key")
		}
		val, errVal := url.QueryUnescape(vRaw)
		if errVal != nil {
			return nil, fmt.Errorf("invalid query value")
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("duplicate query parameter %q", key)
		}
		out[key] = val
	}
	return out, nil
}

// CheckHealth probes GET /healthz and GET /readyz on codex-auth-service.
func (c *AuthServiceClient) CheckHealth(ctx context.Context) (*AuthServiceHealth, error) {
	if c == nil {
		return nil, &AuthServiceError{Code: "configuration_invalid", Message: "client is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	healthCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	result := &AuthServiceHealth{}
	reqHealth, errReq := http.NewRequestWithContext(healthCtx, http.MethodGet, c.baseURL+"/healthz", nil)
	if errReq != nil {
		return nil, errReq
	}
	respHealth, errDo := c.httpClient.Do(reqHealth)
	if errDo != nil {
		return nil, fmt.Errorf("codex auth service healthz unreachable: %w", errDo)
	}
	bodyHealth, _ := io.ReadAll(io.LimitReader(respHealth.Body, 8192))
	if errClose := respHealth.Body.Close(); errClose != nil {
		log.Warnf("codex auth service healthz body close error: %v", errClose)
	}
	if respHealth.StatusCode == http.StatusOK {
		var hPayload struct {
			OK bool `json:"ok"`
		}
		if json.Unmarshal(bodyHealth, &hPayload) == nil {
			result.OK = hPayload.OK
		}
	}

	reqReady, errReady := http.NewRequestWithContext(healthCtx, http.MethodGet, c.baseURL+"/readyz", nil)
	if errReady != nil {
		return result, errReady
	}
	respReady, errDoReady := c.httpClient.Do(reqReady)
	if errDoReady != nil {
		return result, fmt.Errorf("codex auth service readyz unreachable: %w", errDoReady)
	}
	bodyReady, _ := io.ReadAll(io.LimitReader(respReady.Body, 8192))
	if errClose := respReady.Body.Close(); errClose != nil {
		log.Warnf("codex auth service readyz body close error: %v", errClose)
	}
	var rPayload struct {
		Ready  bool   `json:"ready"`
		Engine string `json:"engine"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(bodyReady, &rPayload) == nil {
		result.Ready = respReady.StatusCode == http.StatusOK && rPayload.Ready
		result.Engine = rPayload.Engine
		result.Error = rPayload.Error
	}
	if !result.Ready && result.Error == "" && respReady.StatusCode != http.StatusOK {
		result.Error = fmt.Sprintf("http_%d", respReady.StatusCode)
	}
	return result, nil
}

type authServiceWireRequest struct {
	ProtocolVersion   int     `json:"protocol_version"`
	TaskID            string  `json:"task_id"`
	Email             string  `json:"email"`
	Password          string  `json:"password"`
	MFASecret         *string `json:"mfa_secret"`
	AuthURL           string  `json:"auth_url"`
	Proxy             any     `json:"proxy"`
	WorkspacePolicy   string  `json:"workspace_policy,omitempty"`
	ExpectedAccountID string  `json:"expected_account_id,omitempty"`
	AgentName         string  `json:"agent_name,omitempty"`
	ExpiresAt         string  `json:"expires_at"`
}

type authServiceWireEvent struct {
	Type    string          `json:"type"`
	TaskID  string          `json:"task_id"`
	Seq     int             `json:"seq"`
	Stage   string          `json:"stage"`
	Payload json.RawMessage `json:"payload"`
}

type authServiceWireResultPayload struct {
	Status            string                `json:"status"`
	CallbackURL       string                `json:"callback_url"`
	ClientID          string                `json:"client_id"`
	SelectedWorkspace *AuthServiceWorkspace `json:"selected_workspace"`
	SelectionReason   string                `json:"selection_reason"`
	CandidateCount    int                   `json:"candidate_count"`
	Error             *struct {
		Code      string `json:"code"`
		Stage     string `json:"stage"`
		Retryable bool   `json:"retryable"`
	} `json:"error"`
}

var validAuthServiceStages = map[string]bool{
	"initializing_session": true,
	"authorizing":          true,
	"identifying":          true,
	"verifying_password":   true,
	"issuing_mfa":          true,
	"verifying_mfa":        true,
	"selecting_workspace":  true,
	"granting_consent":     true,
	"capturing_callback":   true,
	"fetching_session":     true,
}

var validAuthServiceSelectionReasons = map[string]bool{
	"explicit_id":            true,
	"single_workspace":       true,
	"history_success":        true,
	"organization_preferred": true,
	"personal_preferred":     true,
	"stable_fallback":        true,
}

var validAuthServiceWorkspaceKinds = map[string]bool{
	"personal":     true,
	"organization": true,
	"unknown":      true,
}

// CancelTask sends a best-effort DELETE /v2/tasks/:task_id to codex-auth-service.
func (c *AuthServiceClient) CancelTask(ctx context.Context, taskID string) error {
	if c == nil || strings.TrimSpace(taskID) == "" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cancelCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, errReq := http.NewRequestWithContext(cancelCtx, http.MethodDelete, c.baseURL+"/v2/tasks/"+strings.ToLower(strings.TrimSpace(taskID)), nil)
	if errReq != nil {
		return errReq
	}
	req.Header.Set("Authorization", "Bearer "+c.serviceToken)
	resp, errDo := c.httpClient.Do(req)
	if errDo != nil {
		return errDo
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if errClose := resp.Body.Close(); errClose != nil {
		log.Warnf("codex auth service cancel body close error: %v", errClose)
	}
	return nil
}

// Authenticate executes POST /v2/authenticate, streams NDJSON events, and validates the callback result.
func (c *AuthServiceClient) Authenticate(ctx context.Context, req AuthServiceRequest, expectedState string, opts AuthServiceOptions) (*AuthServiceCallbackResult, error) {
	return c.authenticateEndpoint(ctx, "/v2/authenticate", req, expectedState, RedirectURI, false, opts)
}

// AuthenticateSIWC executes POST /v2/siwc, streams NDJSON events, and validates the SIWC callback URL and issued client_id.
func (c *AuthServiceClient) AuthenticateSIWC(ctx context.Context, req AuthServiceRequest, expectedState, expectedRedirectURI string, opts AuthServiceOptions) (*AuthServiceCallbackResult, error) {
	if strings.TrimSpace(expectedRedirectURI) == "" {
		expectedRedirectURI = SIWCRedirectURI
	}
	return c.authenticateEndpoint(ctx, "/v2/siwc", req, expectedState, expectedRedirectURI, true, opts)
}

func (c *AuthServiceClient) authenticateEndpoint(ctx context.Context, endpointPath string, req AuthServiceRequest, expectedState, expectedRedirectURI string, isSIWC bool, opts AuthServiceOptions) (*AuthServiceCallbackResult, error) {
	if c == nil {
		return nil, &AuthServiceError{Code: "configuration_invalid", Message: "client is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	taskID := strings.ToLower(strings.TrimSpace(req.TaskID))
	if taskID == "" {
		taskID = strings.ToLower(uuid.NewString())
	}
	if !authServiceUUIDRegex.MatchString(taskID) {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "task_id must be a valid UUID"}
	}

	email := strings.TrimSpace(req.Email)
	if email == "" || len(email) > authServiceMaxEmailLength || !strings.Contains(email, "@") {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "valid email is required"}
	}
	if req.Password == "" || len(req.Password) > authServiceMaxPasswordLength {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "password is required"}
	}
	mfaSecret, errMFA := NormalizeAuthServiceMFASecret(req.MFASecret)
	if errMFA != nil {
		return nil, errMFA
	}
	policy, errPolicy := NormalizeAuthServiceWorkspacePolicy(req.WorkspacePolicy)
	if errPolicy != nil {
		return nil, errPolicy
	}
	expectedAccountID, errAccount := ValidateAuthServiceExpectedAccountID(req.ExpectedAccountID)
	if errAccount != nil {
		return nil, errAccount
	}
	agentName := ""
	if isSIWC {
		var errAgent error
		agentName, errAgent = ValidateAuthServiceAgentName(req.AgentName)
		if errAgent != nil {
			return nil, errAgent
		}
	}
	proxyVal, errProxy := ResolveAuthServiceProxy(req.ProxyURL, req.ProxyChain)
	if errProxy != nil {
		return nil, errProxy
	}
	if strings.TrimSpace(req.AuthURL) == "" {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "auth_url is required"}
	}

	expiresAt := req.ExpiresAt.UTC()
	if expiresAt.IsZero() {
		expiresAt = now.Add(authServiceDefaultSessionTTL)
	}
	remaining := expiresAt.Sub(now)
	if remaining < 90*time.Second {
		return nil, &AuthServiceError{Code: "auth_session_expiring", Message: "OAuth session has less than 90s remaining"}
	}
	if remaining > 605*time.Second {
		expiresAt = now.Add(authServiceDefaultSessionTTL)
		remaining = authServiceDefaultSessionTTL
	}

	wireReq := authServiceWireRequest{
		ProtocolVersion:   AuthServiceProtocolVersion,
		TaskID:            taskID,
		Email:             email,
		Password:          req.Password,
		MFASecret:         mfaSecret,
		AuthURL:           req.AuthURL,
		Proxy:             proxyVal,
		WorkspacePolicy:   policy,
		ExpectedAccountID: expectedAccountID,
		AgentName:         agentName,
		ExpiresAt:         expiresAt.Format("2006-01-02T15:04:05.000Z"),
	}
	bodyBytes, errMarshal := json.Marshal(wireReq)
	if errMarshal != nil {
		return nil, fmt.Errorf("marshal codex auth service request: %w", errMarshal)
	}

	idleTimeout := opts.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = authServiceDefaultIdleTimout
	}

	reqCtx, cancelReq := context.WithTimeout(ctx, remaining)
	defer cancelReq()

	var (
		idleMu     sync.Mutex
		idleFired  bool
		overallExp bool
		idleTimer  *time.Timer
	)
	resetIdle := func() {
		idleMu.Lock()
		defer idleMu.Unlock()
		if idleTimer != nil {
			idleTimer.Stop()
		}
		idleTimer = time.AfterFunc(idleTimeout, func() {
			idleMu.Lock()
			idleFired = true
			idleMu.Unlock()
			cancelReq()
		})
	}
	stopIdle := func() {
		idleMu.Lock()
		if idleTimer != nil {
			idleTimer.Stop()
		}
		idleMu.Unlock()
	}
	defer stopIdle()
	resetIdle()

	httpReq, errNewReq := http.NewRequestWithContext(reqCtx, http.MethodPost, c.baseURL+endpointPath, bytes.NewReader(bodyBytes))
	if errNewReq != nil {
		return nil, fmt.Errorf("create codex auth service request: %w", errNewReq)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.serviceToken)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/x-ndjson")

	resp, errDo := c.httpClient.Do(httpReq)
	if errDo != nil {
		idleMu.Lock()
		wasIdle := idleFired
		idleMu.Unlock()
		if wasIdle {
			_ = c.CancelTask(context.Background(), taskID)
			return nil, &AuthServiceError{Code: "upstream_timeout", Retryable: true, Message: "stream idle timeout"}
		}
		if ctx.Err() != nil {
			_ = c.CancelTask(context.Background(), taskID)
			return nil, &AuthServiceError{Code: "canceled", Message: "authentication canceled"}
		}
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			_ = c.CancelTask(context.Background(), taskID)
			return nil, &AuthServiceError{Code: "expired", Message: "authentication session expired"}
		}
		return nil, &AuthServiceError{Code: "upstream_network_error", StatusCode: http.StatusBadGateway, Retryable: true, Message: errDo.Error()}
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.Warnf("codex auth service response body close error: %v", errClose)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		return nil, parseAuthServiceHTTPError(resp.StatusCode, resp.Header.Get("Retry-After"), errBody)
	}

	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.HasPrefix(contentType, "application/x-ndjson") {
		return nil, &AuthServiceError{Code: "stream_invalid", Message: "unexpected content-type: " + contentType}
	}

	limited := &io.LimitedReader{R: resp.Body, N: authServiceMaxStreamBytes + 1}
	reader := bufio.NewReaderSize(limited, 16*1024)

	var (
		seq      int
		accepted bool
		outcome  *authServiceWireResultPayload
		rawLine  bytes.Buffer
	)

	for {
		chunk, isPrefix, errRead := reader.ReadLine()
		if len(chunk) > 0 {
			resetIdle()
			rawLine.Write(chunk)
			if rawLine.Len() > authServiceMaxLineBytes {
				_ = c.CancelTask(context.Background(), taskID)
				return nil, &AuthServiceError{Code: "response_too_large", Message: "NDJSON line exceeds 64 KiB"}
			}
		}
		if limited.N == 0 {
			_ = c.CancelTask(context.Background(), taskID)
			return nil, &AuthServiceError{Code: "response_too_large", Message: "NDJSON stream exceeds 1 MiB"}
		}
		if isPrefix {
			continue
		}

		if errRead != nil {
			if errors.Is(errRead, io.EOF) {
				if rawLine.Len() > 0 {
					return nil, &AuthServiceError{Code: "stream_invalid", Message: "unterminated NDJSON line"}
				}
				break
			}
			idleMu.Lock()
			wasIdle := idleFired
			idleMu.Unlock()
			if wasIdle {
				_ = c.CancelTask(context.Background(), taskID)
				return nil, &AuthServiceError{Code: "upstream_timeout", Retryable: true, Message: "stream idle timeout"}
			}
			if ctx.Err() != nil {
				_ = c.CancelTask(context.Background(), taskID)
				return nil, &AuthServiceError{Code: "canceled", Message: "authentication canceled"}
			}
			if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
				overallExp = true
				break
			}
			return nil, &AuthServiceError{Code: "upstream_network_error", StatusCode: http.StatusBadGateway, Retryable: true, Message: errRead.Error()}
		}

		lineBytes := bytes.TrimRight(rawLine.Bytes(), "\r")
		rawLine.Reset()
		if len(bytes.TrimSpace(lineBytes)) == 0 {
			return nil, &AuthServiceError{Code: "stream_invalid", Message: "empty NDJSON line"}
		}

		var ev authServiceWireEvent
		if errUnmarshal := json.Unmarshal(lineBytes, &ev); errUnmarshal != nil {
			return nil, &AuthServiceError{Code: "stream_invalid", Message: "invalid NDJSON event"}
		}
		seq++
		if outcome != nil || ev.TaskID != taskID || ev.Seq != seq {
			return nil, &AuthServiceError{Code: "stream_invalid", Message: "out-of-order or mismatched NDJSON event"}
		}
		if !accepted && ev.Type != "accepted" {
			return nil, &AuthServiceError{Code: "stream_invalid", Message: "first event must be accepted"}
		}

		switch ev.Type {
		case "accepted", "progress", "heartbeat":
			if !validAuthServiceStages[ev.Stage] || (ev.Type == "accepted" && accepted) {
				return nil, &AuthServiceError{Code: "stream_invalid", Message: "invalid stage or duplicate accepted event"}
			}
			accepted = true
			if opts.OnProgress != nil {
				opts.OnProgress(ev.Stage)
			}
		case "result":
			var payload authServiceWireResultPayload
			if errPayload := json.Unmarshal(ev.Payload, &payload); errPayload != nil {
				return nil, &AuthServiceError{Code: "stream_invalid", Message: "invalid result payload"}
			}
			outcome = &payload
		default:
			return nil, &AuthServiceError{Code: "stream_invalid", Message: "unknown event type: " + ev.Type}
		}
	}

	if overallExp {
		_ = c.CancelTask(context.Background(), taskID)
		return nil, &AuthServiceError{Code: "expired", Message: "authentication session expired"}
	}
	if ctx.Err() != nil {
		_ = c.CancelTask(context.Background(), taskID)
		return nil, &AuthServiceError{Code: "canceled", Message: "authentication canceled"}
	}
	if outcome == nil {
		return nil, &AuthServiceError{Code: "stream_invalid", Message: "stream ended without result event"}
	}

	if outcome.Status != "callback_ready" {
		code := outcome.Status
		stage := ""
		retryable := false
		if outcome.Error != nil && outcome.Error.Code != "" {
			code = outcome.Error.Code
			stage = outcome.Error.Stage
			retryable = outcome.Error.Retryable
		}
		return nil, &AuthServiceError{
			Code:       code,
			Stage:      stage,
			StatusCode: http.StatusUnprocessableEntity,
			Retryable:  retryable,
		}
	}

	if outcome.SelectedWorkspace != nil || outcome.SelectionReason != "" || outcome.CandidateCount != 0 {
		ws := outcome.SelectedWorkspace
		if ws == nil || !authServiceAccountIDRegex.MatchString(ws.ID) ||
			!validAuthServiceWorkspaceKinds[ws.Kind] ||
			!validAuthServiceSelectionReasons[outcome.SelectionReason] ||
			outcome.CandidateCount < 1 || outcome.CandidateCount > 100 {
			return nil, &AuthServiceError{Code: "stream_invalid", Message: "invalid workspace selection metadata"}
		}
		if expectedAccountID != "" && ws.ID != expectedAccountID {
			return nil, &AuthServiceError{Code: "identity_mismatch", Message: "selected workspace does not match expected_account_id"}
		}
	}

	code, clientID, errCallback := validateAuthServiceCallback(outcome.CallbackURL, expectedState, expectedRedirectURI, isSIWC)
	if errCallback != nil {
		return nil, errCallback
	}
	if isSIWC && outcome.ClientID != "" && outcome.ClientID != clientID {
		return nil, &AuthServiceError{Code: "stream_invalid", Message: "result client_id does not match callback_url client_id"}
	}

	return &AuthServiceCallbackResult{
		TaskID:            taskID,
		CallbackURL:       outcome.CallbackURL,
		Code:              code,
		ClientID:          clientID,
		SelectedWorkspace: outcome.SelectedWorkspace,
		SelectionReason:   outcome.SelectionReason,
		CandidateCount:    outcome.CandidateCount,
	}, nil
}

func parseAuthServiceHTTPError(statusCode int, retryAfterHeader string, body []byte) *AuthServiceError {
	errObj := &AuthServiceError{
		Code:       "upstream_rejected",
		StatusCode: statusCode,
		Retryable:  statusCode == http.StatusTooManyRequests || statusCode >= 500,
	}
	var payload struct {
		Error struct {
			Code      string `json:"code"`
			Retryable *bool  `json:"retryable"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Error.Code != "" {
		errObj.Code = payload.Error.Code
		if payload.Error.Retryable != nil {
			errObj.Retryable = *payload.Error.Retryable
		}
	}
	if retryAfterHeader != "" {
		if secs, errAtoi := strconv.Atoi(strings.TrimSpace(retryAfterHeader)); errAtoi == nil && secs > 0 {
			errObj.RetryAfter = secs
		}
	}
	return errObj
}

// AuthServiceExchangeSession enforces single-use token exchange for a local OAuth session.
type AuthServiceExchangeSession struct {
	mu        sync.Mutex
	State     string
	PKCE      *PKCECodes
	ExpiresAt time.Time
	used      bool
}

// NewAuthServiceExchangeSession creates a new single-use local OAuth session.
func NewAuthServiceExchangeSession(now time.Time) (*AuthServiceExchangeSession, error) {
	pkce, errPKCE := GeneratePKCECodes()
	if errPKCE != nil {
		return nil, errPKCE
	}
	state, errState := GenerateAuthServiceState()
	if errState != nil {
		return nil, errState
	}
	if now.IsZero() {
		now = time.Now()
	}
	return &AuthServiceExchangeSession{
		State:     state,
		PKCE:      pkce,
		ExpiresAt: now.UTC().Add(authServiceDefaultSessionTTL),
	}, nil
}

// Exchange validates the callback and exchanges the authorization code exactly once.
func (s *AuthServiceExchangeSession) Exchange(ctx context.Context, callbackURL string, exchangeFn func(ctx context.Context, code string, pkce *PKCECodes) (*CodexAuthBundle, error), now time.Time) (*CodexAuthBundle, error) {
	if s == nil {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "oauth session is nil"}
	}
	if now.IsZero() {
		now = time.Now()
	}

	s.mu.Lock()
	if s.used {
		s.mu.Unlock()
		return nil, &AuthServiceError{Code: "task_already_finished", StatusCode: http.StatusConflict, Message: "oauth session already consumed"}
	}
	if !s.ExpiresAt.IsZero() && !now.UTC().Before(s.ExpiresAt.UTC()) {
		s.used = true
		s.mu.Unlock()
		return nil, &AuthServiceError{Code: "expired", Message: "oauth session expired before token exchange"}
	}
	code, errCallback := ValidateAuthServiceCallbackURL(callbackURL, s.State)
	if errCallback != nil {
		s.mu.Unlock()
		return nil, errCallback
	}
	s.used = true
	pkce := s.PKCE
	s.mu.Unlock()

	if ctx != nil && ctx.Err() != nil {
		return nil, &AuthServiceError{Code: "canceled", Message: "oauth session canceled before token exchange"}
	}
	bundle, errExchange := exchangeFn(ctx, code, pkce)
	if errExchange != nil {
		return nil, &AuthServiceError{Code: "exchange_outcome_unknown", StatusCode: http.StatusBadGateway, Message: errExchange.Error()}
	}
	if bundle == nil || strings.TrimSpace(bundle.TokenData.AccessToken) == "" ||
		strings.TrimSpace(bundle.TokenData.RefreshToken) == "" ||
		strings.TrimSpace(bundle.TokenData.IDToken) == "" {
		return nil, &AuthServiceError{Code: "credential_incomplete", StatusCode: http.StatusBadGateway, Message: "token response missing required credentials"}
	}
	return bundle, nil
}

// AuthServiceSIWCExchangeSession enforces single-use SIWC token exchange for a local OAuth session.
type AuthServiceSIWCExchangeSession struct {
	mu          sync.Mutex
	State       string
	Nonce       string
	DeviceID    string
	RedirectURI string
	PKCE        *PKCECodes
	ExpiresAt   time.Time
	used        bool
}

// NewAuthServiceSIWCExchangeSession creates a new single-use local SIWC OAuth session.
func NewAuthServiceSIWCExchangeSession(deviceID, redirectURI string, now time.Time) (*AuthServiceSIWCExchangeSession, error) {
	pkce, errPKCE := GeneratePKCECodes()
	if errPKCE != nil {
		return nil, errPKCE
	}
	state, errState := GenerateAuthServiceState()
	if errState != nil {
		return nil, errState
	}
	nonce, errNonce := GenerateAuthServiceState()
	if errNonce != nil {
		return nil, errNonce
	}
	deviceID = strings.ToLower(strings.TrimSpace(deviceID))
	if !IsValidUUID(deviceID) {
		deviceID = strings.ToLower(uuid.NewString())
	}
	redirectURI = strings.TrimSpace(redirectURI)
	if redirectURI == "" {
		redirectURI = SIWCRedirectURI
	}
	if now.IsZero() {
		now = time.Now()
	}
	return &AuthServiceSIWCExchangeSession{
		State:       state,
		Nonce:       nonce,
		DeviceID:    deviceID,
		RedirectURI: redirectURI,
		PKCE:        pkce,
		ExpiresAt:   now.UTC().Add(authServiceDefaultSessionTTL),
	}, nil
}

// Exchange validates the SIWC callback and exchanges the authorization code and dynamic client_id exactly once.
func (s *AuthServiceSIWCExchangeSession) Exchange(
	ctx context.Context,
	callbackURL string,
	exchangeFn func(ctx context.Context, code, issuedClientID, redirectURI, deviceID string, pkce *PKCECodes) (*CodexSIWCTokenData, error),
	now time.Time,
) (*CodexSIWCTokenData, error) {
	if s == nil {
		return nil, &AuthServiceError{Code: "invalid_request", Message: "siwc oauth session is nil"}
	}
	if now.IsZero() {
		now = time.Now()
	}

	s.mu.Lock()
	if s.used {
		s.mu.Unlock()
		return nil, &AuthServiceError{Code: "task_already_finished", StatusCode: http.StatusConflict, Message: "siwc oauth session already consumed"}
	}
	if !s.ExpiresAt.IsZero() && !now.UTC().Before(s.ExpiresAt.UTC()) {
		s.used = true
		s.mu.Unlock()
		return nil, &AuthServiceError{Code: "expired", Message: "siwc oauth session expired before token exchange"}
	}
	code, clientID, errCallback := ValidateAuthServiceSIWCCallbackURL(callbackURL, s.State, s.RedirectURI)
	if errCallback != nil {
		s.mu.Unlock()
		return nil, errCallback
	}
	s.used = true
	pkce := s.PKCE
	redirectURI := s.RedirectURI
	deviceID := s.DeviceID
	s.mu.Unlock()

	if ctx != nil && ctx.Err() != nil {
		return nil, &AuthServiceError{Code: "canceled", Message: "siwc oauth session canceled before token exchange"}
	}
	tokenData, errExchange := exchangeFn(ctx, code, clientID, redirectURI, deviceID, pkce)
	if errExchange != nil {
		return nil, &AuthServiceError{Code: "exchange_outcome_unknown", StatusCode: http.StatusBadGateway, Message: errExchange.Error()}
	}
	if tokenData == nil || strings.TrimSpace(tokenData.AccessToken) == "" ||
		strings.TrimSpace(tokenData.RefreshToken) == "" ||
		strings.TrimSpace(tokenData.IDToken) == "" ||
		strings.TrimSpace(tokenData.ClientID) == "" {
		return nil, &AuthServiceError{Code: "credential_incomplete", StatusCode: http.StatusBadGateway, Message: "siwc token response missing required credentials"}
	}
	return tokenData, nil
}

// VerifyCodexIDToken verifies an OpenAI OIDC ID token's signature via OIDC Discovery + JWKS,
// then checks standard claims (iss, aud, sub, exp, iat), email, and chatgpt_account_id.
func VerifyCodexIDToken(ctx context.Context, httpClient *http.Client, idToken, expectedEmail, expectedAccountID string) (*VerifiedCodexIdentity, error) {
	return verifyCodexIDTokenWithIssuer(ctx, httpClient, OpenAIAuthIssuer, ClientID, "", true, idToken, expectedEmail, expectedAccountID, time.Now())
}

// VerifyCodexSIWCIDToken verifies a SIWC OpenAI OIDC ID token using the dynamic issued client_id as audience and verifying nonce.
// OpenAI SIWC ID tokens do not include chatgpt_account_id in the https://api.openai.com/auth claim (only per_user_salt),
// so chatgpt_account_id is checked only when present; workspace binding is enforced via expected_account_id on /v2/siwc.
func VerifyCodexSIWCIDToken(ctx context.Context, httpClient *http.Client, idToken, issuedClientID, expectedNonce, expectedEmail, expectedAccountID string) (*VerifiedCodexIdentity, error) {
	if !authServiceSIWCClientIDRe.MatchString(strings.TrimSpace(issuedClientID)) {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid SIWC audience client_id"}
	}
	return verifyCodexIDTokenWithIssuer(ctx, httpClient, OpenAIAuthIssuer, strings.TrimSpace(issuedClientID), strings.TrimSpace(expectedNonce), false, idToken, expectedEmail, expectedAccountID, time.Now())
}

func verifyCodexIDTokenWithIssuer(ctx context.Context, httpClient *http.Client, issuer, audience, expectedNonce string, requireAccountID bool, idToken, expectedEmail, expectedAccountID string, now time.Time) (*VerifiedCodexIdentity, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	noRedirectClient := *httpClient
	noRedirectClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid JWT format"}
	}

	headerBytes, errHdr := base64URLDecode(parts[0])
	if errHdr != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid JWT header encoding"}
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if errUnmarshal := json.Unmarshal(headerBytes, &header); errUnmarshal != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid JWT header JSON"}
	}
	if header.Alg != "RS256" && header.Alg != "ES256" {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "unsupported JWT alg: " + header.Alg}
	}

	jwks, errJWKS := fetchOIDCJWKS(ctx, &noRedirectClient, issuer)
	if errJWKS != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: errJWKS.Error()}
	}

	sigBytes, errSig := base64URLDecode(parts[2])
	if errSig != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid JWT signature encoding"}
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	if errVerify := verifyJWTSignature(header.Alg, header.Kid, signingInput, sigBytes, jwks); errVerify != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: errVerify.Error()}
	}

	payloadBytes, errPay := base64URLDecode(parts[1])
	if errPay != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid JWT payload encoding"}
	}

	var rawClaims map[string]any
	if errClaims := json.Unmarshal(payloadBytes, &rawClaims); errClaims != nil {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "invalid JWT payload JSON"}
	}

	issVal, _ := rawClaims["iss"].(string)
	if issVal != issuer {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "JWT issuer mismatch"}
	}
	if !jwtAudienceContains(rawClaims["aud"], audience) {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "JWT audience mismatch"}
	}
	subVal, _ := rawClaims["sub"].(string)
	if strings.TrimSpace(subVal) == "" {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "JWT missing sub claim"}
	}
	expSec, okExp := claimAsFloat64(rawClaims["exp"])
	iatSec, okIat := claimAsFloat64(rawClaims["iat"])
	if !okExp || !okIat {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "JWT missing exp or iat claim"}
	}
	nowUnix := float64(now.UTC().Unix())
	skew := authServiceClockSkew.Seconds()
	if nowUnix > expSec+skew {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "JWT is expired"}
	}
	if iatSec > nowUnix+skew {
		return nil, &AuthServiceError{Code: "token_verification_failed", StatusCode: http.StatusBadGateway, Message: "JWT issued in the future"}
	}
	if expectedNonce != "" {
		gotNonce, _ := rawClaims["nonce"].(string)
		if gotNonce == "" || subtle.ConstantTimeCompare([]byte(gotNonce), []byte(expectedNonce)) != 1 {
			return nil, &AuthServiceError{Code: "identity_mismatch", Message: "verified ID token nonce mismatch"}
		}
	}

	actualEmail, _ := rawClaims["email"].(string)
	if strings.TrimSpace(actualEmail) == "" {
		if profile, okProf := rawClaims["https://api.openai.com/profile"].(map[string]any); okProf {
			actualEmail, _ = profile["email"].(string)
		}
	}
	var actualAccountID, planType string
	if authObj, okAuth := rawClaims["https://api.openai.com/auth"].(map[string]any); okAuth {
		actualAccountID, _ = authObj["chatgpt_account_id"].(string)
		planType, _ = authObj["chatgpt_plan_type"].(string)
	}

	if strings.TrimSpace(actualEmail) == "" || !strings.EqualFold(strings.TrimSpace(actualEmail), strings.TrimSpace(expectedEmail)) {
		return nil, &AuthServiceError{Code: "identity_mismatch", Message: "verified ID token email does not match requested email"}
	}
	if strings.TrimSpace(actualAccountID) == "" {
		if requireAccountID {
			return nil, &AuthServiceError{Code: "identity_mismatch", Message: "verified ID token missing chatgpt_account_id"}
		}
		actualAccountID = strings.TrimSpace(expectedAccountID)
	} else if strings.TrimSpace(expectedAccountID) != "" && actualAccountID != strings.TrimSpace(expectedAccountID) {
		return nil, &AuthServiceError{Code: "identity_mismatch", Message: "verified ID token account_id does not match expected workspace"}
	}
	if strings.TrimSpace(planType) == "" {
		planType = DefaultPlanType
	}

	return &VerifiedCodexIdentity{
		Subject:   subVal,
		Email:     strings.TrimSpace(actualEmail),
		AccountID: actualAccountID,
		PlanType:  strings.TrimSpace(planType),
	}, nil
}

type oidcJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func fetchOIDCJWKS(ctx context.Context, client *http.Client, issuer string) ([]oidcJWK, error) {
	issuerURL, errIssuer := url.Parse(issuer)
	if errIssuer != nil {
		return nil, fmt.Errorf("invalid issuer URL")
	}

	reqDisc, errReq := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(issuer, "/")+"/.well-known/openid-configuration", nil)
	if errReq != nil {
		return nil, errReq
	}
	reqDisc.Header.Set("Accept", "application/json")
	respDisc, errDo := client.Do(reqDisc)
	if errDo != nil {
		return nil, fmt.Errorf("fetch OIDC discovery: %w", errDo)
	}
	discBody, errRead := io.ReadAll(io.LimitReader(respDisc.Body, 256*1024))
	if errClose := respDisc.Body.Close(); errClose != nil {
		log.Warnf("codex OIDC discovery body close error: %v", errClose)
	}
	if errRead != nil || respDisc.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC discovery failed with status %d", respDisc.StatusCode)
	}

	var metadata struct {
		Issuer  string `json:"issuer"`
		JWKSURI string `json:"jwks_uri"`
	}
	if errUnmarshal := json.Unmarshal(discBody, &metadata); errUnmarshal != nil {
		return nil, fmt.Errorf("invalid OIDC discovery JSON")
	}
	if metadata.Issuer != issuer {
		return nil, fmt.Errorf("OIDC discovery issuer mismatch")
	}
	jwksURL, errJWKSURL := url.Parse(metadata.JWKSURI)
	if errJWKSURL != nil || jwksURL.User != nil || jwksURL.Fragment != "" ||
		!strings.EqualFold(jwksURL.Scheme, issuerURL.Scheme) || !strings.EqualFold(jwksURL.Host, issuerURL.Host) {
		return nil, fmt.Errorf("OIDC jwks_uri origin mismatch")
	}

	reqJWKS, errReqJWKS := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL.String(), nil)
	if errReqJWKS != nil {
		return nil, errReqJWKS
	}
	reqJWKS.Header.Set("Accept", "application/json")
	respJWKS, errDoJWKS := client.Do(reqJWKS)
	if errDoJWKS != nil {
		return nil, fmt.Errorf("fetch OIDC JWKS: %w", errDoJWKS)
	}
	jwksBody, errReadJWKS := io.ReadAll(io.LimitReader(respJWKS.Body, 512*1024))
	if errClose := respJWKS.Body.Close(); errClose != nil {
		log.Warnf("codex OIDC JWKS body close error: %v", errClose)
	}
	if errReadJWKS != nil || respJWKS.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC JWKS fetch failed with status %d", respJWKS.StatusCode)
	}

	var jwkSet struct {
		Keys []oidcJWK `json:"keys"`
	}
	if errUnmarshal := json.Unmarshal(jwksBody, &jwkSet); errUnmarshal != nil || len(jwkSet.Keys) == 0 {
		return nil, fmt.Errorf("invalid OIDC JWKS payload")
	}
	return jwkSet.Keys, nil
}

func verifyJWTSignature(alg, kid string, signingInput, sigBytes []byte, keys []oidcJWK) error {
	digest := sha256.Sum256(signingInput)
	var candidates []oidcJWK
	for _, k := range keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		if alg == "RS256" && k.Kty != "RSA" {
			continue
		}
		if alg == "ES256" && (k.Kty != "EC" || (k.Crv != "" && k.Crv != "P-256")) {
			continue
		}
		candidates = append(candidates, k)
	}
	if len(candidates) == 0 {
		return fmt.Errorf("no matching JWK found for alg=%s kid=%s", alg, kid)
	}

	for _, k := range candidates {
		switch alg {
		case "RS256":
			pub, errKey := parseRSAPublicJWK(k)
			if errKey != nil {
				continue
			}
			if rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sigBytes) == nil {
				return nil
			}
		case "ES256":
			pub, errKey := parseECDSAP256PublicJWK(k)
			if errKey != nil {
				continue
			}
			if len(sigBytes) != 64 {
				continue
			}
			r := new(big.Int).SetBytes(sigBytes[:32])
			s := new(big.Int).SetBytes(sigBytes[32:])
			if ecdsa.Verify(pub, digest[:], r, s) {
				return nil
			}
		}
	}
	return fmt.Errorf("JWT signature verification failed")
}

func parseRSAPublicJWK(k oidcJWK) (*rsa.PublicKey, error) {
	nBytes, errN := base64URLDecode(k.N)
	if errN != nil || len(nBytes) == 0 {
		return nil, fmt.Errorf("invalid RSA modulus")
	}
	eBytes, errE := base64URLDecode(k.E)
	if errE != nil || len(eBytes) == 0 || len(eBytes) > 8 {
		return nil, fmt.Errorf("invalid RSA exponent")
	}
	eVal := new(big.Int).SetBytes(eBytes)
	if !eVal.IsInt64() || eVal.Int64() < 3 {
		return nil, fmt.Errorf("invalid RSA exponent value")
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(eVal.Int64()),
	}, nil
}

func parseECDSAP256PublicJWK(k oidcJWK) (*ecdsa.PublicKey, error) {
	xBytes, errX := base64URLDecode(k.X)
	if errX != nil || len(xBytes) == 0 {
		return nil, fmt.Errorf("invalid EC x coordinate")
	}
	yBytes, errY := base64URLDecode(k.Y)
	if errY != nil || len(yBytes) == 0 {
		return nil, fmt.Errorf("invalid EC y coordinate")
	}
	x := new(big.Int).SetBytes(xBytes)
	y := new(big.Int).SetBytes(yBytes)
	curve := elliptic.P256()
	if !curve.IsOnCurve(x, y) {
		return nil, fmt.Errorf("EC point not on P-256 curve")
	}
	return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
}

func jwtAudienceContains(rawAud any, expected string) bool {
	switch v := rawAud.(type) {
	case string:
		return v == expected
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	}
	return false
}

func claimAsFloat64(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

// HTTPClient returns the configured HTTP client on CodexAuth (including proxy configuration)
// for OIDC/JWKS verification over the same egress path as token exchange.
func (o *CodexAuth) HTTPClient() *http.Client {
	if o == nil {
		return &http.Client{}
	}
	return o.httpClient
}
