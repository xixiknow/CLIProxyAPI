package auth

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AuthErrorCounts tracks in-memory HTTP error status buckets for one credential.
type AuthErrorCounts struct {
	Status429 int64 `json:"status_429"`
	Status401 int64 `json:"status_401"`
	Status403 int64 `json:"status_403"`
	Status5xx int64 `json:"status_5xx"`
	Other     int64 `json:"other"`
}

func (c *AuthErrorCounts) recordHTTPStatus(statusCode int) {
	if c == nil {
		return
	}
	switch {
	case statusCode == http.StatusTooManyRequests:
		c.Status429++
	case statusCode == http.StatusUnauthorized:
		c.Status401++
	case statusCode == http.StatusForbidden:
		c.Status403++
	case statusCode >= 500 && statusCode <= 599:
		c.Status5xx++
	default:
		c.Other++
	}
}

// CodexWindowSnapshot holds normalized rate-limit window telemetry for a Codex account.
type CodexWindowSnapshot struct {
	ID                string   `json:"id,omitempty"`
	Label             string   `json:"label,omitempty"`
	UsedPercent       *float64 `json:"used_percent,omitempty"`
	WindowMinutes     *int     `json:"window_minutes,omitempty"`
	ResetAt           string   `json:"reset_at,omitempty"`
	ResetAfterSeconds *int64   `json:"reset_after_seconds,omitempty"`
}

func (w *CodexWindowSnapshot) Clone() *CodexWindowSnapshot {
	if w == nil {
		return nil
	}
	cp := *w
	if w.UsedPercent != nil {
		v := *w.UsedPercent
		cp.UsedPercent = &v
	}
	if w.WindowMinutes != nil {
		v := *w.WindowMinutes
		cp.WindowMinutes = &v
	}
	if w.ResetAfterSeconds != nil {
		v := *w.ResetAfterSeconds
		cp.ResetAfterSeconds = &v
	}
	return &cp
}

// CodexCreditsSnapshot captures ChatGPT / Codex extra credits balance.
type CodexCreditsSnapshot struct {
	HasCredits bool   `json:"has_credits"`
	Unlimited  bool   `json:"unlimited"`
	Balance    string `json:"balance,omitempty"`
	FetchedAt  string `json:"fetched_at,omitempty"`
}

func (c *CodexCreditsSnapshot) Clone() *CodexCreditsSnapshot {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

// CodexResetCreditItem describes a single rate-limit reset voucher.
type CodexResetCreditItem struct {
	ExpiresAt string `json:"expires_at,omitempty"`
}

// CodexResetCreditsSnapshot holds available ChatGPT rate-limit reset vouchers.
type CodexResetCreditsSnapshot struct {
	AvailableCount int                    `json:"available_count"`
	Credits        []CodexResetCreditItem `json:"credits,omitempty"`
	FetchedAt      string                 `json:"fetched_at,omitempty"`
}

func (r *CodexResetCreditsSnapshot) Clone() *CodexResetCreditsSnapshot {
	if r == nil {
		return nil
	}
	cp := *r
	if len(r.Credits) > 0 {
		cp.Credits = make([]CodexResetCreditItem, len(r.Credits))
		copy(cp.Credits, r.Credits)
	}
	return &cp
}

// CodexQuotaSnapshot caches live or passively observed Codex quota, credits, and reset vouchers.
type CodexQuotaSnapshot struct {
	PlanType     string                     `json:"plan_type,omitempty"`
	Primary      *CodexWindowSnapshot       `json:"primary,omitempty"`
	Secondary    *CodexWindowSnapshot       `json:"secondary,omitempty"`
	Credits      *CodexCreditsSnapshot      `json:"credits,omitempty"`
	ResetCredits *CodexResetCreditsSnapshot `json:"reset_credits,omitempty"`
	Source       string                     `json:"source,omitempty"`
	FetchedAt    string                     `json:"fetched_at,omitempty"`
}

func (s *CodexQuotaSnapshot) Clone() *CodexQuotaSnapshot {
	if s == nil {
		return nil
	}
	return &CodexQuotaSnapshot{
		PlanType:     s.PlanType,
		Primary:      s.Primary.Clone(),
		Secondary:    s.Secondary.Clone(),
		Credits:      s.Credits.Clone(),
		ResetCredits: s.ResetCredits.Clone(),
		Source:       s.Source,
		FetchedAt:    s.FetchedAt,
	}
}

// authRPMTracker maintains a sliding 60-second request timestamp window per auth ID.
type authRPMTracker struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newAuthRPMTracker() *authRPMTracker {
	return &authRPMTracker{
		buckets: make(map[string][]time.Time),
	}
}

func (t *authRPMTracker) record(authID string, now time.Time) {
	if t == nil {
		return
	}
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-time.Minute)
	t.mu.Lock()
	defer t.mu.Unlock()
	list := pruneTimestamps(t.buckets[authID], cutoff)
	list = append(list, now)
	t.buckets[authID] = list
}

