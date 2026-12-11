package usageledger

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

func TestLedgerPricingWindowsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)

	l := newWithClock(DefaultFilePath(dir), nil, func() time.Time { return now })

	// Record 1: 8 days ago (falls outside 7D retention, stays in lifetime only).
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-1.json",
		Model:       "gpt-5",
		RequestedAt: now.Add(-8 * 24 * time.Hour),
		Detail: coreusage.Detail{
			InputTokens:  1_000_000,
			OutputTokens: 1_000_000,
			TotalTokens:  2_000_000,
		},
	})

	// Record 2: 2 days ago (inside 7D, outside 5H & today).
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-1.json",
		Model:       "gpt-5",
		RequestedAt: now.Add(-48 * time.Hour),
		Detail: coreusage.Detail{
			InputTokens:  500_000,
			OutputTokens: 200_000,
			TotalTokens:  700_000,
		},
	})

	// Record 3: 1 hour ago (inside today, 5H, 7D, lifetime) with cached tokens.
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-1.json",
		Model:       "gpt-5",
		RequestedAt: now.Add(-1 * time.Hour),
		Detail: coreusage.Detail{
			InputTokens:  1_000_000,
			CachedTokens: 500_000,
			OutputTokens: 100_000,
			TotalTokens:  1_100_000,
		},
	})

	// Record 4: failed 429 request now.
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-1.json",
		Model:       "gpt-5",
		RequestedAt: now,
		Failed:      true,
		Fail:        coreusage.Failure{StatusCode: 429},
	})

	sum := l.SummaryForAuth("codex-1.json", "", now)
	if sum == nil {
		t.Fatal("expected non-nil AccountUsageSummary")
	}
	if sum.Today.Requests != 2 || sum.Today.Success != 1 || sum.Today.Failed != 1 {
		t.Fatalf("Today = %+v, want req=2 ok=1 failed=1", sum.Today)
	}
	if sum.Window5H.Requests != 2 {
		t.Fatalf("Window5H.Requests = %d, want 2", sum.Window5H.Requests)
	}
	if sum.Window7D.Requests != 3 {
		t.Fatalf("Window7D.Requests = %d, want 3", sum.Window7D.Requests)
	}
	if sum.Lifetime.Requests != 4 {
		t.Fatalf("Lifetime.Requests = %d, want 4", sum.Lifetime.Requests)
	}
	if sum.ErrorCounts.Status429 != 1 {
		t.Fatalf("Status429 = %d, want 1", sum.ErrorCounts.Status429)
	}
	if sum.CacheHitRate == nil || math.Abs(*sum.CacheHitRate-50.0) > 0.1 {
		t.Fatalf("CacheHitRate = %v, want ~50.0", sum.CacheHitRate)
	}
	if sum.Today.CostUSD <= 0 || sum.Window7D.CostUSD <= sum.Today.CostUSD || sum.Lifetime.CostUSD <= sum.Window7D.CostUSD {
		t.Fatalf("expected strictly increasing USD across today/7d/lifetime: today=%f 7d=%f life=%f",
			sum.Today.CostUSD, sum.Window7D.CostUSD, sum.Lifetime.CostUSD)
	}

	// Persist and reload into a fresh Ledger instance.
	l.Close()
	reloaded := newWithClock(DefaultFilePath(dir), nil, func() time.Time { return now })
	sum2 := reloaded.SummaryForAuth("codex-1.json", "", now)
	if sum2 == nil {
		t.Fatal("expected reloaded summary")
	}
	if sum2.Lifetime.Requests != 4 || sum2.Window7D.Requests != 3 || sum2.Today.Requests != 2 {
		t.Fatalf("reloaded summary mismatch: today=%d 7d=%d life=%d",
			sum2.Today.Requests, sum2.Window7D.Requests, sum2.Lifetime.Requests)
	}
	if math.Abs(sum2.Lifetime.CostUSD-sum.Lifetime.CostUSD) > 1e-6 {
		t.Fatalf("reloaded Lifetime.CostUSD = %f, want %f", sum2.Lifetime.CostUSD, sum.Lifetime.CostUSD)
	}
}

