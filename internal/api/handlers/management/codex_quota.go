package management

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

var (
	codexWhamUsageURL        = "https://chatgpt.com/backend-api/wham/usage"
	codexWhamResetCreditsURL = "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits"
	codexWhamResetConsumeURL = "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits/consume"
)

const (
	codexWhamBetaHeader       = "codex-1"
	codexWhamOriginatorHeader = "codex_cli_rs"
	codexWhamUserAgent        = "codex-tui/0.149.1 (Mac OS 26.5.2; arm64)"
)

func (h *Handler) lookupCodexQuotaTarget(c *gin.Context) (*coreauth.Auth, bool) {
	if h == nil || h.authManager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth manager unavailable"})
		return nil, false
	}
	targetName := firstNonEmpty(strings.TrimSpace(c.Query("name")), strings.TrimSpace(c.Query("auth_id")))
	targetAuthIndex := strings.TrimSpace(c.Query("auth_index"))
	if c.Request != nil && c.Request.Body != nil {
		rawBody, errRead := io.ReadAll(c.Request.Body)
		if errRead != nil {
			c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
			return nil, false
		}
		if len(bytes.TrimSpace(rawBody)) > 0 {
			var body struct {
				Name      string `json:"name"`
				AuthID    string `json:"auth_id"`
				AuthIndex string `json:"auth_index"`
			}
			if errUnmarshal := json.Unmarshal(rawBody, &body); errUnmarshal != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
				return nil, false
			}
			if targetName == "" {
				targetName = firstNonEmpty(strings.TrimSpace(body.Name), strings.TrimSpace(body.AuthID))
			}
			if targetAuthIndex == "" {
				targetAuthIndex = strings.TrimSpace(body.AuthIndex)
			}
		}
	}
	if targetName == "" && targetAuthIndex == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name or auth_index is required"})
		return nil, false
	}
	targetAuth, ok := h.lookupAuthFile(targetName, targetAuthIndex)
	if !ok || targetAuth == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "auth file not found"})
		return nil, false
	}
	if !strings.EqualFold(strings.TrimSpace(targetAuth.Provider), "codex") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only codex credentials support this operation"})
		return nil, false
	}
	return targetAuth, true
}

func codexAccountIDForQuota(auth *coreauth.Auth) string {
	if auth == nil || auth.Metadata == nil {
		return ""
	}
	if acct, ok := auth.Metadata["account_id"].(string); ok && strings.TrimSpace(acct) != "" {
		return strings.TrimSpace(acct)
	}
	if idTok, ok := auth.Metadata["id_token"].(string); ok && strings.TrimSpace(idTok) != "" {
		if claims, err := codex.ParseJWTToken(strings.TrimSpace(idTok)); err == nil && claims != nil {
			if acct := strings.TrimSpace(claims.CodexAuthInfo.ChatgptAccountID); acct != "" {
				return acct
			}
		}
	}
	return ""
}

