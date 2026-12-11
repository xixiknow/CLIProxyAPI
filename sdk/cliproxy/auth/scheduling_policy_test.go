package auth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func TestActiveHoursWindowAndCrossMidnight(t *testing.T) {
	normal, err := ParseActiveHours(map[string]any{
		"start":    "09:00",
		"end":      "18:00",
		"timezone": "Asia/Shanghai",
	})
	if err != nil {
		t.Fatalf("ParseActiveHours normal failed: %v", err)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	inWin := time.Date(2026, 6, 10, 12, 30, 0, 0, loc)
	outWin := time.Date(2026, 6, 10, 21, 0, 0, 0, loc)

	if ok, _ := IsWithinActiveHours(normal, inWin); !ok {
		t.Fatal("expected 12:30 Asia/Shanghai to be within 09:00-18:00")
	}
	ok, nextStart := IsWithinActiveHours(normal, outWin)
	if ok {
		t.Fatal("expected 21:00 Asia/Shanghai to be outside 09:00-18:00")
	}
	wantNext := time.Date(2026, 6, 11, 9, 0, 0, 0, loc)
	if !nextStart.Equal(wantNext) {
		t.Fatalf("nextStart = %v, want %v", nextStart, wantNext)
	}

	// Cross-midnight window: 22:00 - 06:00 UTC.
	overnight, err := ParseActiveHours(map[string]any{
		"start":    "22:00",
		"end":      "06:00",
		"timezone": "UTC",
	})
	if err != nil {
		t.Fatalf("ParseActiveHours overnight failed: %v", err)
	}
	if ok, _ := IsWithinActiveHours(overnight, time.Date(2026, 6, 10, 23, 15, 0, 0, time.UTC)); !ok {
		t.Fatal("expected 23:15 UTC inside 22:00-06:00")
	}
	if ok, _ := IsWithinActiveHours(overnight, time.Date(2026, 6, 11, 3, 0, 0, 0, time.UTC)); !ok {
		t.Fatal("expected 03:00 UTC inside 22:00-06:00")
	}
	if ok, _ := IsWithinActiveHours(overnight, time.Date(2026, 6, 11, 14, 0, 0, 0, time.UTC)); ok {
		t.Fatal("expected 14:00 UTC outside 22:00-06:00")
	}
}

func TestSelectorRespectsActiveHoursConcurrencyAndRPM(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	now := time.Now().UTC()
	// Build a 1-hour active window definitely NOT containing `now` (shifted +6h..+7h).
	restStart := now.Add(6 * time.Hour).Format("15:04")
	restEnd := now.Add(7 * time.Hour).Format("15:04")

	restingAuth := &Auth{
		ID:       "auth-resting",
		Provider: "codex",
		Status:   StatusActive,
		Metadata: map[string]any{
			"active_hours": map[string]any{
				"start":    restStart,
				"end":      restEnd,
				"timezone": "UTC",
			},
		},
	}
	concFullAuth := &Auth{
		ID:       "auth-conc-full",
		Provider: "codex",
		Status:   StatusActive,
		Metadata: map[string]any{
			"max_concurrency": 1,
		},
	}
	rpmFullAuth := &Auth{
		ID:       "auth-rpm-full",
		Provider: "codex",
		Status:   StatusActive,
		Metadata: map[string]any{
			"max_rpm": 2,
		},
	}
	healthyAuth := &Auth{
		ID:       "auth-healthy",
		Provider: "codex",
		Status:   StatusActive,
	}

	// Occupy concFullAuth with 1 in-flight request.
	scope := mgr.beginInFlight("codex")
	defer scope.end()
	scope.setAuthID(concFullAuth.ID)
	if got := mgr.InFlightCountForAuth(concFullAuth.ID); got != 1 {
		t.Fatalf("InFlightCountForAuth = %d, want 1", got)
	}

	// Occupy rpmFullAuth with 2 requests inside the last minute.
	mgr.RecordAuthRPM(rpmFullAuth.ID, now)
	mgr.RecordAuthRPM(rpmFullAuth.ID, now)

	ctx := withAuthCapacityChecker(context.Background(), mgr)
	sel := &RoundRobinSelector{}
	picked, err := sel.Pick(ctx, "codex", "gpt-5", cliproxyexecutor.Options{}, []*Auth{
		restingAuth,
		concFullAuth,
		rpmFullAuth,
		healthyAuth,
	})
	if err != nil {
		t.Fatalf("Pick failed: %v", err)
	}
	if picked == nil || picked.ID != healthyAuth.ID {
		t.Fatalf("picked = %v, want %s", picked, healthyAuth.ID)
	}
}

func makeTestCodexJWT(t *testing.T, activeUntil string) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payloadObj := map[string]any{
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id":                "acct_test",
			"chatgpt_plan_type":                 "pro",
			"chatgpt_subscription_active_until": activeUntil,
		},
	}
	raw, err := json.Marshal(payloadObj)
	if err != nil {
		t.Fatalf("marshal jwt payload: %v", err)
	}
	return hdr + "." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
}

