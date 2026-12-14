// Package proxypool provides persistent proxy IP pool management, connectivity
// probing, and Sub2API-compatible import/export for CLIProxyAPI.
package proxypool

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/proxyutil"
)

const (
	ProtocolHTTP    = "http"
	ProtocolHTTPS   = "https"
	ProtocolSOCKS5  = "socks5"
	ProtocolSOCKS5H = "socks5h"

	StatusActive   = "active"
	StatusInactive = "inactive"

	FallbackModeNone   = "none"
	FallbackModeProxy  = "proxy"
	FallbackModeDirect = "direct"

	ExpiryStateNone         = "none"
	ExpiryStateOK           = "ok"
	ExpiryStateExpiringSoon = "expiring_soon"
	ExpiryStateExpired      = "expired"

	DefaultExpiryWarnDays = 7
	MaxBatchImportItems   = 500
	MaxBatchTestItems     = 50
	MaxPageSize           = 200
	DefaultPageSize       = 20
	MaxSearchLen          = 100
)

var (
	ErrNotFound         = errors.New("proxy not found")
	ErrDuplicateProxy   = errors.New("proxy already exists")
	ErrProxyInactive    = errors.New("proxy is inactive")
	ErrInvalidInput     = errors.New("invalid proxy input")
	ErrBackupCycle      = errors.New("backup proxy reference cannot form a cycle")
	ErrInvalidBackupRef = errors.New("backup proxy not found")
	ErrProxyInUse       = errors.New("proxy is currently bound to active credentials")
)

