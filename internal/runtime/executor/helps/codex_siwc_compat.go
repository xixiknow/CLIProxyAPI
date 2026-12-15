package helps

import (
	"fmt"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
)

// SanitizeCodexSIWCPayloadDoc converts or strips Codex request tools and input items
// that OpenAI SIWC (User subscription sharing) rejects with
// subscription_sharing_unsupported_capability, while preserving conversation context
// deterministically for prompt caching.
func SanitizeCodexSIWCPayloadDoc(doc *ojson.Doc) bool {
	if doc == nil || doc.Len() == 0 {
		return false
	}
	modified := false

	if tools := doc.Get("tools"); tools.IsArray() {
		if sanitized, changed, nonEmpty := sanitizeCodexSIWCToolsArray(tools); changed {
			if nonEmpty {
				if errSet := doc.SetRawBytes("tools", sanitized); errSet == nil {
					modified = true
				}
			} else {
				_ = doc.Delete("tools")
				modified = true
			}
		}
	}

	if input := doc.Get("input"); input.IsArray() {
		if sanitized, changed := sanitizeCodexSIWCInputArray(input); changed {
			if errSet := doc.SetRawBytes("input", sanitized); errSet == nil {
				modified = true
			}
		}
	}

	return modified
}

func isCodexSIWCAllowedToolType(toolType string) bool {
	switch strings.ToLower(strings.TrimSpace(toolType)) {
	case "function", "custom", "namespace", "programmatic_tool_calling",
		"image_generation",
		"web_search", "web_search_preview", "web_search_preview_2025_03_11":
		return true
	default:
		return false
	}
}

func sanitizeCodexSIWCToolsArray(tools ojson.Result) ([]byte, bool, bool) {
	items := tools.Array()
	kept := make([]string, 0, len(items))
	changed := false

	for _, tool := range items {
		toolType := strings.ToLower(strings.TrimSpace(tool.Get("type").String()))
		if !isCodexSIWCAllowedToolType(toolType) {
			changed = true
			continue
		}

		rawTool := tool.Raw
		toolModified := false
		var toolDoc *ojson.Doc
		ensureToolDoc := func() *ojson.Doc {
			if toolDoc == nil {
				toolDoc = ojson.NewDocString(rawTool)
			}
			return toolDoc
		}

		if tool.Get("defer_loading").Exists() {
			_ = ensureToolDoc().Delete("defer_loading")
			toolModified = true
		}

		if toolType == "namespace" {
			if nested := tool.Get("tools"); nested.IsArray() {
				if nestedBytes, nestedChanged, nestedNonEmpty := sanitizeCodexSIWCToolsArray(nested); nestedChanged {
					if !nestedNonEmpty {
						changed = true
						continue
					}
					if errSet := ensureToolDoc().SetRawBytes("tools", nestedBytes); errSet == nil {
						toolModified = true
					}
				}
			}
		}

		if toolModified && toolDoc != nil {
			rawTool = toolDoc.String()
			changed = true
		}
		kept = append(kept, rawTool)
	}

	if !changed {
		return nil, false, len(kept) > 0
	}
	return []byte("[" + strings.Join(kept, ",") + "]"), true, len(kept) > 0
}

func sanitizeCodexSIWCInputArray(input ojson.Result) ([]byte, bool) {
	items := input.Array()
	out := make([]string, 0, len(items))
	changed := false

	for _, item := range items {
		itemType := strings.ToLower(strings.TrimSpace(item.Get("type").String()))
		if itemType == "" && item.Get("role").Exists() {
			itemType = "message"
		}

		switch itemType {
		case "message":
			sanitized, itemChanged := sanitizeCodexSIWCMessageItem(item)
			if itemChanged {
				changed = true
				out = append(out, sanitized)
			} else {
				out = append(out, item.Raw)
			}

		case "item_reference",
			"compaction", "compaction_summary",
			"reasoning",
			"web_search_call",
			"function_call", "function_call_output",
			"custom_tool_call", "custom_tool_call_output",
			"programmatic_tool_calling":
			out = append(out, item.Raw)

		case "additional_tools":
			nested := item.Get("tools")
			if nested.IsArray() {
				if nestedBytes, nestedChanged, nestedNonEmpty := sanitizeCodexSIWCToolsArray(nested); nestedChanged {
					changed = true
					if !nestedNonEmpty {
						continue
					}
					itemDoc := ojson.NewDocString(item.Raw)
					if errSet := itemDoc.SetRawBytes("tools", nestedBytes); errSet == nil {
						out = append(out, itemDoc.String())
						continue
					}
				}
			}
			out = append(out, item.Raw)

		case "tool_search_call", "tool_search_output", "compaction_trigger", "configuration_update":
			changed = true
			continue

		default:
			if strings.HasPrefix(itemType, "programmatic_tool_") {
				out = append(out, item.Raw)
				continue
			}
			changed = true
			if degraded := degradeUnsupportedCodexSIWCItem(itemType, item); degraded != "" {
				out = append(out, degraded)
			}
		}
	}

	if !changed {
		return nil, false
	}
	return []byte("[" + strings.Join(out, ",") + "]"), true
}

