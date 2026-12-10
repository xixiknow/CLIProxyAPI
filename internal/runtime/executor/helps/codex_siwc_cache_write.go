package helps

import (
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

const (
	codexSIWCCacheWriteMinTokens      int64 = 1024
	codexSIWCCacheWriteTailTokens     int64 = 3
	codexSIWCCacheWriteMinDropMargin  int64 = 512
	codexSIWCCacheWriteDropSlackExtra int64 = 256
	codexSIWCCacheWriteDefaultTTL           = 30 * time.Minute
	codexSIWCCacheWriteMaxEntries           = 4096
)

type codexSIWCCacheWriteEntry struct {
	cachedTotal int64
	lastOutput  int64
	lastSeen    time.Time
}

// CodexSIWCCacheWriteTracker estimates prompt cache write tokens and reconciles
// session-level cached_tokens continuity per prompt_cache_key for SIWC Responses
// where OpenAI does not populate cache_write_tokens.
type CodexSIWCCacheWriteTracker struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	entries    map[string]codexSIWCCacheWriteEntry
}

// NewCodexSIWCCacheWriteTracker creates a bounded, TTL-evicting cache-write estimator.
func NewCodexSIWCCacheWriteTracker(ttl time.Duration, maxEntries int, now func() time.Time) *CodexSIWCCacheWriteTracker {
	if ttl <= 0 {
		ttl = codexSIWCCacheWriteDefaultTTL
	}
	if maxEntries <= 0 {
		maxEntries = codexSIWCCacheWriteMaxEntries
	}
	if now == nil {
		now = time.Now
	}
	return &CodexSIWCCacheWriteTracker{
		ttl:        ttl,
		maxEntries: maxEntries,
		now:        now,
		entries:    make(map[string]codexSIWCCacheWriteEntry),
	}
}

var defaultCodexSIWCCacheWriteTracker = NewCodexSIWCCacheWriteTracker(
	codexSIWCCacheWriteDefaultTTL,
	codexSIWCCacheWriteMaxEntries,
	time.Now,
)

// ApplySIWCCacheWriteEstimate enriches a Codex Responses terminal payload with estimated
// cache_write_tokens (and reconciled cached_tokens) when SIWC cache-write estimation is
// enabled and upstream reported 0 cache_write_tokens.
func ApplySIWCCacheWriteEstimate(payload []byte, useSIWC bool, cfg *config.Config, authID, model string, requestBody []byte) []byte {
	if !useSIWC || cfg == nil || !cfg.Codex.EstimateSIWCCacheWriteTokens || len(payload) == 0 {
		return payload
	}
	return defaultCodexSIWCCacheWriteTracker.Apply(payload, authID, model, requestBody)
}

// Apply computes and writes reconciled cached_tokens and estimated cache_write_tokens onto
// a Codex Responses payload using ojson.Doc, preserving input_tokens and output_tokens exactly.
func (t *CodexSIWCCacheWriteTracker) Apply(payload []byte, authID, model string, requestBody []byte) []byte {
	if t == nil || len(payload) == 0 {
		return payload
	}

	usagePath := ""
	if ojson.GetBytesNoCopy(payload, "response.usage").IsObject() {
		usagePath = "response.usage"
	} else if ojson.GetBytesNoCopy(payload, "usage").IsObject() {
		usagePath = "usage"
	} else {
		return payload
	}

	inputTokens := ojson.GetBytesNoCopy(payload, usagePath+".input_tokens").Int()
	if inputTokens < codexSIWCCacheWriteMinTokens {
		return payload
	}

	// Never overwrite a real non-zero upstream cache_write_tokens count.
	existingWrite := ojson.GetBytesNoCopy(payload, usagePath+".input_tokens_details.cache_write_tokens").Int()
	if existingWrite > 0 {
		return payload
	}
	existingCreation := ojson.GetBytesNoCopy(payload, usagePath+".input_tokens_details.cache_creation_tokens").Int()
	if existingCreation > 0 {
		return payload
	}

	realCached := ojson.GetBytesNoCopy(payload, usagePath+".input_tokens_details.cached_tokens").Int()
	if realCached < 0 || realCached > inputTokens {
		return payload
	}
	outputTokens := ojson.GetBytesNoCopy(payload, usagePath+".output_tokens").Int()
	if outputTokens < 0 {
		outputTokens = 0
	}

	promptCacheKey := extractCodexPromptCacheKey(payload, requestBody)
	if model == "" {
		model = strings.TrimSpace(ojson.GetBytesNoCopy(payload, "response.model").String())
		if model == "" {
			model = strings.TrimSpace(ojson.GetBytesNoCopy(payload, "model").String())
		}
	}

	reportedCached, reportedWrite := t.EstimateUsage(authID, model, promptCacheKey, inputTokens, realCached, outputTokens)
	if reportedCached == realCached && reportedWrite <= 0 {
		return payload
	}

	doc := ojson.NewDoc(payload)
	changed := false
	if reportedCached != realCached {
		if errSet := doc.Set(usagePath+".input_tokens_details.cached_tokens", reportedCached); errSet == nil {
			changed = true
		}
	}
	if reportedWrite > 0 {
		if errSet := doc.Set(usagePath+".input_tokens_details.cache_write_tokens", reportedWrite); errSet == nil {
			changed = true
		}
	}
	if !changed {
		return payload
	}
	return doc.Bytes()
}

