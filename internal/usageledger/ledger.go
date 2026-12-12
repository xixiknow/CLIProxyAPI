package usageledger

import (
	"context"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	log "github.com/sirupsen/logrus"
)

const (
	ledgerSchemaVersion = 2
	recentLimit         = 32
	ledgerFilename      = ".usage-ledger.json"
	retentionHours      = 168 // 7 days
	defaultFlushDelay   = 5 * time.Second
)

// HourlyBucket holds aggregated usage statistics for one UTC hour.
type HourlyBucket struct {
	CostBreakdown
	HourUnix            int64   `json:"h"`
	Requests            int64   `json:"req"`
	Success             int64   `json:"ok"`
	Failed              int64   `json:"err"`
	InputTokens         int64   `json:"in"`
	OutputTokens        int64   `json:"out"`
	CacheReadTokens     int64   `json:"cr"`
	CacheCreationTokens int64   `json:"cc"`
	TotalTokens         int64   `json:"tok"`
	CostUSD             float64 `json:"usd"`
	Status429           int64   `json:"e429,omitempty"`
	Status401           int64   `json:"e401,omitempty"`
	Status403           int64   `json:"e403,omitempty"`
	Status5xx           int64   `json:"e5xx,omitempty"`
}

// AccountLedger stores persistent lifetime totals and rolling 7-day hourly buckets for one credential.
type AccountLedger struct {
	LifetimeCosts    CostBreakdown  `json:"lifetime_costs"`
	Recent           []Charge       `json:"recent,omitempty"`
	LifetimeRequests int64          `json:"lifetime_requests"`
	LifetimeSuccess  int64          `json:"lifetime_success"`
	LifetimeFailed   int64          `json:"lifetime_failed"`
	LifetimeTokens   int64          `json:"lifetime_tokens"`
	LifetimeCostUSD  float64        `json:"lifetime_cost_usd"`
	Status429        int64          `json:"status_429,omitempty"`
	Status401        int64          `json:"status_401,omitempty"`
	Status403        int64          `json:"status_403,omitempty"`
	Status5xx        int64          `json:"status_5xx,omitempty"`
	Buckets          []HourlyBucket `json:"buckets,omitempty"`
}

// WindowUsageSummary is a serialized usage window summary returned by management APIs.
type WindowUsageSummary struct {
	CostBreakdown
	Requests            int64   `json:"requests"`
	Success             int64   `json:"success"`
	Failed              int64   `json:"failed"`
	InputTokens         int64   `json:"input_tokens,omitempty"`
	OutputTokens        int64   `json:"output_tokens,omitempty"`
	CacheReadTokens     int64   `json:"cache_read_tokens,omitempty"`
	CacheCreationTokens int64   `json:"cache_creation_tokens,omitempty"`
	TotalTokens         int64   `json:"total_tokens"`
	CostUSD             float64 `json:"cost_usd"`
	CostPerRequest      float64 `json:"cost_per_request,omitempty"`
}

// ErrorBreakdown summarizes error status counts for an account.
type ErrorBreakdown struct {
	Status429 int64 `json:"status_429"`
	Status401 int64 `json:"status_401"`
	Status403 int64 `json:"status_403"`
	Status5xx int64 `json:"status_5xx"`
}

// FiveHourWindowSummary captures usage and USD spend for a single 5-hour quota window.
type FiveHourWindowSummary struct {
	CostBreakdown
	StartAt        string  `json:"start_at"`
	EndAt          string  `json:"end_at"`
	Requests       int64   `json:"requests"`
	Success        int64   `json:"success"`
	Failed         int64   `json:"failed"`
	TotalTokens    int64   `json:"total_tokens"`
	CostUSD        float64 `json:"cost_usd"`
	CostPerRequest float64 `json:"cost_per_request,omitempty"`
	Current        bool    `json:"current,omitempty"`
}