func sanitizeCodexSIWCMessageItem(item ojson.Result) (string, bool) {
	role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
	changed := false
	var itemDoc *ojson.Doc
	ensureDoc := func() *ojson.Doc {
		if itemDoc == nil {
			itemDoc = ojson.NewDocString(item.Raw)
		}
		return itemDoc
	}

	// OpenAI SIWC rejects role="system" in input messages, but accepts role="developer".
	if role == "system" {
		_ = ensureDoc().Set("role", "developer")
		role = "developer"
		changed = true
	}

	content := item.Get("content")
	if content.IsArray() {
		parts := content.Array()
		keptParts := make([]string, 0, len(parts))
		partsChanged := false
		fallbackPartType := "input_text"
		if role == "assistant" {
			fallbackPartType = "output_text"
		}
		for _, part := range parts {
			partType := strings.ToLower(strings.TrimSpace(part.Get("type").String()))
			switch partType {
			case "input_text", "output_text", "input_image", "input_file", "input_audio", "refusal":
				keptParts = append(keptParts, part.Raw)
			default:
				partsChanged = true
				summary := extractPartFallbackText(partType, part)
				if summary != "" {
					encoded, errMarshal := json.Marshal(map[string]any{
						"type": fallbackPartType,
						"text": summary,
					})
					if errMarshal == nil {
						keptParts = append(keptParts, string(encoded))
					}
				}
			}
		}
		if partsChanged {
			_ = ensureDoc().SetRawBytes("content", []byte("["+strings.Join(keptParts, ",")+"]"))
			changed = true
		}
	}

	if !changed || itemDoc == nil {
		return item.Raw, false
	}
	return itemDoc.String(), true
}

func extractPartFallbackText(partType string, part ojson.Result) string {
	if text := strings.TrimSpace(part.Get("text").String()); text != "" {
		return text
	}
	if partType == "" {
		partType = "unknown"
	}
	return fmt.Sprintf("[historical %s content]", partType)
}

func degradeUnsupportedCodexSIWCItem(itemType string, item ojson.Result) string {
	role := "assistant"
	contentType := "output_text"
	if strings.HasSuffix(itemType, "_output") || strings.HasSuffix(itemType, "_result") || strings.HasSuffix(itemType, "_response") {
		role = "user"
		contentType = "input_text"
	}

	summary := formatUnsupportedCodexSIWCItemSummary(itemType, item)
	if summary == "" {
		return ""
	}
	msg := map[string]any{
		"type": "message",
		"role": role,
		"content": []map[string]any{
			{
				"type": contentType,
				"text": summary,
			},
		},
	}
	raw, errMarshal := json.Marshal(msg)
	if errMarshal != nil {
		return ""
	}
	return string(raw)
}

func formatUnsupportedCodexSIWCItemSummary(itemType string, item ojson.Result) string {
	const maxFieldLen = 4000
	var b strings.Builder
	b.WriteString("[historical ")
	if itemType == "" {
		b.WriteString("item")
	} else {
		b.WriteString(itemType)
	}
	if callID := strings.TrimSpace(item.Get("call_id").String()); callID != "" {
		b.WriteString(" call_id=")
		b.WriteString(callID)
	} else if id := strings.TrimSpace(item.Get("id").String()); id != "" {
		b.WriteString(" id=")
		b.WriteString(id)
	}
	if serverLabel := strings.TrimSpace(item.Get("server_label").String()); serverLabel != "" {
		b.WriteString(" server=")
		b.WriteString(serverLabel)
	}
	if name := strings.TrimSpace(item.Get("name").String()); name != "" {
		b.WriteString(" name=")
		b.WriteString(name)
	}
	if status := strings.TrimSpace(item.Get("status").String()); status != "" {
		b.WriteString(" status=")
		b.WriteString(status)
	}
	b.WriteString("]")

	appendField := func(label, val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		if len(val) > maxFieldLen {
			val = val[:maxFieldLen] + "...(truncated)"
		}
		b.WriteString("\n")
		b.WriteString(label)
		b.WriteString(": ")
		b.WriteString(val)
	}

	// Skip raw base64 image payloads on image_generation_call while retaining metadata.
	if itemType == "image_generation_call" {
		appendField("revised_prompt", item.Get("revised_prompt").String())
		if res := item.Get("result"); res.Exists() && len(res.String()) > 0 {
			b.WriteString("\nresult: [image omitted]")
		}
		return b.String()
	}

	for _, key := range []string{"text", "code", "arguments", "input", "operation", "action", "queries", "output", "error"} {
		v := item.Get(key)
		if !v.Exists() || v.Type == ojson.Null {
			continue
		}
		if v.Type == ojson.String {
			appendField(key, v.String())
		} else {
			appendField(key, v.Raw)
		}
	}
	return b.String()
}