// Estimate returns the estimated cache_write_tokens for a single turn and updates session state.
func (t *CodexSIWCCacheWriteTracker) Estimate(authID, model, promptCacheKey string, inputTokens, cachedTokens int64) int64 {
	_, write := t.EstimateUsage(authID, model, promptCacheKey, inputTokens, cachedTokens, 0)
	return write
}

// EstimateUsage returns the reconciled (cached_tokens, cache_write_tokens) pair for a single
// turn using strict session continuity (cached_N == cached_{N-1} + write_{N-1}, uncached = 3)
// and updates session state.
func (t *CodexSIWCCacheWriteTracker) EstimateUsage(authID, model, promptCacheKey string, inputTokens, realCached, outputTokens int64) (int64, int64) {
	if t == nil || inputTokens < codexSIWCCacheWriteMinTokens || realCached < 0 || realCached > inputTokens {
		return realCached, 0
	}
	if outputTokens < 0 {
		outputTokens = 0
	}

	promptCacheKey = strings.TrimSpace(promptCacheKey)
	if promptCacheKey == "" {
		write := inputTokens - realCached - codexSIWCCacheWriteTailTokens
		if write < 0 {
			write = 0
		}
		return realCached, write
	}

	sessionKey := strings.TrimSpace(authID) + "\x00" + strings.TrimSpace(model) + "\x00" + promptCacheKey
	now := t.now()

	t.mu.Lock()
	defer t.mu.Unlock()

	var hasPrev bool
	var prevTotal, prevOutput int64
	if entry, ok := t.entries[sessionKey]; ok {
		if now.Sub(entry.lastSeen) <= t.ttl {
			hasPrev = true
			prevTotal = entry.cachedTotal
			prevOutput = entry.lastOutput
		} else {
			delete(t.entries, sessionKey)
		}
	}

	var reportedCached, reportedWrite int64
	if !hasPrev || prevTotal <= 0 {
		reportedCached = realCached
		reportedWrite = inputTokens - reportedCached - codexSIWCCacheWriteTailTokens
	} else {
		dropTolerance := prevOutput + codexSIWCCacheWriteDropSlackExtra
		if dropTolerance < codexSIWCCacheWriteMinDropMargin {
			dropTolerance = codexSIWCCacheWriteMinDropMargin
		}
		if realCached > 0 && realCached+dropTolerance < prevTotal {
			// Real partial cache invalidation: keep the actual partial hit and write the remainder.
			reportedCached = realCached
			reportedWrite = inputTokens - reportedCached - codexSIWCCacheWriteTailTokens
		} else if inputTokens >= prevTotal+codexSIWCCacheWriteTailTokens {
			// Normal continuation or shard-jitter recovery (Option B): keep strict continuity.
			reportedCached = prevTotal
			reportedWrite = inputTokens - prevTotal - codexSIWCCacheWriteTailTokens
		} else if inputTokens >= prevTotal {
			// Exact or near-exact repeat without growth past the 3-token tail.
			reportedCached = prevTotal
			reportedWrite = 0
		} else {
			// Prompt shrank below previous cached total (history edited or reset).
			reportedCached = realCached
			if reportedCached > inputTokens {
				reportedCached = inputTokens
			}
			reportedWrite = inputTokens - reportedCached - codexSIWCCacheWriteTailTokens
		}
	}

	if reportedCached < 0 {
		reportedCached = 0
	}
	if reportedCached > inputTokens {
		reportedCached = inputTokens
	}
	if reportedWrite < 0 {
		reportedWrite = 0
	}
	if reportedCached+reportedWrite > inputTokens {
		reportedWrite = inputTokens - reportedCached
	}

	if _, exists := t.entries[sessionKey]; !exists && len(t.entries) >= t.maxEntries {
		t.evictLocked(now)
	}
	t.entries[sessionKey] = codexSIWCCacheWriteEntry{
		cachedTotal: reportedCached + reportedWrite,
		lastOutput:  outputTokens,
		lastSeen:    now,
	}

	return reportedCached, reportedWrite
}

func (t *CodexSIWCCacheWriteTracker) evictLocked(now time.Time) {
	for k, entry := range t.entries {
		if now.Sub(entry.lastSeen) > t.ttl {
			delete(t.entries, k)
		}
	}
	if len(t.entries) < t.maxEntries {
		return
	}
	oldestKey := ""
	var oldestTime time.Time
	for k, entry := range t.entries {
		if oldestKey == "" || entry.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = entry.lastSeen
		}
	}
	if oldestKey != "" {
		delete(t.entries, oldestKey)
	}
}

func extractCodexPromptCacheKey(payload, requestBody []byte) string {
	for _, path := range []string{"response.prompt_cache_key", "prompt_cache_key"} {
		if v := strings.TrimSpace(ojson.GetBytesNoCopy(payload, path).String()); v != "" {
			return strings.Clone(v)
		}
	}
	if len(requestBody) > 0 {
		if v := strings.TrimSpace(ojson.GetBytesNoCopy(requestBody, "prompt_cache_key").String()); v != "" {
			return strings.Clone(v)
		}
	}
	return ""
}
