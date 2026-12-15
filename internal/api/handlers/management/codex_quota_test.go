package management

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/usageledger"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func makeCodexIDTokenForTest(t *testing.T, plan, acctID, activeUntil, orgTitle string) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := map[string]any{
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id":                acctID,
			"chatgpt_plan_type":                 plan,
			"chatgpt_subscription_active_until": activeUntil,
			"organizations": []map[string]any{
				{
					"id":         "org_123",
					"title":      orgTitle,
					"role":       "owner",
					"is_default": true,
				},
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal jwt: %v", err)
	}
	return hdr + "." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
}

func TestRefreshAndConsumeCodexQuotaV8(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var consumed int
	var lastRedeemRequestID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer codex-access-1" {
			t.Errorf("Authorization = %q, want Bearer codex-access-1", got)
		}
		if got := r.Header.Get("Chatgpt-Account-Id"); got != "acct_42" {
			t.Errorf("Chatgpt-Account-Id = %q, want acct_42", got)
		}
		if got := r.Header.Get("Originator"); got != "Codex Desktop" {
			t.Errorf("Originator = %q, want Codex Desktop", got)
		}
		if got := r.Header.Get("Openai-Beta"); got != "codex-1" {
			t.Errorf("Openai-Beta = %q, want codex-1", got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/usage":
			_, _ = w.Write([]byte(`{
				"plan_type": "pro",
				"rate_limit": {
					"primary_window": {"used_percent": 25, "limit_window_seconds": 18000, "reset_after_seconds": 3600},
					"secondary_window": {"used_percent": 40, "limit_window_seconds": 604800, "reset_after_seconds": 86400}
				},
				"credits": {"has_credits": true, "unlimited": false, "balance": "19.50"}
			}`))
		case "/reset-credits":
			if consumed == 0 {
				_, _ = w.Write([]byte(`{"available_count": 2, "credits": [{"expires_at": "2026-07-01T00:00:00Z"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"available_count": 1, "credits": [{"expires_at": "2026-07-01T00:00:00Z"}]}`))
			}
		case "/reset-consume":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			rawBody, _ := io.ReadAll(r.Body)
			var payload map[string]any
			if err := json.Unmarshal(rawBody, &payload); err != nil {
				t.Errorf("invalid consume JSON body: %v (%s)", err, string(rawBody))
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			rid, _ := payload["redeem_request_id"].(string)
			if strings.TrimSpace(rid) == "" {
				t.Errorf("missing redeem_request_id in consume body: %s", string(rawBody))
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			lastRedeemRequestID = rid
			consumed++
			_, _ = w.Write([]byte(`{"code":"ok","windows_reset":2}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origUsage := codexWhamUsageURL
	origReset := codexWhamResetCreditsURL
	origConsume := codexWhamResetConsumeURL
	codexWhamUsageURL = srv.URL + "/usage"
	codexWhamResetCreditsURL = srv.URL + "/reset-credits"
	codexWhamResetConsumeURL = srv.URL + "/reset-consume"
	t.Cleanup(func() {
		codexWhamUsageURL = origUsage
		codexWhamResetCreditsURL = origReset
		codexWhamResetConsumeURL = origConsume
	})

	store := &memoryAuthStore{}
	mgr := coreauth.NewManager(store, nil, nil)
	record := &coreauth.Auth{
		ID:       "codex-pro.json",
		FileName: "codex-pro.json",
		Provider: "codex",
		Metadata: map[string]any{
			"type":         "codex",
			"access_token": "codex-access-1",
			"account_id":   "acct_42",
		},
		Quota: coreauth.QuotaState{
			Exceeded:      true,
			NextRecoverAt: time.Now().Add(10 * time.Minute),
		},
	}
	if _, err := mgr.Register(context.Background(), record); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, mgr)

	// 1. RefreshCodexQuotaV8 populates server-side snapshot cache.
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v8/management/credentials/codex-quota/refresh", strings.NewReader(`{"name":"codex-pro.json"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.RefreshCodexQuotaV8(c)

	if rec.Code != http.StatusOK {
		t.Fatalf("RefreshCodexQuotaV8 status = %d body=%s", rec.Code, rec.Body.String())
	}
	snap := mgr.CodexQuotaSnapshot("codex-pro.json")
	if snap == nil || snap.PlanType != "pro" || snap.Credits == nil || snap.Credits.Balance != "19.50" {
		t.Fatalf("unexpected cached snapshot: %+v", snap)
	}
	if snap.ResetCredits == nil || snap.ResetCredits.AvailableCount != 2 {
		t.Fatalf("unexpected reset credits: %+v", snap.ResetCredits)
	}

	// 2. ConsumeCodexResetCreditV8 redeems 1 voucher, clears cooldown, and refreshes cache.
	rec2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(rec2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/v8/management/credentials/codex-quota/reset", strings.NewReader(`{"name":"codex-pro.json"}`))
	c2.Request.Header.Set("Content-Type", "application/json")
	h.ConsumeCodexResetCreditV8(c2)

	if rec2.Code != http.StatusOK {
		t.Fatalf("ConsumeCodexResetCreditV8 status = %d body=%s", rec2.Code, rec2.Body.String())
	}
	if consumed != 1 {
		t.Fatalf("consumed = %d, want 1", consumed)
	}
	if len(lastRedeemRequestID) < 32 {
		t.Fatalf("expected UUID redeem_request_id, got %q", lastRedeemRequestID)
	}
	snapAfter := mgr.CodexQuotaSnapshot("codex-pro.json")
	if snapAfter == nil || snapAfter.ResetCredits == nil || snapAfter.ResetCredits.AvailableCount != 1 {
		t.Fatalf("expected refreshed available_count=1, got %+v", snapAfter)
	}
	updated, ok := mgr.GetByID("codex-pro.json")
	if !ok || updated == nil || updated.Quota.Exceeded {
		t.Fatalf("expected local quota cooldown to be reset after consume, got %+v", updated)
	}
}

func TestPatchAuthFileFields_SchedulingAndSubscriptionOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &memoryAuthStore{}
	mgr := coreauth.NewManager(store, nil, nil)
	record := &coreauth.Auth{
		ID:       "codex-sched.json",
		FileName: "codex-sched.json",
		Provider: "codex",
		Attributes: map[string]string{
			"path": "/tmp/codex-sched.json",
		},
		Metadata: map[string]any{
			"type": "codex",
		},
	}
	if _, err := mgr.Register(context.Background(), record); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, mgr)

	// Valid patch setting scheduling caps, active_hours, and subscription_expires_at.
	body := `{
		"name": "codex-sched.json",
		"max_concurrency": 4,
		"max_rpm": 30,
		"active_hours": {"start": "08:00", "end": "22:30", "timezone": "Asia/Shanghai"},
		"subscription_expires_at": "2026-12-31"
	}`
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPatch, "/v8/management/credentials/fields", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h.PatchAuthFileFields(c)

	if rec.Code != http.StatusOK {
		t.Fatalf("PatchAuthFileFields status = %d body=%s", rec.Code, rec.Body.String())
	}
	got, ok := mgr.GetByID("codex-sched.json")
	if !ok || got == nil {
		t.Fatal("credential not found after patch")
	}
	if coreauth.AuthMaxConcurrency(got) != 4 {
		t.Fatalf("AuthMaxConcurrency = %d, want 4", coreauth.AuthMaxConcurrency(got))
	}
	if coreauth.AuthMaxRPM(got) != 30 {
		t.Fatalf("AuthMaxRPM = %d, want 30", coreauth.AuthMaxRPM(got))
	}
	ah, okAH := coreauth.AuthActiveHours(got)
	if !okAH || ah == nil || ah.Start != "08:00" || ah.End != "22:30" || ah.Timezone != "Asia/Shanghai" {
		t.Fatalf("AuthActiveHours = %+v, want 08:00-22:30 Asia/Shanghai", ah)
	}
	subExp, subSrc := coreauth.AuthSubscriptionExpiresAt(got)
	if subSrc != "manual" || subExp != "2026-12-31T00:00:00Z" {
		t.Fatalf("AuthSubscriptionExpiresAt = (%q, %q), want (2026-12-31T00:00:00Z, manual)", subExp, subSrc)
	}

	// Invalid active_hours timezone should be rejected with 400.
	recBad := httptest.NewRecorder()
	cBad, _ := gin.CreateTestContext(recBad)
	cBad.Request = httptest.NewRequest(http.MethodPatch, "/v8/management/credentials/fields", strings.NewReader(`{"name":"codex-sched.json","active_hours":{"start":"08:00","end":"20:00","timezone":"No/Such_TZ"}}`))
	cBad.Request.Header.Set("Content-Type", "application/json")
	h.PatchAuthFileFields(cBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid timezone, got %d body=%s", recBad.Code, recBad.Body.String())
	}
}

func TestBuildAuthFileEntry_V8ExtendedFieldsAndSanitizedProxy(t *testing.T) {
	store := &memoryAuthStore{}
	mgr := coreauth.NewManager(store, nil, nil)
	ledger := usageledger.New(usageledger.DefaultFilePath(t.TempDir()), nil)
	usageledger.SetGlobal(ledger)
	t.Cleanup(func() {
		usageledger.SetGlobal(nil)
		ledger.Close()
	})

	idToken := makeCodexIDTokenForTest(t, "business", "acct_org", "2026-10-01T00:00:00Z", "Acme Corp")
	record := &coreauth.Auth{
		ID:       "codex-v8.json",
		FileName: "codex-v8.json",
		Provider: "codex",
		Prefix:   "vip/",
		ProxyURL: "socks5://secretuser:secretpass@10.0.0.5:1080",
		Attributes: map[string]string{
			"path": "/tmp/codex-v8.json",
		},
		Metadata: map[string]any{
			"type":            "codex",
			"id_token":        idToken,
			"max_concurrency": 3,
			"max_rpm":         20,
			"active_hours": map[string]any{
				"start":    "00:00",
				"end":      "23:59",
				"timezone": "UTC",
			},
		},
	}
	if _, err := mgr.Register(context.Background(), record); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, mgr)

	// v8 view includes extended fields and strips proxy credentials.
	v8Entry := h.buildAuthFileEntry(record, authFileQuotaContext{v8: true})
	if v8Entry["proxy_label"] != "socks5://10.0.0.5:1080" {
		t.Fatalf("proxy_label = %v, want sanitized socks5://10.0.0.5:1080", v8Entry["proxy_label"])
	}
	if strings.Contains(v8Entry["proxy_label"].(string), "secretpass") {
		t.Fatal("proxy_label must NEVER leak proxy credentials")
	}
	if v8Entry["prefix"] != "vip/" {
		t.Fatalf("prefix = %v, want vip/", v8Entry["prefix"])
	}
	if v8Entry["subscription_expires_at"] != "2026-10-01T00:00:00Z" || v8Entry["subscription_expires_source"] != "oauth" {
		t.Fatalf("subscription_expires_at=%v source=%v", v8Entry["subscription_expires_at"], v8Entry["subscription_expires_source"])
	}
	if v8Entry["max_concurrency"] != 3 || v8Entry["max_rpm"] != 20 {
		t.Fatalf("limits = (%v, %v), want (3, 20)", v8Entry["max_concurrency"], v8Entry["max_rpm"])
	}
	if idClaims, ok := v8Entry["id_token"].(gin.H); !ok || idClaims["organization_title"] != "Acme Corp" || idClaims["workspace_kind"] != "organization" {
		t.Fatalf("unexpected id_token claims: %+v", v8Entry["id_token"])
	}

	// Deprecated v0 view must NOT include v8-only extended keys.
	v0Entry := h.buildAuthFileEntry(record, authFileQuotaContext{v8: false})
	for _, forbidden := range []string{"proxy_label", "subscription_expires_at", "max_concurrency", "max_rpm", "active_hours", "codex_quota", "usage_summary"} {
		if _, exists := v0Entry[forbidden]; exists {
			t.Fatalf("deprecated v0 entry unexpectedly contains v8-only key %q", forbidden)
		}
	}
}

func TestConsumeCodexResetCreditV8_NeverReturns502OnUpstreamError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"No eligible rate limit to reset"}`))
	}))
	defer srv.Close()

	origConsume := codexWhamResetConsumeURL
	codexWhamResetConsumeURL = srv.URL + "/reset-consume"
	t.Cleanup(func() { codexWhamResetConsumeURL = origConsume })

	store := &memoryAuthStore{}
	mgr := coreauth.NewManager(store, nil, nil)
	record := &coreauth.Auth{
		ID:       "codex-err.json",
		FileName: "codex-err.json",
		Provider: "codex",
		Metadata: map[string]any{
			"type":         "codex",
			"access_token": "codex-access-1",
		},
	}
	if _, err := mgr.Register(context.Background(), record); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, mgr)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v8/management/credentials/codex-quota/reset", strings.NewReader(`{"name":"codex-err.json"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.ConsumeCodexResetCreditV8(c)

	if rec.Code == http.StatusBadGateway {
		t.Fatalf("must not return 502 Bad Gateway (Cloudflare intercepts 502), got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "No eligible rate limit to reset") {
		t.Fatalf("expected readable upstream detail, got %s", rec.Body.String())
	}
}