func (h *Handler) doCodexWhamRequest(ctx context.Context, auth *coreauth.Auth, method, targetURL string, body []byte) (int, []byte, error) {
	accessToken := strings.TrimSpace(tokenValueForAuth(auth))
	if accessToken == "" {
		return 0, nil, fmt.Errorf("missing codex access token")
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, errReq := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if errReq != nil {
		return 0, nil, errReq
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", codexWhamUserAgent)
	req.Header.Set("Openai-Beta", codexWhamBetaHeader)
	req.Header.Set("Originator", codexWhamOriginatorHeader)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if acct := codexAccountIDForQuota(auth); acct != "" {
		req.Header.Set("Chatgpt-Account-Id", acct)
	}

	httpClient := &http.Client{
		Transport: h.apiCallTransport(auth, ""),
	}
	resp, errDo := httpClient.Do(req)
	if errDo != nil {
		return 0, nil, errDo
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.Errorf("codex quota response close error: %v", errClose)
		}
	}()
	respBody, errRead := io.ReadAll(resp.Body)
	if errRead != nil {
		return resp.StatusCode, nil, errRead
	}
	return resp.StatusCode, respBody, nil
}

// RefreshCodexQuotaV8 fetches live /wham/usage and /wham/rate-limit-reset-credits for one Codex credential,
// persists the result into the server-side quota snapshot cache, and returns the updated credential view.
func (h *Handler) RefreshCodexQuotaV8(c *gin.Context) {
	targetAuth, ok := h.lookupCodexQuotaTarget(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	now := time.Now().UTC()

	usageStatus, usageBody, errUsage := h.doCodexWhamRequest(ctx, targetAuth, http.MethodGet, codexWhamUsageURL, nil)
	if errUsage != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": fmt.Sprintf("failed to query upstream usage: %v", errUsage)})
		return
	}
	if usageStatus < 200 || usageStatus >= 300 {
		c.JSON(http.StatusBadGateway, gin.H{
			"error":           fmt.Sprintf("upstream usage returned status %d", usageStatus),
			"upstream_status": usageStatus,
		})
		return
	}

	snap := parseCodexWhamUsageSnapshot(usageBody, now)
	if snap == nil {
		snap = &coreauth.CodexQuotaSnapshot{
			Source:    "wham_usage",
			FetchedAt: now.Format(time.RFC3339),
		}
	}

	var resetWarning string
	resetStatus, resetBody, errReset := h.doCodexWhamRequest(ctx, targetAuth, http.MethodGet, codexWhamResetCreditsURL, nil)
	if errReset != nil {
		resetWarning = fmt.Sprintf("reset_credits_query_failed: %v", errReset)
	} else if resetStatus >= 200 && resetStatus < 300 {
		snap.ResetCredits = parseCodexResetCreditsBody(resetBody, now)
	} else if resetStatus != http.StatusNotFound {
		resetWarning = fmt.Sprintf("reset_credits_status_%d", resetStatus)
	}

	h.authManager.SetCodexQuotaSnapshot(targetAuth.ID, snap)
	entry := h.buildAuthFileEntry(targetAuth, authFileQuotaContext{v8: true})
	resp := gin.H{
		"status":         "ok",
		"quota_snapshot": snap,
		"credential":     entry,
	}
	if resetWarning != "" {
		resp["warning"] = resetWarning
	}
	c.JSON(http.StatusOK, resp)
}

// ConsumeCodexResetCreditV8 redeems one ChatGPT rate-limit reset voucher for a Codex credential,
// resets its local cooldown state, and best-effort refreshes the cached quota snapshot.
func (h *Handler) ConsumeCodexResetCreditV8(c *gin.Context) {
	targetAuth, ok := h.lookupCodexQuotaTarget(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	now := time.Now().UTC()

	consumeStatus, consumeBody, errConsume := h.doCodexWhamRequest(ctx, targetAuth, http.MethodPost, codexWhamResetConsumeURL, []byte(`{}`))
	if errConsume != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": fmt.Sprintf("failed to consume reset credit: %v", errConsume)})
		return
	}
	if consumeStatus < 200 || consumeStatus >= 300 {
		msg := strings.TrimSpace(string(consumeBody))
		if len(msg) > 240 {
			msg = msg[:240]
		}
		if msg == "" {
			msg = fmt.Sprintf("upstream reset consume returned status %d", consumeStatus)
		}
		c.JSON(http.StatusBadGateway, gin.H{
			"error":           msg,
			"upstream_status": consumeStatus,
		})
		return
	}

	// Clear any active cooldown on this credential so traffic can resume immediately.
	if _, _, errReset := h.authManager.ResetQuota(ctx, targetAuth.ID); errReset != nil {
		log.WithError(errReset).Warnf("codex reset credit: reset quota cooldown for %s failed", targetAuth.ID)
	}

	var snap *coreauth.CodexQuotaSnapshot
	warning := ""
	usageStatus, usageBody, errUsage := h.doCodexWhamRequest(ctx, targetAuth, http.MethodGet, codexWhamUsageURL, nil)
	if errUsage == nil && usageStatus >= 200 && usageStatus < 300 {
		snap = parseCodexWhamUsageSnapshot(usageBody, now)
		if snap != nil {
			if resetStatus, resetBody, errReset := h.doCodexWhamRequest(ctx, targetAuth, http.MethodGet, codexWhamResetCreditsURL, nil); errReset == nil && resetStatus >= 200 && resetStatus < 300 {
				snap.ResetCredits = parseCodexResetCreditsBody(resetBody, now)
			}
			h.authManager.SetCodexQuotaSnapshot(targetAuth.ID, snap)
		}
	} else {
		warning = "reset_credit_cache_refresh_failed"
	}

	entry := h.buildAuthFileEntry(targetAuth, authFileQuotaContext{v8: true})
	resp := gin.H{
		"status":         "ok",
		"quota_snapshot": snap,
		"credential":     entry,
	}
	if warning != "" {
		resp["warning"] = warning
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) observeCodexWhamUsageBody(authID string, body []byte) {
	if h == nil || h.authManager == nil || strings.TrimSpace(authID) == "" || len(body) == 0 {
		return
	}
	if snap := parseCodexWhamUsageSnapshot(body, time.Now().UTC()); snap != nil {
		h.authManager.SetCodexQuotaSnapshot(authID, snap)
	}
}

func parseCodexWhamUsageSnapshot(body []byte, now time.Time) *coreauth.CodexQuotaSnapshot {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	var raw map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return nil
	}
	nowISO := now.UTC().Format(time.RFC3339)

	plan := firstNonEmpty(stringVal(raw["plan_type"]), stringVal(raw["planType"]))
	rl, _ := raw["rate_limit"].(map[string]any)
	if rl == nil {
		rl, _ = raw["rateLimit"].(map[string]any)
	}
	var primary, secondary *coreauth.CodexWindowSnapshot
	if rl != nil {
		pw, _ := rl["primary_window"].(map[string]any)
		if pw == nil {
			pw, _ = rl["primaryWindow"].(map[string]any)
		}
		sw, _ := rl["secondary_window"].(map[string]any)
		if sw == nil {
			sw, _ = rl["secondaryWindow"].(map[string]any)
		}
		primary = parseWhamWindow(pw, "5h", now)
		secondary = parseWhamWindow(sw, "7d", now)
	}

	var credits *coreauth.CodexCreditsSnapshot
	if rawCredits, ok := raw["credits"].(map[string]any); ok && rawCredits != nil {
		hasCredits, hasOK := boolVal(rawCredits["has_credits"])
		if !hasOK {
			hasCredits, hasOK = boolVal(rawCredits["hasCredits"])
		}
		unlimited, unlimOK := boolVal(rawCredits["unlimited"])
		balance := stringVal(rawCredits["balance"])
		if hasOK || unlimOK || balance != "" {
			credits = &coreauth.CodexCreditsSnapshot{
				HasCredits: hasCredits,
				Unlimited:  unlimited,
				Balance:    balance,
				FetchedAt:  nowISO,
			}
		}
	}

	if plan == "" && primary == nil && secondary == nil && credits == nil {
		return nil
	}
	return &coreauth.CodexQuotaSnapshot{
		PlanType:  plan,
		Primary:   primary,
		Secondary: secondary,
		Credits:   credits,
		Source:    "wham_usage",
		FetchedAt: nowISO,
	}
}

func parseWhamWindow(raw map[string]any, defaultID string, now time.Time) *coreauth.CodexWindowSnapshot {
	if len(raw) == 0 {
		return nil
	}
	w := &coreauth.CodexWindowSnapshot{ID: defaultID}
	if pct, ok := floatVal(raw["used_percent"]); ok {
		clamped := clampPercent(pct)
		w.UsedPercent = &clamped
	} else if pct, ok := floatVal(raw["usedPercent"]); ok {
		clamped := clampPercent(pct)
		w.UsedPercent = &clamped
	}
	if sec, ok := int64Val(raw["limit_window_seconds"]); ok && sec > 0 {
		mins := int((sec + 30) / 60)
		w.WindowMinutes = &mins
	} else if sec, ok := int64Val(raw["limitWindowSeconds"]); ok && sec > 0 {
		mins := int((sec + 30) / 60)
		w.WindowMinutes = &mins
	}
	if after, ok := int64Val(raw["reset_after_seconds"]); ok && after >= 0 {
		w.ResetAfterSeconds = &after
	} else if after, ok := int64Val(raw["resetAfterSeconds"]); ok && after >= 0 {
		w.ResetAfterSeconds = &after
	}
	if resetAt := parseResetAtField(raw["reset_at"], raw["resetAt"], w.ResetAfterSeconds, now); resetAt != "" {
		w.ResetAt = resetAt
	}
	if w.UsedPercent == nil && w.WindowMinutes == nil && w.ResetAt == "" {
		return nil
	}
	return w
}

func parseCodexResetCreditsBody(body []byte, now time.Time) *coreauth.CodexResetCreditsSnapshot {
	nowISO := now.UTC().Format(time.RFC3339)
	snap := &coreauth.CodexResetCreditsSnapshot{FetchedAt: nowISO}
	if len(bytes.TrimSpace(body)) == 0 {
		return snap
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil || decoded == nil {
		return snap
	}

	var rows []any
	counted := -1
	switch v := decoded.(type) {
	case []any:
		rows = v
	case map[string]any:
		for _, key := range []string{"credits", "rate_limit_reset_credits", "items", "data"} {
			if list, ok := v[key].([]any); ok {
				rows = list
				break
			}
		}
		if c, ok := int64Val(v["available_count"]); ok && c >= 0 {
			counted = int(c)
		} else if c, ok := int64Val(v["availableCount"]); ok && c >= 0 {
			counted = int(c)
		}
	}

	items := make([]coreauth.CodexResetCreditItem, 0, len(rows))
	validCount := 0
	for _, entry := range rows {
		m, ok := entry.(map[string]any)
		if !ok || m == nil {
			continue
		}
		resetType := strings.ToLower(firstNonEmpty(stringVal(m["reset_type"]), stringVal(m["resetType"])))
		if resetType != "" && resetType != "codex_rate_limits" {
			continue
		}
		status := strings.ToLower(stringVal(m["status"]))
		if status != "" && status != "available" {
			continue
		}
		validCount++
		exp := firstNonEmpty(stringVal(m["expires_at"]), stringVal(m["expiresAt"]))
		if exp != "" {
			items = append(items, coreauth.CodexResetCreditItem{ExpiresAt: exp})
		}
	}
	if counted >= 0 {
		snap.AvailableCount = counted
	} else {
		snap.AvailableCount = validCount
	}
	snap.Credits = items
	return snap
}

func parseResetAtField(primaryRaw, camelRaw any, resetAfter *int64, now time.Time) string {
	for _, candidate := range []any{primaryRaw, camelRaw} {
		if candidate == nil {
			continue
		}
		if unix, ok := int64Val(candidate); ok && unix > 0 {
			if unix >= 1_000_000_000_000 {
				return time.UnixMilli(unix).UTC().Format(time.RFC3339)
			}
			return time.Unix(unix, 0).UTC().Format(time.RFC3339)
		}
		if s := stringVal(candidate); s != "" {
			if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return ts.UTC().Format(time.RFC3339)
			}
			if ts, err := time.Parse(time.RFC3339, s); err == nil {
				return ts.UTC().Format(time.RFC3339)
			}
			return s
		}
	}
	if resetAfter != nil && *resetAfter >= 0 {
		return now.UTC().Add(time.Duration(*resetAfter) * time.Second).Format(time.RFC3339)
	}
	return ""
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func stringVal(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return strings.TrimSpace(v.String())
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	default:
		return ""
	}
}

func boolVal(raw any) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		return b, err == nil
	default:
		return false, false
	}
}

func floatVal(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func int64Val(raw any) (int64, bool) {
	switch v := raw.(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case float64:
		return int64(v), true
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, true
		}
		if f, err := v.Float64(); err == nil {
			return int64(f), true
		}
		return 0, false
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return i, true
		}
		return 0, false
	default:
		return 0, false
	}
}