// ProbeResult captures the latest connectivity and exit-IP check for a proxy.
type ProbeResult struct {
	Success     bool   `json:"success"`
	LatencyMs   int64  `json:"latency_ms"`
	ExitIP      string `json:"exit_ip,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	Region      string `json:"region,omitempty"`
	City        string `json:"city,omitempty"`
	Error       string `json:"error,omitempty"`
	TestedAt    int64  `json:"tested_at"`
}

// ProxyRecord is the persisted proxy entity stored on disk.
type ProxyRecord struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Protocol       string       `json:"protocol"`
	Host           string       `json:"host"`
	Port           int          `json:"port"`
	Username       string       `json:"username,omitempty"`
	Password       string       `json:"password,omitempty"`
	Status         string       `json:"status"`
	ExpiresAt      *int64       `json:"expires_at,omitempty"`
	ExpiryWarnDays int          `json:"expiry_warn_days"`
	FallbackMode   string       `json:"fallback_mode"`
	BackupProxyID  *string      `json:"backup_proxy_id,omitempty"`
	LastTest       *ProbeResult `json:"last_test,omitempty"`
	CreatedAt      int64        `json:"created_at"`
	UpdatedAt      int64        `json:"updated_at"`
}

// URL builds the concrete proxy URL including credentials for internal dialing.
func (r ProxyRecord) URL() string {
	return BuildProxyURL(r.Protocol, r.Host, r.Port, r.Username, r.Password)
}

// DisplayURL builds a credential-redacted proxy URL safe for UI and logs.
func (r ProxyRecord) DisplayURL() string {
	return MaskProxyURL(r.URL())
}

// CanonicalKey returns the normalized deduplication key matching Sub2API format.
func (r ProxyRecord) CanonicalKey() string {
	return CanonicalKey(r.Protocol, r.Host, r.Port, r.Username, r.Password)
}

// Clone returns a deep copy of the record so callers cannot mutate shared state.
func (r ProxyRecord) Clone() ProxyRecord {
	cloned := r
	if r.ExpiresAt != nil {
		v := *r.ExpiresAt
		cloned.ExpiresAt = &v
	}
	if r.BackupProxyID != nil {
		v := *r.BackupProxyID
		cloned.BackupProxyID = &v
	}
	if r.LastTest != nil {
		cp := *r.LastTest
		cloned.LastTest = &cp
	}
	return cloned
}

// Store defines the persistence seam for proxy records.
type Store interface {
	Load(ctx context.Context) ([]ProxyRecord, error)
	Save(ctx context.Context, records []ProxyRecord) error
}

// Prober defines the connectivity check seam for proxy records.
type Prober interface {
	Probe(ctx context.Context, proxyURL string) ProbeResult
}

// NullableInt64 represents a tri-state JSON integer field (omitted, null, or value).
type NullableInt64 struct {
	Set   bool
	Value *int64
}

// NullableString represents a tri-state JSON string field (omitted, null, or value).
type NullableString struct {
	Set   bool
	Value *string
}

// CreateInput captures validated fields for creating a proxy record.
type CreateInput struct {
	Name           string
	Protocol       string
	Host           string
	Port           int
	Username       string
	Password       string
	Status         string
	ExpiresAt      *int64
	ExpiryWarnDays *int
	FallbackMode   string
	BackupProxyID  *string
}

// UpdateInput captures partial updates with tri-state semantics for optional fields.
type UpdateInput struct {
	Name           *string
	Protocol       *string
	Host           *string
	Port           *int
	Username       *string
	Password       *string
	Status         *string
	ExpiresAt      NullableInt64
	ExpiryWarnDays *int
	FallbackMode   *string
	BackupProxyID  NullableString
}

// ListFilter controls pagination, filtering, and sorting of proxy records.
type ListFilter struct {
	Page      int
	PageSize  int
	Protocol  string
	Status    string
	Search    string
	SortBy    string
	SortOrder string
}

// OptionsFilter controls filtering for lightweight selector options.
type OptionsFilter struct {
	Status string
	Search string
}

// BatchCreateError describes a failed item during batch creation.
type BatchCreateError struct {
	Index   int    `json:"index"`
	Input   string `json:"input,omitempty"`
	Message string `json:"message"`
}

// BatchCreateResult summarizes a batch create operation.
type BatchCreateResult struct {
	Created int                `json:"created"`
	Skipped int                `json:"skipped"`
	Failed  int                `json:"failed"`
	Items   []ProxyRecord      `json:"-"`
	Errors  []BatchCreateError `json:"errors,omitempty"`
}

// BatchTestItemResult captures one proxy's test result inside a batch test response.
type BatchTestItemResult struct {
	ID     string      `json:"id"`
	Result ProbeResult `json:"result"`
}

// Sub2APIProxyItem mirrors Sub2API's proxy export/import JSON item schema.
type Sub2APIProxyItem struct {
	ProxyKey        string `json:"proxy_key,omitempty"`
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	Status          string `json:"status,omitempty"`
	ExpiresAt       *int64 `json:"expires_at,omitempty"`
	FallbackMode    string `json:"fallback_mode,omitempty"`
	BackupProxyName string `json:"backup_proxy_name,omitempty"`
	ExpiryWarnDays  *int   `json:"expiry_warn_days,omitempty"`
}

// Sub2APIExportPayload matches Sub2API's migration JSON envelope.
type Sub2APIExportPayload struct {
	ExportedAt string             `json:"exported_at"`
	Proxies    []Sub2APIProxyItem `json:"proxies"`
	Accounts   []any              `json:"accounts"`
}

// ImportError describes one failed item during Sub2API JSON import.
type ImportError struct {
	Index    int    `json:"index"`
	Name     string `json:"name,omitempty"`
	ProxyKey string `json:"proxy_key,omitempty"`
	Message  string `json:"message"`
}

// ImportResult summarizes a Sub2API JSON import operation.
type ImportResult struct {
	Created int           `json:"created"`
	Reused  int           `json:"reused"`
	Failed  int           `json:"failed"`
	Errors  []ImportError `json:"errors,omitempty"`
}

// CanonicalKey returns the normalized deduplication key.
func CanonicalKey(protocol, host string, port int, username, password string) string {
	return strings.ToLower(strings.TrimSpace(protocol)) + "|" +
		strings.ToLower(strings.TrimSpace(host)) + "|" +
		strconv.Itoa(port) + "|" +
		strings.TrimSpace(username) + "|" +
		strings.TrimSpace(password)
}

// BuildProxyURL constructs a valid RFC3986 proxy URL (IPv6-safe).
func BuildProxyURL(protocol, host string, port int, username, password string) string {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	cleanHost := strings.TrimSpace(host)
	cleanHost = strings.TrimPrefix(cleanHost, "[")
	cleanHost = strings.TrimSuffix(cleanHost, "]")
	hostPort := net.JoinHostPort(cleanHost, strconv.Itoa(port))
	u := &url.URL{
		Scheme: proto,
		Host:   hostPort,
	}
	user := strings.TrimSpace(username)
	pass := strings.TrimSpace(password)
	if user != "" || pass != "" {
		if pass != "" {
			u.User = url.UserPassword(user, pass)
		} else {
			u.User = url.User(user)
		}
	}
	return u.String()
}

// MaskProxyURL returns a display URL with userinfo redacted.
func MaskProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, errParse := url.Parse(trimmed)
	if errParse != nil || parsed.Scheme == "" || parsed.Host == "" {
		schemeEnd := strings.Index(trimmed, "://")
		prefix := ""
		rest := trimmed
		if schemeEnd != -1 {
			prefix = trimmed[:schemeEnd+3]
			rest = trimmed[schemeEnd+3:]
		}
		if at := strings.LastIndex(rest, "@"); at != -1 {
			return prefix + "***@" + rest[at+1:]
		}
		return trimmed
	}
	if parsed.User != nil {
		return fmt.Sprintf("%s://***@%s", strings.ToLower(parsed.Scheme), parsed.Host)
	}
	return fmt.Sprintf("%s://%s", strings.ToLower(parsed.Scheme), parsed.Host)
}

// NormalizeProxyURLToCanonicalKey parses a proxy URL string and converts it to
// the canonical deduplication key so credential proxy_url fields can be matched reliably.
func NormalizeProxyURLToCanonicalKey(raw string) string {
	setting, errParse := proxyutil.Parse(raw)
	if errParse != nil || setting.Mode != proxyutil.ModeProxy || setting.URL == nil {
		return ""
	}
	portStr := setting.URL.Port()
	if portStr == "" {
		switch strings.ToLower(setting.URL.Scheme) {
		case ProtocolHTTP:
			portStr = "80"
		case ProtocolHTTPS:
			portStr = "443"
		default:
			return ""
		}
	}
	port, errPort := strconv.Atoi(portStr)
	if errPort != nil || port < 1 || port > 65535 {
		return ""
	}
	var user, pass string
	if setting.URL.User != nil {
		user = setting.URL.User.Username()
		pass, _ = setting.URL.User.Password()
	}
	return CanonicalKey(setting.URL.Scheme, setting.URL.Hostname(), port, user, pass)
}

// ParseProxyLine parses either a standard proxy URI (socks5://user:pass@host:port)
// or shorthand forms (host:port or host:port:user:pass) using defaultProtocol when omitted.
func ParseProxyLine(line string, defaultProtocol string) (CreateInput, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return CreateInput{}, fmt.Errorf("%w: empty proxy line", ErrInvalidInput)
	}
	if defaultProtocol == "" {
		defaultProtocol = ProtocolSOCKS5
	}
	if strings.Contains(trimmed, "://") {
		parsed, errParse := url.Parse(trimmed)
		if errParse != nil || parsed.Scheme == "" || parsed.Hostname() == "" {
			return CreateInput{}, fmt.Errorf("%w: malformed proxy URL", ErrInvalidInput)
		}
		proto := strings.ToLower(strings.TrimSpace(parsed.Scheme))
		portStr := parsed.Port()
		if portStr == "" {
			switch proto {
			case ProtocolHTTP:
				portStr = "80"
			case ProtocolHTTPS:
				portStr = "443"
			default:
				return CreateInput{}, fmt.Errorf("%w: port is required for %s", ErrInvalidInput, proto)
			}
		}
		port, errPort := strconv.Atoi(portStr)
		if errPort != nil || port < 1 || port > 65535 {
			return CreateInput{}, fmt.Errorf("%w: invalid port", ErrInvalidInput)
		}
		var user, pass string
		if parsed.User != nil {
			user = parsed.User.Username()
			pass, _ = parsed.User.Password()
		}
		host := parsed.Hostname()
		name := host
		if parsed.Fragment != "" {
			name = strings.TrimSpace(parsed.Fragment)
		}
		return CreateInput{
			Name:     name,
			Protocol: proto,
			Host:     host,
			Port:     port,
			Username: user,
			Password: pass,
			Status:   StatusActive,
		}, nil
	}

	// Shorthand: host:port or host:port:user:pass
	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 && len(parts) != 4 {
		return CreateInput{}, fmt.Errorf("%w: expected protocol://[user:pass@]host:port or host:port[:user:pass]", ErrInvalidInput)
	}
	host := strings.TrimSpace(parts[0])
	port, errPort := strconv.Atoi(strings.TrimSpace(parts[1]))
	if host == "" || errPort != nil || port < 1 || port > 65535 {
		return CreateInput{}, fmt.Errorf("%w: invalid host or port", ErrInvalidInput)
	}
	var user, pass string
	if len(parts) == 4 {
		user = strings.TrimSpace(parts[2])
		pass = strings.TrimSpace(parts[3])
	}
	return CreateInput{
		Name:     host,
		Protocol: strings.ToLower(strings.TrimSpace(defaultProtocol)),
		Host:     host,
		Port:     port,
		Username: user,
		Password: pass,
		Status:   StatusActive,
	}, nil
}

// ValidateProtocol reports whether protocol is a supported proxy scheme.
func ValidateProtocol(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case ProtocolHTTP, ProtocolHTTPS, ProtocolSOCKS5, ProtocolSOCKS5H:
		return true
	default:
		return false
	}
}

// ValidateStatus reports whether status is valid.
func ValidateStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case StatusActive, StatusInactive:
		return true
	default:
		return false
	}
}

// ValidateFallbackMode reports whether fallbackMode is valid.
func ValidateFallbackMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case FallbackModeNone, FallbackModeProxy, FallbackModeDirect:
		return true
	default:
		return false
	}
}

// ComputeExpiryState classifies a proxy's expiration status relative to now.
func ComputeExpiryState(expiresAt *int64, warnDays int, now time.Time) string {
	if expiresAt == nil || *expiresAt <= 0 {
		return ExpiryStateNone
	}
	exp := time.Unix(*expiresAt, 0).UTC()
	if !exp.After(now.UTC()) {
		return ExpiryStateExpired
	}
	if warnDays < 0 {
		warnDays = DefaultExpiryWarnDays
	}
	if warnDays > 0 && exp.Sub(now.UTC()) <= time.Duration(warnDays)*24*time.Hour {
		return ExpiryStateExpiringSoon
	}
	return ExpiryStateOK
}
