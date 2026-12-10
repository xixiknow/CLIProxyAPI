package helps

import (
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestCodexSIWCCacheWriteTracker_ExactContinuityAndOptionBShardJitter(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tracker := NewCodexSIWCCacheWriteTracker(30*time.Minute, 16, func() time.Time { return now })

	// Turn 1: partial hit 23700 + write 166700 + uncached 3 = 190403.
	turn1 := []byte(`{"type":"response.completed","response":{"id":"r1","model":"gpt-6-astra","prompt_cache_key":"sess-1","usage":{"input_tokens":190403,"output_tokens":194,"total_tokens":190597,"input_tokens_details":{"cached_tokens":23700,"cache_write_tokens":0}}}}`)
	out1 := tracker.Apply(turn1, "auth-1", "gpt-6-astra", nil)
	if got := ojson.GetBytesNoCopy(out1, "response.usage.input_tokens_details.cached_tokens").Int(); got != 23700 {
		t.Fatalf("turn 1 cached_tokens = %d, want 23700", got)
	}
	if got := ojson.GetBytesNoCopy(out1, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 166700 {
		t.Fatalf("turn 1 cache_write_tokens = %d, want 166700", got)
	}
	if got := ojson.GetBytesNoCopy(out1, "response.usage.input_tokens").Int(); got != 190403 {
		t.Fatalf("turn 1 input_tokens mutated to %d, want 190403", got)
	}

	// Turn 2: OpenAI returns slightly higher real cached_tokens (190528 due to output KV carryover).
	// Reconciled cached_tokens must match Turn 1 (23700 + 166700 = 190400) exactly, write = 4400, uncached = 3.
	now = now.Add(5 * time.Second)
	turn2 := []byte(`{"type":"response.completed","response":{"id":"r2","model":"gpt-6-astra","prompt_cache_key":"sess-1","usage":{"input_tokens":194803,"output_tokens":514,"total_tokens":195317,"input_tokens_details":{"cached_tokens":190528,"cache_write_tokens":0}}}}`)
	out2 := tracker.Apply(turn2, "auth-1", "gpt-6-astra", nil)
	if got := ojson.GetBytesNoCopy(out2, "response.usage.input_tokens_details.cached_tokens").Int(); got != 190400 {
		t.Fatalf("turn 2 cached_tokens = %d, want 190400", got)
	}
	if got := ojson.GetBytesNoCopy(out2, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 4400 {
		t.Fatalf("turn 2 cache_write_tokens = %d, want 4400", got)
	}

	// Turn 3: Option B shard jitter drops OpenAI real cached_tokens to 0 within TTL.
	// Must stay continuous: cached = 194800, write = 629, uncached = 3.
	now = now.Add(5 * time.Second)
	turn3 := []byte(`{"type":"response.completed","response":{"id":"r3","model":"gpt-6-astra","prompt_cache_key":"sess-1","usage":{"input_tokens":195432,"output_tokens":85,"total_tokens":195517,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)
	out3 := tracker.Apply(turn3, "auth-1", "gpt-6-astra", nil)
	if got := ojson.GetBytesNoCopy(out3, "response.usage.input_tokens_details.cached_tokens").Int(); got != 194800 {
		t.Fatalf("turn 3 shard jitter cached_tokens = %d, want 194800", got)
	}
	if got := ojson.GetBytesNoCopy(out3, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 629 {
		t.Fatalf("turn 3 shard jitter cache_write_tokens = %d, want 629", got)
	}

	// Turn 4: real partial invalidation (cached drops far below prevTotal=195429 to 23700).
	now = now.Add(5 * time.Second)
	turn4 := []byte(`{"type":"response.completed","response":{"id":"r4","model":"gpt-6-astra","prompt_cache_key":"sess-1","usage":{"input_tokens":200132,"output_tokens":586,"total_tokens":200718,"input_tokens_details":{"cached_tokens":23700,"cache_write_tokens":0}}}}`)
	out4 := tracker.Apply(turn4, "auth-1", "gpt-6-astra", nil)
	if got := ojson.GetBytesNoCopy(out4, "response.usage.input_tokens_details.cached_tokens").Int(); got != 23700 {
		t.Fatalf("turn 4 partial invalidation cached_tokens = %d, want 23700", got)
	}
	if got := ojson.GetBytesNoCopy(out4, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 176429 {
		t.Fatalf("turn 4 partial invalidation cache_write_tokens = %d, want 176429", got)
	}

	// Turn 5: after TTL expiry (>30m), cold write starts fresh from 0.
	now = now.Add(31 * time.Minute)
	turn5 := []byte(`{"type":"response.completed","response":{"id":"r5","model":"gpt-6-astra","prompt_cache_key":"sess-1","usage":{"input_tokens":3735,"output_tokens":7,"total_tokens":3742,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)
	out5 := tracker.Apply(turn5, "auth-1", "gpt-6-astra", nil)
	if got := ojson.GetBytesNoCopy(out5, "response.usage.input_tokens_details.cached_tokens").Int(); got != 0 {
		t.Fatalf("turn 5 post-TTL cached_tokens = %d, want 0", got)
	}
	if got := ojson.GetBytesNoCopy(out5, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 3732 {
		t.Fatalf("turn 5 post-TTL cache_write_tokens = %d, want 3732", got)
	}
}

func TestCodexSIWCCacheWriteTracker_GuardsAndFallbacks(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tracker := NewCodexSIWCCacheWriteTracker(30*time.Minute, 2, func() time.Time { return now })

	// Below 1024 tokens -> no write estimated.
	short := []byte(`{"type":"response.completed","response":{"model":"gpt-6-sol","prompt_cache_key":"short","usage":{"input_tokens":900,"output_tokens":5,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)
	outShort := tracker.Apply(short, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(outShort, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 0 {
		t.Fatalf("short prompt cache_write_tokens = %d, want 0", got)
	}

	// Existing non-zero upstream cache_write_tokens is never overwritten.
	upstreamWritten := []byte(`{"type":"response.completed","response":{"model":"gpt-6-sol","prompt_cache_key":"real","usage":{"input_tokens":3335,"output_tokens":5,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":1536}}}}`)
	outUpstream := tracker.Apply(upstreamWritten, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(outUpstream, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 1536 {
		t.Fatalf("upstream cache_write_tokens = %d, want 1536", got)
	}

	// Falls back to requestBody prompt_cache_key and respects pre-existing server cache.
	reqBody := []byte(`{"prompt_cache_key":"req-key"}`)
	prewarmed := []byte(`{"type":"response.completed","response":{"model":"gpt-6-sol","usage":{"input_tokens":3735,"output_tokens":5,"input_tokens_details":{"cached_tokens":3584,"cache_write_tokens":0}}}}`)
	outPrewarmed := tracker.Apply(prewarmed, "auth-1", "gpt-6-sol", reqBody)
	if got := ojson.GetBytesNoCopy(outPrewarmed, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 148 {
		t.Fatalf("prewarmed cache_write_tokens = %d, want 148", got)
	}

	// Capacity eviction: maxEntries=2, inserting two more keys evicts the oldest entry.
	now = now.Add(1 * time.Minute)
	if got := tracker.Estimate("auth-1", "gpt-6-sol", "k2", 2048, 0); got != 2045 {
		t.Fatalf("k2 write = %d, want 2045", got)
	}
	now = now.Add(1 * time.Minute)
	if got := tracker.Estimate("auth-1", "gpt-6-sol", "k3", 2048, 0); got != 2045 {
		t.Fatalf("k3 write = %d, want 2045", got)
	}
	if len(tracker.entries) != 2 {
		t.Fatalf("entries len = %d, want 2", len(tracker.entries))
	}
	if _, ok := tracker.entries["auth-1\x00gpt-6-sol\x00req-key"]; ok {
		t.Fatal("expected oldest entry req-key to be evicted")
	}
}

func TestApplySIWCCacheWriteEstimate_ConfigAndSIWCFlag(t *testing.T) {
	payload := []byte(`{"type":"response.completed","response":{"model":"gpt-6-sol","prompt_cache_key":"flag-test","usage":{"input_tokens":2048,"output_tokens":5,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)

	disabledCfg := &config.Config{}
	if got := ojson.GetBytesNoCopy(ApplySIWCCacheWriteEstimate(payload, true, disabledCfg, "a1", "gpt-6-sol", nil), "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 0 {
		t.Fatalf("disabled config produced cache_write_tokens = %d, want 0", got)
	}

	enabledCfg := &config.Config{Codex: config.CodexConfig{EstimateSIWCCacheWriteTokens: true}}
	if got := ojson.GetBytesNoCopy(ApplySIWCCacheWriteEstimate(payload, false, enabledCfg, "a1", "gpt-6-sol", nil), "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 0 {
		t.Fatalf("non-SIWC request produced cache_write_tokens = %d, want 0", got)
	}
}