func TestLedgerPricingOverride(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)

	l := newWithClock(DefaultFilePath(dir), map[string]config.ModelPriceConfig{
		"custom-model": {
			InputPerMillion:  10.0,
			OutputPerMillion: 20.0,
		},
	}, func() time.Time { return now })

	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "custom-auth",
		Model:       "custom-model",
		RequestedAt: now,
		Detail: coreusage.Detail{
			InputTokens:  1_000_000,
			OutputTokens: 500_000,
			TotalTokens:  1_500_000,
		},
	})
	sum := l.SummaryForAuth("custom-auth", "", now)
	if sum == nil {
		t.Fatal("expected summary")
	}
	// Expected cost: 1.0 * $10 + 0.5 * $20 = $20.00
	if math.Abs(sum.Today.CostUSD-20.0) > 1e-6 {
		t.Fatalf("Today.CostUSD = %f, want 20.0", sum.Today.CostUSD)
	}
}

func TestLedgerFiveHourWindowSeriesAnchored(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	// Anchor 5H reset at 17:00 UTC => current 5H slot is [12:00, 17:00), previous is [07:00, 12:00), before that [02:00, 07:00).
	anchor := time.Date(2026, 6, 15, 17, 0, 0, 0, time.UTC)

	l := newWithClock(DefaultFilePath(dir), map[string]config.ModelPriceConfig{
		"gpt-5": {InputPerMillion: 2.0, OutputPerMillion: 8.0},
	}, func() time.Time { return now })

	// Current 5H slot [12:00, 17:00): $2.00
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-5h.json",
		Model:       "gpt-5",
		RequestedAt: time.Date(2026, 6, 15, 13, 15, 0, 0, time.UTC),
		Detail:      coreusage.Detail{InputTokens: 1_000_000, TotalTokens: 1_000_000},
	})
	// Previous 5H slot [07:00, 12:00): $8.00
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-5h.json",
		Model:       "gpt-5",
		RequestedAt: time.Date(2026, 6, 15, 9, 10, 0, 0, time.UTC),
		Detail:      coreusage.Detail{OutputTokens: 1_000_000, TotalTokens: 1_000_000},
	})
	// Two slots ago [02:00, 07:00): $4.00
	l.HandleUsage(context.Background(), coreusage.Record{
		AuthID:      "codex-5h.json",
		Model:       "gpt-5",
		RequestedAt: time.Date(2026, 6, 15, 4, 0, 0, 0, time.UTC),
		Detail:      coreusage.Detail{InputTokens: 2_000_000, TotalTokens: 2_000_000},
	})

	sum := l.SummaryForAuthWithOptions("codex-5h.json", "", now, anchor, true)
	if sum == nil {
		t.Fatal("expected non-nil summary")
	}
	if !sum.FiveHourAnchored {
		t.Fatal("expected FiveHourAnchored = true")
	}
	if math.Abs(sum.Window5H.CostUSD-2.0) > 1e-6 {
		t.Fatalf("Window5H.CostUSD = %f, want 2.0", sum.Window5H.CostUSD)
	}
	if len(sum.FiveHourWindows) != 3 {
		t.Fatalf("len(FiveHourWindows) = %d, want 3 (%+v)", len(sum.FiveHourWindows), sum.FiveHourWindows)
	}
	if !sum.FiveHourWindows[0].Current || math.Abs(sum.FiveHourWindows[0].CostUSD-2.0) > 1e-6 {
		t.Fatalf("slot[0] = %+v, want Current=true CostUSD=2.0", sum.FiveHourWindows[0])
	}
	if math.Abs(sum.FiveHourWindows[1].CostUSD-8.0) > 1e-6 {
		t.Fatalf("slot[1] = %+v, want CostUSD=8.0", sum.FiveHourWindows[1])
	}
	if math.Abs(sum.FiveHourWindows[2].CostUSD-4.0) > 1e-6 {
		t.Fatalf("slot[2] = %+v, want CostUSD=4.0", sum.FiveHourWindows[2])
	}
}
