package codex

import (
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
)

var flatSIWCTokenKeys = []string{
	"client_id",
	"access_token",
	"access",
	"refresh_token",
	"refresh",
	"id_token",
	"scope",
	"scopes",
	"expired",
	"expires_at",
	"expiresAt",
	"earliest_refresh_at",
	"last_refresh",
	"device_id",
	"enabled",
}

func mapTrimmedString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func siwcMapHasTokens(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	for _, k := range []string{"access_token", "access", "refresh_token", "refresh"} {
		if mapTrimmedString(m, k) != "" {
			return true
		}
	}
	return false
}

func isFlatSIWCMetadata(metadata map[string]any) bool {
	if len(metadata) == 0 {
		return false
	}
	if existing, ok := metadata["siwc"].(map[string]any); ok && len(existing) > 0 {
		return false
	}
	if !siwcMapHasTokens(metadata) {
		return false
	}
	rawType := strings.ToLower(mapTrimmedString(metadata, "type"))
	if rawType == "siwc" || rawType == "codex-siwc" {
		return true
	}
	if rawType == "" || rawType == "codex" {
		clientID := mapTrimmedString(metadata, "client_id")
		if strings.HasPrefix(clientID, "oaiapp_") {
			return true
		}
	}
	return false
}

func extractSIWCJWTClaims(siwcMap map[string]any) *JWTClaims {
	if len(siwcMap) == 0 {
		return nil
	}
	for _, key := range []string{"id_token", "access_token", "access"} {
		tok := mapTrimmedString(siwcMap, key)
		if tok == "" {
			continue
		}
		if claims, errParse := ParseJWTToken(tok); errParse == nil && claims != nil {
			return claims
		}
	}
	return nil
}

// NormalizeSIWCOnlyMetadata normalizes SIWC-only credential metadata in place so that
// files containing only SIWC information (nested "siwc" without outer tokens, missing "type",
// or flat SIWC JSON) become valid Codex credentials with use_siwc enabled.
// It returns true if metadata was modified.
func NormalizeSIWCOnlyMetadata(metadata map[string]any) bool {
	if len(metadata) == 0 {
		return false
	}
	changed := false
	rawType := strings.ToLower(mapTrimmedString(metadata, "type"))

	if isFlatSIWCMetadata(metadata) {
		siwcMap := make(map[string]any, len(flatSIWCTokenKeys))
		for _, k := range flatSIWCTokenKeys {
			if val, exists := metadata[k]; exists {
				siwcMap[k] = val
				delete(metadata, k)
			}
		}
		if _, hasEnabled := siwcMap["enabled"]; !hasEnabled {
			siwcMap["enabled"] = true
		}
		metadata["siwc"] = siwcMap
		metadata["type"] = "codex"
		rawType = "codex"
		changed = true
	}

	siwcMap, hasSIWCMap := metadata["siwc"].(map[string]any)
	if !hasSIWCMap || !siwcMapHasTokens(siwcMap) {
		return changed
	}

	if rawType == "" || rawType == "siwc" || rawType == "codex-siwc" {
		metadata["type"] = "codex"
		rawType = "codex"
		changed = true
	}
	if rawType != "codex" {
		return changed
	}

	hasOuter := mapTrimmedString(metadata, "access_token") != "" || mapTrimmedString(metadata, "refresh_token") != ""
	if !hasOuter {
		if _, hasUseSIWC := metadata["use_siwc"]; !hasUseSIWC {
			metadata["use_siwc"] = true
			changed = true
		}
	}

	if claims := extractSIWCJWTClaims(siwcMap); claims != nil {
		if mapTrimmedString(metadata, "email") == "" && strings.TrimSpace(claims.Email) != "" {
			metadata["email"] = strings.TrimSpace(claims.Email)
			changed = true
		}
		if mapTrimmedString(metadata, "account_id") == "" && strings.TrimSpace(claims.CodexAuthInfo.ChatgptAccountID) != "" {
			metadata["account_id"] = strings.TrimSpace(claims.CodexAuthInfo.ChatgptAccountID)
			changed = true
		}
		if mapTrimmedString(metadata, "plan_type") == "" && strings.TrimSpace(claims.CodexAuthInfo.ChatgptPlanType) != "" {
			metadata["plan_type"] = strings.TrimSpace(claims.CodexAuthInfo.ChatgptPlanType)
			changed = true
		}
	}
	return changed
}

// NormalizeSIWCOnlyJSONBytes normalizes an uploaded SIWC-only JSON payload using *ojson.Doc
// while preserving unrelated user fields losslessly.
func NormalizeSIWCOnlyJSONBytes(data []byte) ([]byte, bool) {
	if len(data) == 0 {
		return data, false
	}
	var metadata map[string]any
	if errUnmarshal := json.Unmarshal(data, &metadata); errUnmarshal != nil || len(metadata) == 0 {
		return data, false
	}

	wasFlat := isFlatSIWCMetadata(metadata)
	if !NormalizeSIWCOnlyMetadata(metadata) {
		return data, false
	}

	doc := ojson.NewDoc(data)
	if wasFlat {
		for _, k := range flatSIWCTokenKeys {
			_ = doc.Delete(k)
		}
		if siwcMap, ok := metadata["siwc"].(map[string]any); ok {
			_ = doc.Set("siwc", siwcMap)
		}
	}
	if t := mapTrimmedString(metadata, "type"); t != "" {
		_ = doc.Set("type", t)
	}
	if useSIWC, exists := metadata["use_siwc"]; exists {
		_ = doc.Set("use_siwc", useSIWC)
	}
	for _, key := range []string{"email", "account_id", "plan_type"} {
		if v := mapTrimmedString(metadata, key); v != "" {
			_ = doc.Set(key, v)
		}
	}
	return doc.Bytes(), true
}
