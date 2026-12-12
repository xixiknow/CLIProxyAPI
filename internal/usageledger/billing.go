package usageledger

import (
	"math"
	"strings"
	"time"

	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

// CostBreakdown contains disjoint USD amounts. LegacyUSD has no recoverable split.
type CostBreakdown struct {
	InputUSD         float64 `json:"input_cost_usd"`
	OutputUSD        float64 `json:"output_cost_usd"`
	CacheReadUSD     float64 `json:"cache_read_cost_usd"`
	CacheCreationUSD float64 `json:"cache_creation_cost_usd"`
	LegacyUSD        float64 `json:"legacy_cost_usd,omitempty"`
	Unpriced         int64   `json:"unpriced_requests,omitempty"`
	ReportedUSD      float64 `json:"reported_cost_usd,omitempty"`
	ReportedRequests int64   `json:"reported_requests,omitempty"`
}

func (c *CostBreakdown) add(v CostBreakdown) {
	c.InputUSD = roundUSD(c.InputUSD + v.InputUSD)
	c.OutputUSD = roundUSD(c.OutputUSD + v.OutputUSD)
	c.CacheReadUSD = roundUSD(c.CacheReadUSD + v.CacheReadUSD)
	c.CacheCreationUSD = roundUSD(c.CacheCreationUSD + v.CacheCreationUSD)
	c.LegacyUSD += v.LegacyUSD
	c.Unpriced += v.Unpriced
	c.ReportedUSD = roundUSD(c.ReportedUSD + v.ReportedUSD)
	c.ReportedRequests += v.ReportedRequests
}

func (c CostBreakdown) total() float64 {
	return roundUSD(c.InputUSD + c.OutputUSD + c.CacheReadUSD + c.CacheCreationUSD + c.LegacyUSD)
}

// Charge is a bounded audit snapshot, never a copy of the full usage event.
type Charge struct {
	RequestedAt time.Time `json:"requested_at"`
	RequestID   string    `json:"request_id,omitempty"`
	Model       string    `json:"model"`
	Source      string    `json:"source"`
	Tier        string    `json:"tier"`
	LongContext bool      `json:"long_context,omitempty"`
	Failed      bool      `json:"failed,omitempty"`
	Input       int64     `json:"input_tokens"`
	Output      int64     `json:"output_tokens"`
	Reasoning   int64     `json:"reasoning_tokens,omitempty"`
	Read        int64     `json:"cache_read_tokens"`
	Write       int64     `json:"cache_creation_tokens"`
	Write12h    int64     `json:"cache_creation_12h_tokens,omitempty"`
	Write1h     int64     `json:"cache_creation_1h_tokens,omitempty"`
	Tokens      int64     `json:"total_tokens"`
	CostUSD     float64   `json:"cost_usd"`
	CostBreakdown
}

func billingTier(r coreusage.Record) string {
	first := func(values ...string) string {
		for _, v := range values {
			if s := strings.ToLower(strings.TrimSpace(v)); s != "" {
				return s
			}
		}
		return ""
	}
	tier := first(r.EffectiveServiceTier, r.ServiceTier, r.RequestServiceTier, "default")
	served := first(r.ResponseServiceTier, r.Detail.ResponseServiceTier, r.Detail.UpstreamServiceTier, r.Detail.Speed)
	// Codex OAuth may report "default" even for an effective Fast request.
	if served == "default" && strings.EqualFold(r.Provider, "codex") && strings.EqualFold(r.AuthType, "oauth") {
		return tier
	}
	switch served {
	case "flex":
		return served
	case "default", "auto", "standard", "scale":
		if tier != "flex" {
			return served
		}
	case "priority", "fast":
		if tier == "ultrafast" {
			return served
		}
	}
	return tier
}

func (c *priceCatalog) charge(r coreusage.Record, ts time.Time) Charge {
	d := r.Detail
	if !d.TokenBreakdown.Valid() {
		if d.CacheReadTokens == 0 && d.CachedTokens > 0 {
			d.CacheReadTokens = d.CachedTokens
		}
		provider := r.Provider
		// Legacy ledger callers supplied OpenAI-style totals without a provider.
		if provider == "" && r.ExecutorType == "" {
			provider = "openai"
		}
		d = coreusage.EnsureTokenBreakdownForProvider(d, provider, r.ExecutorType)
	}
	b := d.TokenBreakdown
	model := normalizeModelForPricing(r.ResponseModel)
	if model == "" {
		model = normalizeModelForPricing(r.Model)
	}
	if model == "" {
		model = normalizeModelForPricing(r.Alias)
	}
	ch := Charge{RequestedAt: ts, RequestID: r.RequestID, Model: model, Tier: billingTier(r), Failed: r.Failed,
		Input: b.Input.UncachedTokens, Read: b.Input.CacheReadTokens, Write: b.Input.CacheWriteTokens,
		Output: b.Output.TotalTokens, Reasoning: b.Output.ReasoningTokens, Tokens: b.TotalTokens}
	// Upstream amounts may cover only a subset of requests. Never mix
	// reported amounts into the token estimate or infer missing amounts.
	if details := d.CostDetails; details != nil {
		reported := details.UpstreamInferenceCost
		if reported == nil && strings.EqualFold(r.Provider, "openrouter") {
			reported = details.Cost
		}
		if reported != nil && validRates(*reported) && *reported < 1e15 {
			ch.ReportedUSD = roundUSD(*reported)
			ch.ReportedRequests = 1
		}
	}
	if b.TotalTokens == 0 && b.Quality == coreusage.TokenAccountingQualityComplete {
		ch.Source = "no_usage"
		return ch
	}
	price, source, ok := c.lookup(model)
	if !ok || b.Quality != coreusage.TokenAccountingQualityComplete {
		ch.Source = "missing_price"
		if b.Quality != coreusage.TokenAccountingQualityComplete {
			ch.Source = "incomplete_usage"
		}
		ch.Unpriced = 1
		return ch
	}
	rates, long := ratesFor(price, ch.Tier, b.Input.TotalTokens)
	ch.Source = source
	ch.LongContext = long
	hour := d.CacheCreation1hTokens
	if hour == nil && d.CacheDetails != nil {
		hour = d.CacheDetails.Ephemeral1hInputTokens
	}
	if hour != nil {
		ch.Write1h = min(ch.Write, max(0, *hour))
	}
	halfDay := d.CacheCreation12hTokens
	if halfDay == nil && d.CacheDetails != nil {
		halfDay = d.CacheDetails.Ephemeral12hInputTokens
	}
	if halfDay != nil {
		ch.Write12h = min(ch.Write-ch.Write1h, max(0, *halfDay))
	}
	cost := func(n int64, rate float64) float64 { return float64(n) * rate / 1e6 }
	ch.InputUSD = roundUSD(cost(ch.Input, rates.Input))
	ch.OutputUSD = roundUSD(cost(ch.Output, rates.Output))
	ch.CacheReadUSD = roundUSD(cost(ch.Read, rates.Read))
	ch.CacheCreationUSD = roundUSD(cost(ch.Write-ch.Write1h-ch.Write12h, rates.Write) + cost(ch.Write1h, rates.Write1h) + cost(ch.Write12h, rates.Write12h))
	ch.CostUSD = ch.CostBreakdown.total()
	if math.IsInf(ch.CostUSD, 0) || math.IsNaN(ch.CostUSD) {
		ch.Source = "invalid_price"
		ch.CostUSD = 0
		ch.CostBreakdown = CostBreakdown{Unpriced: 1, ReportedUSD: ch.ReportedUSD, ReportedRequests: ch.ReportedRequests}
	}
	return ch
}