// AccountUsageSummary is attached to each credential in /v8/management/credentials.
type AccountUsageSummary struct {
	Today            WindowUsageSummary      `json:"today"`
	Window5H         WindowUsageSummary      `json:"window_5h"`
	Window7D         WindowUsageSummary      `json:"window_7d"`
	Lifetime         WindowUsageSummary      `json:"lifetime"`
	FiveHourWindows  []FiveHourWindowSummary `json:"five_hour_windows,omitempty"`
	FiveHourAnchored bool                    `json:"five_hour_anchored,omitempty"`
	CacheHitRate     *float64                `json:"cache_hit_rate,omitempty"`
	ErrorCounts      ErrorBreakdown          `json:"error_counts"`
}

type persistedLedgerFile struct {
	Version   int                       `json:"version"`
	UpdatedAt string                    `json:"updated_at"`
	Accounts  map[string]*AccountLedger `json:"accounts"`
}

// Ledger records per-account token/cost usage with lightweight JSON file persistence.
type Ledger struct {
	mu       sync.RWMutex
	filePath string
	accounts map[string]*AccountLedger
	prices   *priceCatalog
	nowFunc  func() time.Time
	dirty    bool
	flushMu  sync.Mutex
	timer    *time.Timer
	closed   bool
}

var (
	globalLedgerMu     sync.RWMutex
	globalLedger       *Ledger
	registerGlobalOnce sync.Once
)

type globalLedgerProxy struct{}

func (globalLedgerProxy) HandleUsage(ctx context.Context, record coreusage.Record) {
	if l := Global(); l != nil {
		l.HandleUsage(ctx, record)
	}
}

// EnsureGlobalRegistered registers the single global usage-ledger proxy with sdk/cliproxy/usage once.
func EnsureGlobalRegistered() {
	registerGlobalOnce.Do(func() {
		coreusage.RegisterPlugin(globalLedgerProxy{})
	})
}

// Global returns the process-wide usage ledger, or nil if not initialized.
func Global() *Ledger {
	globalLedgerMu.RLock()
	defer globalLedgerMu.RUnlock()
	return globalLedger
}

// SetGlobal sets the process-wide usage ledger.
func SetGlobal(l *Ledger) {
	globalLedgerMu.Lock()
	globalLedger = l
	globalLedgerMu.Unlock()
}

// New constructs a Ledger backed by filePath (empty disables disk persistence).
func New(filePath string, pricingOverrides map[string]config.ModelPriceConfig) *Ledger {
	return newWithClock(filePath, pricingOverrides, time.Now)
}

func newWithClock(filePath string, pricingOverrides map[string]config.ModelPriceConfig, nowFunc func() time.Time) *Ledger {
	if nowFunc == nil {
		nowFunc = time.Now
	}
	l := &Ledger{
		filePath: strings.TrimSpace(filePath),
		accounts: make(map[string]*AccountLedger),
		prices:   newPriceCatalog(),
		nowFunc:  nowFunc,
	}
	l.prices.setOverrides(pricingOverrides)
	if l.filePath != "" {
		l.loadFromDisk()
	}
	return l
}

// DefaultFilePath resolves the ledger file path inside authDir.
func DefaultFilePath(authDir string) string {
	dir := strings.TrimSpace(authDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ledgerFilename)
}

// UpdatePricing refreshes custom model pricing overrides.
func (l *Ledger) UpdatePricing(overrides map[string]config.ModelPriceConfig) {
	if l == nil || l.prices == nil {
		return
	}
	l.prices.setOverrides(overrides)
}

