package executor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	_ "github.com/router-for-me/CLIProxyAPI/v8/internal/translator"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestCodexExecutor_AllowSIWCForCodexClientsAndEstimateCacheWrite(t *testing.T) {
	var callNum atomic.Int32
	var seenAuthHeaders []string
	var seenBodies []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		seenBodies = append(seenBodies, string(rawBody))
		seenAuthHeaders = append(seenAuthHeaders, r.Header.Get("Authorization"))
		turn := callNum.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		var inputTokens, cachedTokens int64
		switch turn {
		case 1:
			// Cold write on /v1/responses -> write = 3335 - 3 = 3332
			inputTokens, cachedTokens = 3335, 0
		case 2:
			// Warm hit with growth on /v1/responses -> reconciled cached = 3332, write = 4000 - 3332 - 3 = 665
			inputTokens, cachedTokens = 4000, 3200
		case 3:
			// Option B shard jitter miss (real cached=0) -> reconciled cached = 3997, write = 4500 - 3997 - 3 = 500
			inputTokens, cachedTokens = 4500, 0
		case 4:
			// Cold write on /v1/chat/completions -> write = 2100 - 3 = 2097
			inputTokens, cachedTokens = 2100, 0
		default:
			inputTokens, cachedTokens = 2100, 2048
		}

		cacheKey := "codex-cli-siwc-resp-key"
		if turn >= 4 {
			cacheKey = "codex-cli-siwc-chat-key"
		}

		completed := fmt.Sprintf(
			`{"type":"response.completed","response":{"id":"resp_%d","object":"response","status":"completed","model":"gpt-6-sol","prompt_cache_key":%q,"output":[{"id":"msg_%d","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":%d,"output_tokens":5,"total_tokens":%d,"input_tokens_details":{"cached_tokens":%d,"cache_write_tokens":0}}}}`,
			turn, cacheKey, turn, inputTokens, inputTokens+5, cachedTokens,
		)
		_, _ = fmt.Fprintf(w, "event: response.completed\ndata: %s\n\n", completed)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	cfg := &config.Config{
		Codex: config.CodexConfig{
			AllowSIWCForCodexClients:     true,
			EstimateSIWCCacheWriteTokens: true,
		},
	}
	exec := NewCodexExecutor(cfg)
	auth := &cliproxyauth.Auth{
		ID:       "codex-siwc-est-test.json",
		Provider: "codex",
		Attributes: map[string]string{
			"base_url": server.URL,
		},
		Metadata: map[string]any{
			"access_token": "oauth-outer-token",
			"use_siwc":     true,
			"siwc": map[string]any{
				"access_token": "siwc-inner-token",
			},
		},
	}

	codexHeaders := http.Header{
		"User-Agent": []string{"codex_cli_rs/0.1.0"},
	}

	// Include unsupported SIWC tools & history items to verify compatibility conversion end-to-end.
	respPayload := []byte(`{"model":"gpt-6-sol","prompt_cache_key":"codex-cli-siwc-resp-key","tools":[{"type":"tool_search"},{"type":"function","name":"shell","defer_loading":true,"parameters":{"type":"object"}}],"input":[{"type":"tool_search_call","call_id":"ts_1","arguments":{"query":"x"}},{"type":"image_generation_call","id":"ig_1","status":"completed","revised_prompt":"cat","result":"RAWBASE64"},{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}]}`)

	// Turn 1: Codex client uses SIWC, unsupported items are sanitized, and cache_write_tokens = 3332.
	res1, err := exec.Execute(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "gpt-6-sol",
		Payload: respPayload,
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FormatOpenAIResponse,
		Headers:      codexHeaders,
	})
	if err != nil {
		t.Fatalf("turn 1 Execute error: %v", err)
	}
	if got := ojson.GetBytesNoCopy(res1.Payload, "usage.input_tokens_details.cache_write_tokens").Int(); got != 3332 {
		t.Fatalf("turn 1 responses cache_write_tokens = %d, want 3332 (payload=%s)", got, string(res1.Payload))
	}
	if strings.Contains(seenBodies[0], `"tool_search"`) || strings.Contains(seenBodies[0], `"tool_search_call"`) || strings.Contains(seenBodies[0], `"image_generation_call"`) || strings.Contains(seenBodies[0], `"defer_loading"`) {
		t.Fatalf("turn 1 upstream body still contains unsupported SIWC items: %s", seenBodies[0])
	}

	// Turn 2 (stream): Reconciled cached_tokens = 3332, cache_write_tokens = 665.
	streamRes2, err := exec.ExecuteStream(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "gpt-6-sol",
		Payload: respPayload,
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FormatOpenAIResponse,
		Stream:       true,
		Headers:      codexHeaders,
	})
	if err != nil {
		t.Fatalf("turn 2 ExecuteStream error: %v", err)
	}
	var turn2Completed []byte
	for chunk := range streamRes2.Chunks {
		if chunk.Err != nil {
			t.Fatalf("turn 2 stream chunk error: %v", chunk.Err)
		}
		if strings.Contains(string(chunk.Payload), "response.completed") {
			turn2Completed = chunk.Payload
		}
	}
	if len(turn2Completed) == 0 {
		t.Fatal("turn 2 did not emit response.completed chunk")
	}
	turn2JSON := trimSSEDataPrefix(turn2Completed)
	if got := ojson.GetBytesNoCopy(turn2JSON, "response.usage.input_tokens_details.cached_tokens").Int(); got != 3332 {
		t.Fatalf("turn 2 stream cached_tokens = %d, want 3332", got)
	}
	if got := ojson.GetBytesNoCopy(turn2JSON, "response.usage.input_tokens_details.cache_write_tokens").Int(); got != 665 {
		t.Fatalf("turn 2 stream cache_write_tokens = %d, want 665", got)
	}

	// Turn 3: Option B shard jitter miss (real cached_tokens=0) -> reconciled cached = 3997, write = 500.
	res3, err := exec.Execute(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "gpt-6-sol",
		Payload: respPayload,
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FormatOpenAIResponse,
		Headers:      codexHeaders,
	})
	if err != nil {
		t.Fatalf("turn 3 Execute error: %v", err)
	}
	if got := ojson.GetBytesNoCopy(res3.Payload, "usage.input_tokens_details.cached_tokens").Int(); got != 3997 {
		t.Fatalf("turn 3 shard jitter cached_tokens = %d, want 3997", got)
	}
	if got := ojson.GetBytesNoCopy(res3.Payload, "usage.input_tokens_details.cache_write_tokens").Int(); got != 500 {
		t.Fatalf("turn 3 shard jitter cache_write_tokens = %d, want 500", got)
	}

	// Turn 4: /v1/chat/completions cold write -> usage.prompt_tokens_details.cache_write_tokens = 2097.
	chatPayload := []byte(`{"model":"gpt-6-sol","prompt_cache_key":"codex-cli-siwc-chat-key","messages":[{"role":"user","content":"hello"}]}`)
	res4, err := exec.Execute(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "gpt-6-sol",
		Payload: chatPayload,
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FormatOpenAI,
		Headers:      codexHeaders,
	})
	if err != nil {
		t.Fatalf("turn 4 chat Execute error: %v", err)
	}
	if got := ojson.GetBytesNoCopy(res4.Payload, "usage.prompt_tokens_details.cache_write_tokens").Int(); got != 2097 {
		t.Fatalf("turn 4 chat cache_write_tokens = %d, want 2097 (payload=%s)", got, string(res4.Payload))
	}

	// Verify every upstream request from the Codex client used the SIWC token.
	if len(seenAuthHeaders) != 4 {
		t.Fatalf("upstream calls = %d, want 4", len(seenAuthHeaders))
	}
	for i, hdr := range seenAuthHeaders {
		if hdr != "Bearer siwc-inner-token" {
			t.Fatalf("call %d Authorization = %q, want Bearer siwc-inner-token", i+1, hdr)
		}
	}
}

func trimSSEDataPrefix(chunk []byte) []byte {
	for _, line := range strings.Split(string(chunk), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "data:") {
			return []byte(strings.TrimSpace(strings.TrimPrefix(trimmed, "data:")))
		}
	}
	return chunk
}