func TestAuthSubscriptionExpiresAtPrecedence(t *testing.T) {
	jwt := makeTestCodexJWT(t, "2026-08-01T00:00:00Z")
	a := &Auth{
		ID:       "codex-sub.json",
		Provider: "codex",
		Metadata: map[string]any{
			"id_token": jwt,
		},
	}
	val, src := AuthSubscriptionExpiresAt(a)
	if src != "oauth" || val != "2026-08-01T00:00:00Z" {
		t.Fatalf("oauth fallback = (%q, %q), want (2026-08-01T00:00:00Z, oauth)", val, src)
	}

	a.Metadata["subscription_expires_at"] = "2026-09-15"
	val, src = AuthSubscriptionExpiresAt(a)
	if src != "manual" || val != "2026-09-15T00:00:00Z" {
		t.Fatalf("manual override = (%q, %q), want (2026-09-15T00:00:00Z, manual)", val, src)
	}
}

func TestObserveCodexQuotaHeadersAndErrorCounts(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	headers := http.Header{}
	headers.Set("X-Codex-Plan-Type", "plus")
	headers.Set("X-Codex-Primary-Used-Percent", "35")
	headers.Set("X-Codex-Primary-Window-Minutes", "300")
	headers.Set("X-Codex-Secondary-Used-Percent", "60")
	headers.Set("X-Codex-Secondary-Window-Minutes", "10080")
	headers.Set("X-Codex-Credits-Has-Credits", "true")
	headers.Set("X-Codex-Credits-Balance", "12.50")

	mgr.ObserveCodexQuotaHeaders("codex-a.json", headers, now)
	snap := mgr.CodexQuotaSnapshot("codex-a.json")
	if snap == nil {
		t.Fatal("expected cached CodexQuotaSnapshot")
	}
	if snap.PlanType != "plus" {
		t.Fatalf("PlanType = %q, want plus", snap.PlanType)
	}
	if snap.Primary == nil || snap.Primary.UsedPercent == nil || *snap.Primary.UsedPercent != 35 {
		t.Fatalf("Primary = %+v, want UsedPercent=35", snap.Primary)
	}
	if snap.Secondary == nil || snap.Secondary.UsedPercent == nil || *snap.Secondary.UsedPercent != 60 {
		t.Fatalf("Secondary = %+v, want UsedPercent=60", snap.Secondary)
	}
	if snap.Credits == nil || !snap.Credits.HasCredits || snap.Credits.Balance != "12.50" {
		t.Fatalf("Credits = %+v, want HasCredits=true Balance=12.50", snap.Credits)
	}

	var ec AuthErrorCounts
	ec.recordHTTPStatus(429)
	ec.recordHTTPStatus(401)
	ec.recordHTTPStatus(403)
	ec.recordHTTPStatus(502)
	ec.recordHTTPStatus(400)
	if ec.Status429 != 1 || ec.Status401 != 1 || ec.Status403 != 1 || ec.Status5xx != 1 || ec.Other != 1 {
		t.Fatalf("unexpected ErrorCounts: %+v", ec)
	}
}