// HandleUsage implements sdk/cliproxy/usage.Plugin.
func (l *Ledger) HandleUsage(_ context.Context, record coreusage.Record) {
	if l == nil {
		return
	}
	key := strings.TrimSpace(record.AuthID)
	if key == "" {
		key = strings.TrimSpace(record.AuthIndex)
	}
	if key == "" {
		return
	}
	ts := record.RequestedAt
	if ts.IsZero() {
		ts = l.now()
	}
	ts = ts.UTC()
	hourUnix := ts.Truncate(time.Hour).Unix()

	charge := l.prices.charge(record, ts)

	l.mu.Lock()
	acc := l.accounts[key]
	if acc == nil {
		acc = &AccountLedger{}
		l.accounts[key] = acc
	}
	if charge.RequestID != "" {
		for _, prev := range acc.Recent {
			if prev.RequestID == charge.RequestID {
				l.mu.Unlock()
				return
			}
		}
	}
	if len(acc.Recent) >= recentLimit {
		copy(acc.Recent, acc.Recent[len(acc.Recent)-recentLimit+1:])
		acc.Recent = acc.Recent[:recentLimit-1]
	}
	acc.Recent = append(acc.Recent, charge)
	acc.LifetimeRequests++
	if record.Failed {
		acc.LifetimeFailed++
		recordErrorStatus(&acc.Status429, &acc.Status401, &acc.Status403, &acc.Status5xx, record.Fail.StatusCode)
	} else {
		acc.LifetimeSuccess++
	}
	acc.LifetimeTokens += charge.Tokens
	acc.LifetimeCosts.add(charge.CostBreakdown)
	acc.LifetimeCostUSD = acc.LifetimeCosts.total()

	bucket := findOrAppendBucket(acc, hourUnix)
	bucket.Requests++
	if record.Failed {
		bucket.Failed++
		recordErrorStatus(&bucket.Status429, &bucket.Status401, &bucket.Status403, &bucket.Status5xx, record.Fail.StatusCode)
	} else {
		bucket.Success++
	}
	bucket.InputTokens += charge.Input
	bucket.OutputTokens += charge.Output
	bucket.CacheReadTokens += charge.Read
	bucket.CacheCreationTokens += charge.Write
	bucket.TotalTokens += charge.Tokens
	bucket.CostBreakdown.add(charge.CostBreakdown)
	bucket.CostUSD = bucket.CostBreakdown.total()

	cutoff := ts.Truncate(time.Hour).Add(-retentionHours * time.Hour).Unix()
	pruneAccountBuckets(acc, cutoff)
	l.dirty = true
	l.mu.Unlock()

	l.scheduleFlush()
}

// SummaryForAuth aggregates today, 5h, 7d, and lifetime metrics for authID (falling back to authIndex).
func (l *Ledger) SummaryForAuth(authID, authIndex string, now time.Time) *AccountUsageSummary {
	return l.SummaryForAuthWithOptions(authID, authIndex, now, time.Time{}, false)
}

