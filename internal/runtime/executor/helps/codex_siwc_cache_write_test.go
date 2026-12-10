package helps

import (
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestCodexSIWCCacheWriteTracker_SessionLifecycleAndShardJitter(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tracker := NewCodexSIWCCacheWriteTracker(30*time.Minute, 16, func() time.Time { return now })

	// Turn 1: cold request >= 1024 tokens writes floor(3335/128)*128 = 3328 tokens.
	turn1 := []byte(`{"type":"response.completed","response":{"id":"r1","model":"gpt-6-sol","prompt_cache_key":"sess-1","usage":{"input_tokens":3335,"output_tokens":7,"total_tokens":3342,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)
	out1 := tracker.Apply(turn1, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(out1, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 3328 {
		t.Fatalf("turn 1 cache_write_tokens = %d, want 3328", got)
	}
	if got := ojson.GetBytesNoCopy(out1, "response.usage.input_tokens").Int(); got != 3335 {
		t.Fatalf("turn 1 input_tokens mutated to %d, want 3335", got)
	}

	// Turn 2: warm hit with same prefix -> 0 new cache writes.
	now = now.Add(2 * time.Second)
	turn2 := []byte(`{"type":"response.completed","response":{"id":"r2","model":"gpt-6-sol","prompt_cache_key":"sess-1","usage":{"input_tokens":3335,"output_tokens":7,"total_tokens":3342,"input_tokens_details":{"cached_tokens":3200,"cache_write_tokens":0}}}}`)
	out2 := tracker.Apply(turn2, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(out2, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 0 {
		t.Fatalf("turn 2 cache_write_tokens = %d, want 0", got)
	}

	// Turn 3: shard jitter drops cached_tokens back to 0 -> must NOT double-count cache writes.
	now = now.Add(2 * time.Second)
	turn3 := []byte(`{"type":"response.completed","response":{"id":"r3","model":"gpt-6-sol","prompt_cache_key":"sess-1","usage":{"input_tokens":3335,"output_tokens":7,"total_tokens":3342,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)
	out3 := tracker.Apply(turn3, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(out3, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 0 {
		t.Fatalf("turn 3 shard jitter cache_write_tokens = %d, want 0", got)
	}

	// Turn 4: conversation grows to 3735 tokens (aligned 3712, delta = 3712 - 3328 = 384).
	now = now.Add(5 * time.Second)
	turn4 := []byte(`{"type":"response.completed","response":{"id":"r4","model":"gpt-6-sol","prompt_cache_key":"sess-1","usage":{"input_tokens":3735,"output_tokens":7,"total_tokens":3742,"input_tokens_details":{"cached_tokens":3200,"cache_write_tokens":0}}}}`)
	out4 := tracker.Apply(turn4, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(out4, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 384 {
		t.Fatalf("turn 4 incremental cache_write_tokens = %d, want 384", got)
	}

	// Turn 5: after TTL expiry (>30m), full prefix is estimated again.
	now = now.Add(31 * time.Minute)
	turn5 := []byte(`{"type":"response.completed","response":{"id":"r5","model":"gpt-6-sol","prompt_cache_key":"sess-1","usage":{"input_tokens":3735,"output_tokens":7,"total_tokens":3742,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}}`)
	out5 := tracker.Apply(turn5, "auth-1", "gpt-6-sol", nil)
	if got := ojson.GetBytesNoCopy(out5, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 3712 {
		t.Fatalf("turn 5 post-TTL cache_write_tokens = %d, want 3712", got)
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

	// Falls back to requestBody prompt_cache_key and respects pre-existing server cache (cached_tokens > prevAligned).
	reqBody := []byte(`{"prompt_cache_key":"req-key"}`)
	prewarmed := []byte(`{"type":"response.completed","response":{"model":"gpt-6-sol","usage":{"input_tokens":3735,"output_tokens":5,"input_tokens_details":{"cached_tokens":3584,"cache_write_tokens":0}}}}`)
	outPrewarmed := tracker.Apply(prewarmed, "auth-1", "gpt-6-sol", reqBody)
	if got := ojson.GetBytesNoCopy(outPrewarmed, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 128 {
		t.Fatalf("prewarmed cache_write_tokens = %d, want 128", got)
	}

	// Capacity eviction: maxEntries=2, inserting two more keys evicts the oldest entry.
	now = now.Add(1 * time.Minute)
	if got := tracker.Estimate("auth-1", "gpt-6-sol", "k2", 2048, 0); got != 2048 {
		t.Fatalf("k2 write = %d, want 2048", got)
	}
	now = now.Add(1 * time.Minute)
	if got := tracker.Estimate("auth-1", "gpt-6-sol", "k3", 2048, 0); got != 2048 {
		t.Fatalf("k3 write = %d, want 2048", got)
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