func (t *authRPMTracker) countAndNextRecover(authID string, limit int, now time.Time) (int, time.Time) {
	if t == nil {
		return 0, time.Time{}
	}
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return 0, time.Time{}
	}
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-time.Minute)
	t.mu.Lock()
	defer t.mu.Unlock()
	list := pruneTimestamps(t.buckets[authID], cutoff)
	if len(list) == 0 {
		delete(t.buckets, authID)
		return 0, time.Time{}
	}
	t.buckets[authID] = list
	if limit > 0 && len(list) >= limit {
		idx := len(list) - limit
		return len(list), list[idx].Add(time.Minute)
	}
	return len(list), time.Time{}
}

func (t *authRPMTracker) snapshotCounts(now time.Time) map[string]int {
	if t == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-time.Minute)
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]int, len(t.buckets))
	for authID, raw := range t.buckets {
		list := pruneTimestamps(raw, cutoff)
		if len(list) == 0 {
			delete(t.buckets, authID)
			continue
		}
		t.buckets[authID] = list
		out[authID] = len(list)
	}
	return out
}

func pruneTimestamps(list []time.Time, cutoff time.Time) []time.Time {
	if len(list) == 0 {
		return nil
	}
	idx := 0
	for idx < len(list) && !list[idx].After(cutoff) {
		idx++
	}
	if idx == 0 {
		return list
	}
	if idx >= len(list) {
		return nil
	}
	remaining := make([]time.Time, len(list)-idx)
	copy(remaining, list[idx:])
	return remaining
}

// RecordAuthRPM records one request dispatch against authID in the 60-second RPM tracker.
func (m *Manager) RecordAuthRPM(authID string, now time.Time) {
	if m == nil || m.rpmTracker == nil {
		return
	}
	m.rpmTracker.record(authID, now)
}

// AuthRPMCount returns the number of requests dispatched to authID in the last 60 seconds.
func (m *Manager) AuthRPMCount(authID string, now time.Time) int {
	if m == nil || m.rpmTracker == nil {
		return 0
	}
	count, _ := m.rpmTracker.countAndNextRecover(authID, 0, now)
	return count
}

// AuthRPMCounts returns a snapshot of 60-second request counts keyed by auth ID.
func (m *Manager) AuthRPMCounts(now time.Time) map[string]int {
	if m == nil || m.rpmTracker == nil {
		return nil
	}
	return m.rpmTracker.snapshotCounts(now)
}

// SetCodexQuotaSnapshot updates the server-side cached Codex quota snapshot for authID.
// When incoming.ResetCredits is nil, any previously cached ResetCredits snapshot is preserved.
func (m *Manager) SetCodexQuotaSnapshot(authID string, snap *CodexQuotaSnapshot) {
	if m == nil || strings.TrimSpace(authID) == "" || snap == nil {
		return
	}
	authID = strings.TrimSpace(authID)
	m.codexQuotaMu.Lock()
	defer m.codexQuotaMu.Unlock()
	if m.codexQuotaCache == nil {
		m.codexQuotaCache = make(map[string]*CodexQuotaSnapshot)
	}
	merged := snap.Clone()
	if prev := m.codexQuotaCache[authID]; prev != nil {
		if merged.ResetCredits == nil && prev.ResetCredits != nil {
			merged.ResetCredits = prev.ResetCredits.Clone()
		}
		if merged.PlanType == "" {
			merged.PlanType = prev.PlanType
		}
		if merged.Credits == nil && prev.Credits != nil {
			merged.Credits = prev.Credits.Clone()
		}
	}
	m.codexQuotaCache[authID] = merged
}

// CodexQuotaSnapshot returns a cloned server-side cached Codex quota snapshot for authID.
func (m *Manager) CodexQuotaSnapshot(authID string) *CodexQuotaSnapshot {
	if m == nil || strings.TrimSpace(authID) == "" {
		return nil
	}
	m.codexQuotaMu.RLock()
	defer m.codexQuotaMu.RUnlock()
	if m.codexQuotaCache == nil {
		return nil
	}
	return m.codexQuotaCache[strings.TrimSpace(authID)].Clone()
}

// DeleteCodexQuotaSnapshot removes cached Codex quota data for authID.
func (m *Manager) DeleteCodexQuotaSnapshot(authID string) {
	if m == nil || strings.TrimSpace(authID) == "" {
		return
	}
	m.codexQuotaMu.Lock()
	defer m.codexQuotaMu.Unlock()
	if m.codexQuotaCache != nil {
		delete(m.codexQuotaCache, strings.TrimSpace(authID))
	}
}

