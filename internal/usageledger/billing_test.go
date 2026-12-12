package usageledger

import (
	"context"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	u "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

func TestTokenCharges(t *testing.T) {
	hour := int64(40)
	c := newPriceCatalog()
	for _, tt := range []struct {
		name   string
		record u.Record
		want   float64
		long   bool
	}{
		{"Codex reasoning is included in output", u.Record{Provider: "codex", Model: "alias", ResponseModel: "team/gpt-5.4-mini-2026-03-17(high)", Detail: u.Detail{InputTokens: 10000, CachedTokens: 8000, OutputTokens: 1000, ReasoningTokens: 700}}, 0.0066, false},
		{"Claude input excludes reads and writes", u.Record{Provider: "claude", Model: "claude-sonnet-4-5", Detail: u.Detail{InputTokens: 100, CacheReadTokens: 200, CacheCreationTokens: 100, CacheCreation1hTokens: &hour, OutputTokens: 100}}, 0.002325, false},
		{"Gemini adds thinking once", u.Record{Provider: "gemini", Model: "gemini-2.5-pro", Detail: u.Detail{InputTokens: 1000, OutputTokens: 100, ReasoningTokens: 100}}, 0.00325, false},
		{"Explicit Terra threshold", u.Record{Model: "gpt-5.6-terra", Detail: u.Detail{InputTokens: 300000, CacheReadTokens: 100000, OutputTokens: 1000}}, 0.858, true},
		{"Exact threshold", u.Record{Model: "gpt-5.5", Detail: u.Detail{InputTokens: 272000, CacheReadTokens: 200000, OutputTokens: 1000}}, 0.49, false},
		{"Long priority with cached prompt", u.Record{Model: "gpt-5.5", Provider: "codex", AuthType: "oauth", EffectiveServiceTier: "priority", ResponseServiceTier: "default", Detail: u.Detail{InputTokens: 273000, CacheReadTokens: 200000, OutputTokens: 1000}}, 2.4375, true},
		{"Public API downgrade", u.Record{Model: "gpt-5.5", ServiceTier: "priority", ResponseServiceTier: "default", Detail: u.Detail{InputTokens: 1000}}, 0.005, false},
		{"Flex", u.Record{Model: "gpt-5.5", EffectiveServiceTier: "flex", Detail: u.Detail{InputTokens: 1000}}, 0.0025, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := c.charge(tt.record, time.Time{})
			if math.Abs(got.CostUSD-tt.want) > 1e-11 || got.LongContext != tt.long || got.Unpriced != 0 {
				t.Fatalf("want %v, long=%v, got %+v", tt.want, tt.long, got)
			}
		})
	}
}

func TestLegacyMigrationAndPriceSnapshots(t *testing.T) {
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	path := DefaultFilePath(t.TempDir())
	old := fmt.Sprintf(`{"version":1,"accounts":{"a":{"lifetime_requests":1,"lifetime_cost_usd":3,"buckets":[{"h":%d,"req":1,"usd":3}]}}}`, now.Unix())
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return now }
	l := newWithClock(path, nil, clock)
	ctx := context.Background()
	r := u.Record{RequestID: "one", AuthID: "a", Model: "gpt-5.4-mini", Detail: u.Detail{InputTokens: 1, CacheReadTokens: 1}}
	l.HandleUsage(ctx, r)
	l.UpdatePricing(map[string]config.ModelPriceConfig{"gpt-5.4-mini": {CacheReadPerMillion: 1}})
	l.HandleUsage(ctx, r)
	r.RequestID = "two"
	l.HandleUsage(ctx, r)
	r.RequestID = "three"
	r.Model = "gpt-5.999"
	l.HandleUsage(ctx, r)
	l.Close()
	l = newWithClock(path, nil, clock)
	defer l.Close()
	l.HandleUsage(ctx, r)
	s := l.SummaryForAuth("a", "", now)
	for _, w := range []WindowUsageSummary{s.Today, s.Window5H, s.Window7D, s.Lifetime} {
		if w.Requests != 4 || w.CostUSD != 3.000001075 || w.LegacyUSD != 3 || w.Unpriced != 1 || w.CacheReadUSD != 0.000001075 {
			t.Fatalf("window: %+v", w)
		}
	}
	entries := l.RecentCharges("a", "")
	if len(entries) != 3 || entries[0].Source != "missing_price" || entries[1].Source != "config" || entries[2].CostUSD != 0.000000075 {
		t.Fatalf("history: %+v", entries)
	}
}

func TestMissingUsageAndFreePrices(t *testing.T) {
	l := New("", map[string]config.ModelPriceConfig{"free": {}})
	defer l.Close()
	for i := 0; i < recentLimit+5; i++ {
		l.HandleUsage(context.Background(), u.Record{AuthID: "a", Model: "free", Detail: u.Detail{InputTokens: 100}})
	}
	l.HandleUsage(context.Background(), u.Record{AuthID: "a", Model: "free", Detail: u.Detail{TokenBreakdown: u.NewUnclassifiedTokenBreakdown(10)}})
	s := l.SummaryForAuth("a", "", time.Now())
	if s.Lifetime.Unpriced != 1 || s.Lifetime.Requests != recentLimit+6 || len(l.RecentCharges("a", "")) != recentLimit {
		t.Fatalf("summary %+v", s)
	}
}

func TestUpstreamCostsRemainSeparate(t *testing.T) {
	l := New("", nil)
	defer l.Close()
	amount := 0.123
	r := u.Record{AuthID: "a", Model: "gpt-5.5", Detail: u.Detail{InputTokens: 1000, CostDetails: &u.CostDetails{UpstreamInferenceCost: &amount}}}
	l.HandleUsage(context.Background(), r)
	r.Detail.CostDetails = nil
	l.HandleUsage(context.Background(), r)
	w := l.SummaryForAuth("a", "", time.Now()).Lifetime
	if w.ReportedRequests != 1 || w.ReportedUSD != amount || w.CostUSD != 0.01 {
		t.Fatalf("mixed estimates with upstream costs: %+v", w)
	}
}
