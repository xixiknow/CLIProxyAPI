package helps

import (
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestSanitizeCodexSIWCPayloadDoc_ToolsAndInputs(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-6-sol",
		"tools": [
			{"type": "tool_search", "execution": "client"},
			{"type": "tool_search"},
			{"type": "code_interpreter"},
			{"type": "function", "name": "shell_command", "defer_loading": true, "parameters": {"type": "object"}},
			{"type": "custom", "name": "apply_patch", "description": "patch"},
			{"type": "web_search"},
			{"type": "namespace", "name": "mcp", "description": "mcp tools", "tools": [
				{"type": "tool_search"},
				{"type": "function", "name": "read_doc", "defer_loading": true, "parameters": {"type": "object"}}
			]},
			{"type": "namespace", "name": "empty_ns", "description": "only unsupported", "tools": [
				{"type": "tool_search"}
			]}
		],
		"input": [
			{"type": "message", "role": "system", "content": [{"type": "input_text", "text": "sys prompt"}]},
			{"type": "message", "role": "developer", "content": [{"type": "input_text", "text": "dev prompt"}]},
			{"type": "additional_tools", "role": "developer", "tools": [
				{"type": "tool_search"},
				{"type": "function", "name": "extra_fn", "defer_loading": true, "parameters": {"type": "object"}}
			]},
			{"type": "additional_tools", "role": "developer", "tools": [{"type": "tool_search"}]},
			{"type": "tool_search_call", "call_id": "ts_1", "execution": "client", "arguments": {"query": "doc"}},
			{"type": "tool_search_output", "call_id": "ts_1", "execution": "client", "tools": []},
			{"type": "image_generation_call", "id": "ig_1", "status": "completed", "revised_prompt": "a cat", "result": "BASE64DATA"},
			{"type": "apply_patch_call", "call_id": "ap_1", "status": "completed", "operation": {"type": "delete_file", "path": "a.txt"}},
			{"type": "apply_patch_call_output", "call_id": "ap_1", "status": "completed", "output": "deleted"},
			{"type": "function_call", "call_id": "fc_1", "name": "shell_command", "arguments": "{}"},
			{"type": "function_call_output", "call_id": "fc_1", "output": "ok"},
			{"type": "reasoning", "id": "rs_1", "summary": []},
			{"type": "compaction_trigger"}
		]
	}`)

	doc := ojson.NewDoc(raw)
	if !SanitizeCodexSIWCPayloadDoc(doc) {
		t.Fatal("expected SanitizeCodexSIWCPayloadDoc to report changes")
	}
	out := doc.Bytes()

	// Check tools: only function, custom, web_search, and non-empty namespace remain; defer_loading stripped.
	tools := ojson.GetBytesNoCopy(out, "tools").Array()
	if len(tools) != 4 {
		t.Fatalf("tools len = %d, want 4; tools=%s", len(tools), ojson.GetBytesNoCopy(out, "tools").Raw)
	}
	if tools[0].Get("type").String() != "function" || tools[0].Get("defer_loading").Exists() {
		t.Fatalf("unexpected tools[0]: %s", tools[0].Raw)
	}
	if tools[3].Get("type").String() != "namespace" || len(tools[3].Get("tools").Array()) != 1 || tools[3].Get("tools.0.defer_loading").Exists() {
		t.Fatalf("unexpected namespace tool: %s", tools[3].Raw)
	}

	// Check input items.
	input := ojson.GetBytesNoCopy(out, "input").Array()
	// Expected kept/degraded items:
	// 0: system -> developer message
	// 1: developer message
	// 2: non-empty additional_tools (with tool_search & defer_loading stripped)
	// (empty additional_tools dropped, tool_search_call/output dropped, compaction_trigger dropped)
	// 3: degraded image_generation_call (assistant message, no BASE64DATA)
	// 4: degraded apply_patch_call (assistant message)
	// 5: degraded apply_patch_call_output (user message)
	// 6: function_call
	// 7: function_call_output
	// 8: reasoning
	if len(input) != 9 {
		t.Fatalf("input len = %d, want 9; input=%s", len(input), ojson.GetBytesNoCopy(out, "input").Raw)
	}
	if input[0].Get("role").String() != "developer" {
		t.Fatalf("input[0].role = %q, want developer", input[0].Get("role").String())
	}
	if input[2].Get("type").String() != "additional_tools" || len(input[2].Get("tools").Array()) != 1 || input[2].Get("tools.0.defer_loading").Exists() {
		t.Fatalf("unexpected additional_tools: %s", input[2].Raw)
	}
	if input[3].Get("type").String() != "message" || input[3].Get("role").String() != "assistant" {
		t.Fatalf("unexpected degraded image_generation_call: %s", input[3].Raw)
	}
	if strings.Contains(input[3].Raw, "BASE64DATA") || !strings.Contains(input[3].Raw, "a cat") {
		t.Fatalf("image_generation_call degradation should omit base64 and retain prompt: %s", input[3].Raw)
	}
	if input[4].Get("type").String() != "message" || input[4].Get("role").String() != "assistant" {
		t.Fatalf("unexpected degraded apply_patch_call: %s", input[4].Raw)
	}
	if input[5].Get("type").String() != "message" || input[5].Get("role").String() != "user" {
		t.Fatalf("unexpected degraded apply_patch_call_output: %s", input[5].Raw)
	}
	if input[6].Get("type").String() != "function_call" || input[7].Get("type").String() != "function_call_output" || input[8].Get("type").String() != "reasoning" {
		t.Fatalf("whitelisted items unexpectedly altered: %s, %s, %s", input[6].Raw, input[7].Raw, input[8].Raw)
	}
}

func TestSanitizeCodexSIWCPayloadDoc_CleanPayloadUnchanged(t *testing.T) {
	raw := []byte(`{"model":"gpt-6-sol","tools":[{"type":"function","name":"ping","parameters":{"type":"object"}}],"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`)
	doc := ojson.NewDoc(raw)
	if SanitizeCodexSIWCPayloadDoc(doc) {
		t.Fatal("expected clean SIWC payload to report no modifications")
	}
}