// ObserveCodexQuotaHeaders extracts Codex quota/credits headers from an upstream response
// and merges them into the server-side quota snapshot cache.
func (m *Manager) ObserveCodexQuotaHeaders(authID string, headers http.Header, observedAt time.Time) {
	if m == nil || strings.TrimSpace(authID) == "" || len(headers) == 0 {
		return
	}
	snap := parseCodexQuotaSnapshotFromHeaders(headers, observedAt)
	if snap == nil {
		return
	}
	m.SetCodexQuotaSnapshot(authID, snap)
}

func parseCodexQuotaSnapshotFromHeaders(headers http.Header, observedAt time.Time) *CodexQuotaSnapshot {
	if len(headers) == 0 {
		return nil
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	} else {
		observedAt = observedAt.UTC()
	}
	observedISO := observedAt.Format(time.RFC3339)

	plan := strings.TrimSpace(headers.Get("X-Codex-Plan-Type"))
	primary := parseCodexWindowFromHeaders(headers, "X-Codex-Primary-", "5h", observedAt)
	secondary := parseCodexWindowFromHeaders(headers, "X-Codex-Secondary-", "7d", observedAt)
	credits := parseCodexCreditsFromHeaders(headers, observedISO)

	if plan == "" && primary == nil && secondary == nil && credits == nil {
		return nil
	}
	return &CodexQuotaSnapshot{
		PlanType:  plan,
		Primary:   primary,
		Secondary: secondary,
		Credits:   credits,
		Source:    "headers",
		FetchedAt: observedISO,
	}
}

func parseCodexWindowFromHeaders(headers http.Header, prefix, defaultID string, observedAt time.Time) *CodexWindowSnapshot {
	usedRaw := strings.TrimSpace(headers.Get(prefix + "Used-Percent"))
	winRaw := strings.TrimSpace(headers.Get(prefix + "Window-Minutes"))
	resetAtRaw := strings.TrimSpace(headers.Get(prefix + "Reset-At"))
	resetAfterRaw := strings.TrimSpace(headers.Get(prefix + "Reset-After-Seconds"))
	if usedRaw == "" && winRaw == "" && resetAtRaw == "" && resetAfterRaw == "" {
		return nil
	}
	w := &CodexWindowSnapshot{ID: defaultID}
	if usedRaw != "" {
		if v, err := strconv.ParseFloat(usedRaw, 64); err == nil {
			if v < 0 {
				v = 0
			} else if v > 100 {
				v = 100
			}
			w.UsedPercent = &v
		}
	}
	if winRaw != "" {
		if mins, err := strconv.Atoi(winRaw); err == nil && mins > 0 {
			w.WindowMinutes = &mins
		}
	}
	if resetAfterRaw != "" {
		if secs, err := strconv.ParseInt(resetAfterRaw, 10, 64); err == nil && secs >= 0 {
			w.ResetAfterSeconds = &secs
			if resetAtRaw == "" {
				w.ResetAt = observedAt.Add(time.Duration(secs) * time.Second).UTC().Format(time.RFC3339)
			}
		}
	}
	if resetAtRaw != "" {
		w.ResetAt = normalizeCodexResetTimestamp(resetAtRaw)
	}
	return w
}

func parseCodexCreditsFromHeaders(headers http.Header, observedISO string) *CodexCreditsSnapshot {
	hasRaw := strings.TrimSpace(headers.Get("X-Codex-Credits-Has-Credits"))
	unlimRaw := strings.TrimSpace(headers.Get("X-Codex-Credits-Unlimited"))
	balRaw := strings.TrimSpace(headers.Get("X-Codex-Credits-Balance"))
	if hasRaw == "" && unlimRaw == "" && balRaw == "" {
		return nil
	}
	hasCredits, _ := strconv.ParseBool(hasRaw)
	unlimited, _ := strconv.ParseBool(unlimRaw)
	return &CodexCreditsSnapshot{
		HasCredits: hasCredits,
		Unlimited:  unlimited,
		Balance:    balRaw,
		FetchedAt:  observedISO,
	}
}

func normalizeCodexResetTimestamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if unix, err := strconv.ParseInt(raw, 10, 64); err == nil && unix > 0 {
		if unix >= 1_000_000_000_000 {
			return time.UnixMilli(unix).UTC().Format(time.RFC3339)
		}
		return time.Unix(unix, 0).UTC().Format(time.RFC3339)
	}
	if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return ts.UTC().Format(time.RFC3339)
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts.UTC().Format(time.RFC3339)
	}
	return raw
}
