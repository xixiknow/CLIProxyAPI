package codex

import (
	"strings"
	"testing"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
)

func buildTestCodexJWT(email, accountID, planType string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payloadMap := map[string]any{
		"email": email,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
			"chatgpt_plan_type":  planType,
		},
	}
	payloadBytes, _ := json.Marshal(payloadMap)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func TestNormalizeSIWCOnlyJSONBytes(t *testing.T) {
	jwt := buildTestCodexJWT("siwc@example.com", "ws_siwc_1", "team")

	t.Run("nested siwc without type or use_siwc", func(t *testing.T) {
		raw := []byte(`{"siwc":{"client_id":"oaiapp_abc","access_token":"siwc-at","refresh_token":"siwc-rt","id_token":"` + jwt + `"},"note":"keep-me"}`)
		out, changed := NormalizeSIWCOnlyJSONBytes(raw)
		if !changed {
			t.Fatal("expected normalization change")
		}
		var doc map[string]any
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		if doc["type"] != "codex" || doc["use_siwc"] != true || doc["email"] != "siwc@example.com" || doc["account_id"] != "ws_siwc_1" || doc["plan_type"] != "team" || doc["note"] != "keep-me" {
			t.Fatalf("unexpected normalized doc: %#v", doc)
		}
	})

	t.Run("flat siwc json with oaiapp client_id", func(t *testing.T) {
		raw := []byte(`{"client_id":"oaiapp_flat123","access_token":"siwc-flat-at","refresh_token":"siwc-flat-rt","id_token":"` + jwt + `"}`)
		out, changed := NormalizeSIWCOnlyJSONBytes(raw)
		if !changed {
			t.Fatal("expected normalization change for flat SIWC JSON")
		}
		var doc map[string]any
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		if doc["type"] != "codex" || doc["use_siwc"] != true {
			t.Fatalf("expected type=codex use_siwc=true, got %#v", doc)
		}
		if _, hasOuter := doc["access_token"]; hasOuter {
			t.Fatalf("expected top-level access_token removed after wrapping into siwc: %#v", doc)
		}
		siwcMap, _ := doc["siwc"].(map[string]any)
		if siwcMap["client_id"] != "oaiapp_flat123" || siwcMap["access_token"] != "siwc-flat-at" || siwcMap["refresh_token"] != "siwc-flat-rt" {
			t.Fatalf("unexpected wrapped siwc section: %#v", siwcMap)
		}
	})

	t.Run("explicit use_siwc false is respected", func(t *testing.T) {
		raw := []byte(`{"type":"codex","use_siwc":false,"siwc":{"client_id":"oaiapp_abc","access_token":"siwc-at","refresh_token":"siwc-rt"}}`)
		out, _ := NormalizeSIWCOnlyJSONBytes(raw)
		if strings.Contains(string(out), `"use_siwc":true`) {
			t.Fatalf("explicit use_siwc=false must not be overwritten: %s", string(out))
		}
	})

	t.Run("regular codex json untouched", func(t *testing.T) {
		raw := []byte(`{"type":"codex","access_token":"outer-at","refresh_token":"outer-rt","email":"a@b.com"}`)
		out, changed := NormalizeSIWCOnlyJSONBytes(raw)
		if changed || string(out) != string(raw) {
			t.Fatalf("regular codex json should not change: changed=%v out=%s", changed, string(out))
		}
	})
}
