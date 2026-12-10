package helps

import (
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

const (
	codexSIWCCacheWriteMinTokens   int64 = 1024
	codexSIWCCacheWriteBlockTokens int64 = 128
	codexSIWCCacheWriteDefaultTTL        = 30 * time.Minute
	codexSIWCCacheWriteMaxEntries        = 4096
)

type codexSIWCCacheWriteEntry struct {
	maxAligned int64
	lastSeen   time.Time
}

// CodexSIWCCacheWriteTracker estimates prompt cache write tokens per prompt_cache_key
// for SIWC Responses where OpenAI does not populate cache_write_tokens.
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

// ApplySIWCCacheWriteEstimate enriches a Codex Responses terminal payload with an estimated
// cache_write_tokens value when SIWC cache-write estimation is enabled and upstream reported 0.
func ApplySIWCCacheWriteEstimate(payload []byte, useSIWC bool, cfg *config.Config, authID, model string, requestBody []byte) []byte {
	if !useSIWC || cfg == nil || !cfg.Codex.EstimateSIWCCacheWriteTokens || len(payload) == 0 {
		return payload
	}
	return defaultCodexSIWCCacheWriteTracker.Apply(payload, authID, model, requestBody)
}

// Apply computes and writes estimated cache_write_tokens onto a Codex Responses payload using ojson.Doc.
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

	cachedTokens := ojson.GetBytesNoCopy(payload, usagePath+".input_tokens_details.cached_tokens").Int()
	if cachedTokens < 0 || cachedTokens > inputTokens {
		return payload
	}

	promptCacheKey := extractCodexPromptCacheKey(payload, requestBody)
	if model == "" {
		model = strings.TrimSpace(ojson.GetBytesNoCopy(payload, "response.model").String())
		if model == "" {
			model = strings.TrimSpace(ojson.GetBytesNoCopy(payload, "model").String())
		}
	}

	estimated := t.Estimate(authID, model, promptCacheKey, inputTokens, cachedTokens)
	if estimated <= 0 {
		return payload
	}

	doc := ojson.NewDoc(payload)
	if errSet := doc.Set(usagePath+".input_tokens_details.cache_write_tokens", estimated); errSet != nil {
		return payload
	}
	return doc.Bytes()
}

// Estimate returns the estimated cache_write_tokens for a single turn and updates session state.
func (t *CodexSIWCCacheWriteTracker) Estimate(authID, model, promptCacheKey string, inputTokens, cachedTokens int64) int64 {
	if t == nil || inputTokens < codexSIWCCacheWriteMinTokens || cachedTokens < 0 || cachedTokens > inputTokens {
		return 0
	}

	alignedTotal := (inputTokens / codexSIWCCacheWriteBlockTokens) * codexSIWCCacheWriteBlockTokens
	uncached := inputTokens - cachedTokens

	promptCacheKey = strings.TrimSpace(promptCacheKey)
	if promptCacheKey == "" {
		estimated := alignedTotal - cachedTokens
		if estimated <= 0 {
			return 0
		}
		if estimated > uncached {
			estimated = (uncached / codexSIWCCacheWriteBlockTokens) * codexSIWCCacheWriteBlockTokens
		}
		return estimated
	}

	sessionKey := strings.TrimSpace(authID) + "\x00" + strings.TrimSpace(model) + "\x00" + promptCacheKey
	now := t.now()

	t.mu.Lock()
	defer t.mu.Unlock()

	var prevAligned int64
	if entry, ok := t.entries[sessionKey]; ok {
		if now.Sub(entry.lastSeen) <= t.ttl {
			prevAligned = entry.maxAligned
		} else {
			delete(t.entries, sessionKey)
		}
	}

	baseline := prevAligned
	if cachedTokens > baseline {
		baseline = cachedTokens
	}

	estimated := alignedTotal - baseline
	if estimated < 0 {
		estimated = 0
	}
	if estimated > uncached {
		estimated = (uncached / codexSIWCCacheWriteBlockTokens) * codexSIWCCacheWriteBlockTokens
	}

	newMaxAligned := prevAligned
	if alignedTotal > newMaxAligned {
		newMaxAligned = alignedTotal
	}
	if cachedTokens > newMaxAligned {
		newMaxAligned = cachedTokens
	}

	if _, exists := t.entries[sessionKey]; !exists && len(t.entries) >= t.maxEntries {
		t.evictLocked(now)
	}
	t.entries[sessionKey] = codexSIWCCacheWriteEntry{
		maxAligned: newMaxAligned,
		lastSeen:   now,
	}

	return estimated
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