// SummaryForAuthWithOptions aggregates usage metrics and, when includeFiveHourSeries is true,
// computes per-5H-window spend buckets aligned to fiveHourAnchor (when non-zero) or rolling 5H blocks.
func (l *Ledger) SummaryForAuthWithOptions(authID, authIndex string, now time.Time, fiveHourAnchor time.Time, includeFiveHourSeries bool) *AccountUsageSummary {
	if l == nil {
		return nil
	}
	if now.IsZero() {
		now = l.now()
	}
	l.mu.RLock()
	acc := l.accounts[strings.TrimSpace(authID)]
	if acc == nil && strings.TrimSpace(authIndex) != "" {
		acc = l.accounts[strings.TrimSpace(authIndex)]
	}
	if acc == nil {
		l.mu.RUnlock()
		return nil
	}
	cp := *acc
	buckets := make([]HourlyBucket, len(acc.Buckets))
	copy(buckets, acc.Buckets)
	l.mu.RUnlock()

	nowUTC := now.UTC()
	localNow := now
	startOfDay := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, localNow.Location()).UTC().Unix()
	start5H := nowUTC.Truncate(time.Hour).Add(-4 * time.Hour).Unix()
	start7D := nowUTC.Truncate(time.Hour).Add(-(retentionHours - 1) * time.Hour).Unix()

	var today, w5h, w7d WindowUsageSummary
	for _, b := range buckets {
		if b.HourUnix >= start7D {
			addBucket(&w7d, b)
		}
		if b.HourUnix >= start5H {
			addBucket(&w5h, b)
		}
		if b.HourUnix >= startOfDay {
			addBucket(&today, b)
		}
	}
	finalizeWindow(&today)
	finalizeWindow(&w5h)
	finalizeWindow(&w7d)

	var fiveHourWindows []FiveHourWindowSummary
	anchored := false
	if includeFiveHourSeries {
		const (
			slotDuration = 5 * time.Hour
			maxSlots     = 34 // covers 170h (>= 7d retention)
			maxReturned  = 16
		)
		var curEnd time.Time
		if !fiveHourAnchor.IsZero() {
			anchored = true
			curEnd = fiveHourAnchor.UTC()
			for !curEnd.After(nowUTC) {
				curEnd = curEnd.Add(slotDuration)
			}
			for curEnd.Add(-slotDuration).After(nowUTC) {
				curEnd = curEnd.Add(-slotDuration)
			}
		} else {
			curEnd = nowUTC.Truncate(time.Hour).Add(time.Hour)
		}

		slotAggs := make([]WindowUsageSummary, maxSlots)
		for _, b := range buckets {
			if b.HourUnix < start7D {
				continue
			}
			mid := time.Unix(b.HourUnix, 0).UTC().Add(30 * time.Minute)
			diffSec := curEnd.Sub(mid).Seconds()
			if diffSec < 0 {
				continue
			}
			idx := int(math.Floor(diffSec / slotDuration.Seconds()))
			if idx >= 0 && idx < maxSlots {
				addBucket(&slotAggs[idx], b)
			}
		}
		for i := range slotAggs {
			finalizeWindow(&slotAggs[i])
		}
		if anchored {
			w5h = slotAggs[0]
		}
		fiveHourWindows = make([]FiveHourWindowSummary, 0, maxReturned)
		for i := 0; i < maxSlots && len(fiveHourWindows) < maxReturned; i++ {
			agg := slotAggs[i]
			if i > 0 && agg.Requests == 0 {
				continue
			}
			slotEnd := curEnd.Add(-time.Duration(i) * slotDuration)
			slotStart := slotEnd.Add(-slotDuration)
			fiveHourWindows = append(fiveHourWindows, FiveHourWindowSummary{
				CostBreakdown:  agg.CostBreakdown,
				StartAt:        slotStart.Format(time.RFC3339),
				EndAt:          slotEnd.Format(time.RFC3339),
				Requests:       agg.Requests,
				Success:        agg.Success,
				Failed:         agg.Failed,
				TotalTokens:    agg.TotalTokens,
				CostUSD:        agg.CostUSD,
				CostPerRequest: agg.CostPerRequest,
				Current:        i == 0,
			})
		}
	}

	lifetime := WindowUsageSummary{
		CostBreakdown: cp.LifetimeCosts,
		Requests:      cp.LifetimeRequests,
		Success:       cp.LifetimeSuccess,
		Failed:        cp.LifetimeFailed,
		TotalTokens:   cp.LifetimeTokens,
		CostUSD:       roundUSD(cp.LifetimeCostUSD),
	}
	finalizeWindow(&lifetime)

	var cacheHitRate *float64
	promptTotal := today.InputTokens + today.CacheReadTokens + today.CacheCreationTokens
	if promptTotal > 0 {
		rate := math.Round((float64(today.CacheReadTokens)/float64(promptTotal))*1000) / 10
		cacheHitRate = &rate
	}

	return &AccountUsageSummary{
		Today:            today,
		Window5H:         w5h,
		Window7D:         w7d,
		Lifetime:         lifetime,
		FiveHourWindows:  fiveHourWindows,
		FiveHourAnchored: anchored,
		CacheHitRate:     cacheHitRate,
		ErrorCounts: ErrorBreakdown{
			Status429: cp.Status429,
			Status401: cp.Status401,
			Status403: cp.Status403,
			Status5xx: cp.Status5xx,
		},
	}
}

// Flush immediately persists pending ledger changes to disk.
func (l *Ledger) Flush() (err error) {
	if l == nil || l.filePath == "" {
		return nil
	}
	l.flushMu.Lock()
	defer l.flushMu.Unlock()
	l.mu.Lock()
	if !l.dirty {
		l.mu.Unlock()
		return nil
	}
	snapshot := persistedLedgerFile{
		Version:   ledgerSchemaVersion,
		UpdatedAt: l.now().UTC().Format(time.RFC3339),
		Accounts:  make(map[string]*AccountLedger, len(l.accounts)),
	}
	cutoff := l.now().UTC().Truncate(time.Hour).Add(-retentionHours * time.Hour).Unix()
	for id, acc := range l.accounts {
		if acc == nil {
			continue
		}
		pruneAccountBuckets(acc, cutoff)
		cp := *acc
		cp.Recent = append([]Charge(nil), acc.Recent...)
		if len(acc.Buckets) > 0 {
			cp.Buckets = make([]HourlyBucket, len(acc.Buckets))
			copy(cp.Buckets, acc.Buckets)
		}
		snapshot.Accounts[id] = &cp
	}
	l.dirty = false
	l.mu.Unlock()
	defer func() {
		if err != nil {
			l.mu.Lock()
			l.dirty = true
			l.mu.Unlock()
		}
	}()

	raw, errMarshal := json.Marshal(snapshot)
	if errMarshal != nil {
		return errMarshal
	}
	dir := filepath.Dir(l.filePath)
	if errDir := os.MkdirAll(dir, 0o700); errDir != nil {
		return errDir
	}
	tmpFile, errTmp := os.CreateTemp(dir, ".usage-ledger.tmp.*")
	if errTmp != nil {
		return errTmp
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, errWrite := tmpFile.Write(raw); errWrite != nil {
		_ = tmpFile.Close()
		return errWrite
	}
	if errClose := tmpFile.Close(); errClose != nil {
		return errClose
	}
	if errRename := os.Rename(tmpPath, l.filePath); errRename != nil {
		return errRename
	}
	cleanup = false
	return nil
}

// Close flushes pending writes and stops the background debounce timer.
func (l *Ledger) Close() {
	if l == nil {
		return
	}
	l.flushMu.Lock()
	l.closed = true
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.flushMu.Unlock()
	if errFlush := l.Flush(); errFlush != nil {
		log.WithError(errFlush).Warn("usageledger: flush on close failed")
	}
}

func (l *Ledger) scheduleFlush() {
	if l == nil || l.filePath == "" {
		return
	}
	l.flushMu.Lock()
	defer l.flushMu.Unlock()
	if l.closed || l.timer != nil {
		return
	}
	l.timer = time.AfterFunc(defaultFlushDelay, func() {
		l.flushMu.Lock()
		l.timer = nil
		l.flushMu.Unlock()
		if errFlush := l.Flush(); errFlush != nil {
			log.WithError(errFlush).Warn("usageledger: periodic flush failed")
		}
	})
}

func (l *Ledger) loadFromDisk() {
	raw, errRead := os.ReadFile(l.filePath)
	if errRead != nil {
		if !os.IsNotExist(errRead) {
			log.WithError(errRead).Warnf("usageledger: failed to read %s", l.filePath)
		}
		return
	}
	var loaded persistedLedgerFile
	if errUnmarshal := json.Unmarshal(raw, &loaded); errUnmarshal != nil {
		log.WithError(errUnmarshal).Warnf("usageledger: failed to parse %s", l.filePath)
		return
	}
	if len(loaded.Accounts) == 0 {
		return
	}
	cutoff := l.now().UTC().Truncate(time.Hour).Add(-retentionHours * time.Hour).Unix()
	l.mu.Lock()
	for id, acc := range loaded.Accounts {
		if acc == nil || strings.TrimSpace(id) == "" {
			continue
		}
		if loaded.Version < 2 {
			acc.LifetimeCosts.LegacyUSD = acc.LifetimeCostUSD
			for i := range acc.Buckets {
				acc.Buckets[i].LegacyUSD = acc.Buckets[i].CostUSD
			}
		}
		sort.Slice(acc.Buckets, func(i, j int) bool {
			return acc.Buckets[i].HourUnix < acc.Buckets[j].HourUnix
		})
		pruneAccountBuckets(acc, cutoff)
		l.accounts[id] = acc
	}
	l.mu.Unlock()
}

func (l *Ledger) now() time.Time {
	if l != nil && l.nowFunc != nil {
		return l.nowFunc()
	}
	return time.Now()
}

// RecentCharges returns newest entries first without exposing ledger storage.
func (l *Ledger) RecentCharges(id, index string) []Charge {
	l.mu.RLock()
	defer l.mu.RUnlock()
	acc := l.accounts[strings.TrimSpace(id)]
	if acc == nil && index != "" {
		acc = l.accounts[index]
	}
	if acc == nil {
		return []Charge{}
	}
	entries := make([]Charge, len(acc.Recent))
	for i, v := range acc.Recent {
		entries[len(entries)-1-i] = v
	}
	return entries
}

func findOrAppendBucket(acc *AccountLedger, hourUnix int64) *HourlyBucket {
	n := len(acc.Buckets)
	if n > 0 && acc.Buckets[n-1].HourUnix == hourUnix {
		return &acc.Buckets[n-1]
	}
	for i := n - 1; i >= 0; i-- {
		if acc.Buckets[i].HourUnix == hourUnix {
			return &acc.Buckets[i]
		}
	}
	acc.Buckets = append(acc.Buckets, HourlyBucket{HourUnix: hourUnix})
	sort.Slice(acc.Buckets, func(i, j int) bool {
		return acc.Buckets[i].HourUnix < acc.Buckets[j].HourUnix
	})
	for i := len(acc.Buckets) - 1; i >= 0; i-- {
		if acc.Buckets[i].HourUnix == hourUnix {
			return &acc.Buckets[i]
		}
	}
	return &acc.Buckets[len(acc.Buckets)-1]
}

func pruneAccountBuckets(acc *AccountLedger, cutoffUnix int64) {
	if acc == nil || len(acc.Buckets) == 0 {
		return
	}
	keep := acc.Buckets[:0]
	for _, b := range acc.Buckets {
		if b.HourUnix >= cutoffUnix {
			keep = append(keep, b)
		}
	}
	acc.Buckets = keep
}

func addBucket(dst *WindowUsageSummary, b HourlyBucket) {
	dst.Requests += b.Requests
	dst.Success += b.Success
	dst.Failed += b.Failed
	dst.InputTokens += b.InputTokens
	dst.OutputTokens += b.OutputTokens
	dst.CacheReadTokens += b.CacheReadTokens
	dst.CacheCreationTokens += b.CacheCreationTokens
	dst.TotalTokens += b.TotalTokens
	dst.CostBreakdown.add(b.CostBreakdown)
	dst.CostUSD = dst.CostBreakdown.total()
}

func finalizeWindow(w *WindowUsageSummary) {
	w.CostUSD = roundUSD(w.CostUSD)
	if w.Requests > 0 && w.CostUSD > 0 {
		w.CostPerRequest = math.Round((w.CostUSD/float64(w.Requests))*1e12) / 1e12
	}
}

func roundUSD(v float64) float64 {
	return math.Round(v*1e12) / 1e12
}

func recordErrorStatus(e429, e401, e403, e5xx *int64, status int) {
	switch {
	case status == http.StatusTooManyRequests:
		*e429++
	case status == http.StatusUnauthorized:
		*e401++
	case status == http.StatusForbidden:
		*e403++
	case status >= 500 && status <= 599:
		*e5xx++
	}
}
