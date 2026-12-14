package usageledger

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

type priceRule struct {
	prefix string
	price  registry.TokenPrice
}

type priceCatalog struct {
	mu        sync.RWMutex
	overrides []priceRule
}

func newPriceCatalog() *priceCatalog {
	return &priceCatalog{}
}

func (c *priceCatalog) setOverrides(cfg map[string]config.ModelPriceConfig) {
	if c == nil {
		return
	}
	rules := make([]priceRule, 0, len(cfg))
	for k, v := range cfg {
		prefix := strings.ToLower(strings.TrimSpace(k))
		if prefix == "" {
			continue
		}
		if !validRates(v.InputPerMillion, v.OutputPerMillion, v.CacheReadPerMillion, v.CacheCreationPerMillion, v.CacheWrite1hPerMillion, v.LongInputMultiplier, v.LongOutputMultiplier) {
			continue
		}
		base := registry.TokenRates{Input: v.InputPerMillion, Output: v.OutputPerMillion, Read: v.CacheReadPerMillion, Write: v.CacheCreationPerMillion, Write1h: v.CacheWrite1hPerMillion}
		if base.Write1h == 0 {
			base.Write1h = base.Write
		}
		base.Write12h = base.Write
		p := registry.TokenPrice{Base: base}
		if v.LongThreshold > 0 {
			long := base
			if v.LongInputMultiplier > 0 {
				long.Input *= v.LongInputMultiplier
				long.Read *= v.LongInputMultiplier
				long.Write *= v.LongInputMultiplier
			}
			if v.LongOutputMultiplier > 0 {
				long.Output *= v.LongOutputMultiplier
			}
			p.Long = []registry.ContextRates{{Above: v.LongThreshold, Rates: long}}
		}
		rules = append(rules, priceRule{prefix: prefix, price: p})
	}
	// Longer prefixes match first.
	sort.Slice(rules, func(i, j int) bool {
		if len(rules[i].prefix) != len(rules[j].prefix) {
			return len(rules[i].prefix) > len(rules[j].prefix)
		}
		return rules[i].prefix < rules[j].prefix
	})
	c.mu.Lock()
	c.overrides = rules
	c.mu.Unlock()
}

func normalizeModelForPricing(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	// Strip optional routing prefix like "teamA/gpt-5".
	if idx := strings.LastIndex(m, "/"); idx >= 0 && idx+1 < len(m) {
		m = m[idx+1:]
	}
	// Strip thinking suffix like "gpt-5(high)".
	if idx := strings.Index(m, "("); idx > 0 {
		m = m[:idx]
	}
	return strings.TrimSpace(m)
}

func validRates(values ...float64) bool {
	for _, v := range values {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func (c *priceCatalog) lookup(model string) (registry.TokenPrice, string, bool) {
	norm := normalizeModelForPricing(model)
	if norm == "" {
		return registry.TokenPrice{}, "", false
	}
	c.mu.RLock()
	overrides := c.overrides
	c.mu.RUnlock()
	for _, r := range overrides {
		if strings.HasPrefix(norm, r.prefix) {
			return r.price, "config", true
		}
	}
	if price, source, ok := registry.LookupTokenPrice(norm); ok {
		return price, source, true
	}
	// Resolve dated snapshots only to their own model, not a cheaper sibling.
	if n := len(norm); n > 11 {
		if _, err := time.Parse("2006-01-02", norm[n-10:]); err == nil && norm[n-11] == '-' {
			norm = norm[:n-11]
		} else if _, err := time.Parse("20060102", norm[n-8:]); err == nil && norm[n-9] == '-' {
			norm = norm[:n-9]
		}
	}
	if norm == "gpt-5.6" {
		norm = "gpt-5.6-sol"
	}
	if strings.HasPrefix(norm, "claude-") {
		norm = strings.ReplaceAll(norm, ".", "-")
	}
	if price, source, ok := registry.LookupTokenPrice(norm); ok {
		return price, source, true
	}

	return registry.TokenPrice{}, "", false
}

func ratesFor(price registry.TokenPrice, tier string, prompt int64) (registry.TokenRates, bool) {
	base := price.Base
	rate := base
	scale := 1.0
	switch tier {
	case "ultrafast":
		if price.Ultrafast != (registry.TokenRates{}) {
			rate = price.Ultrafast
			break
		}
		fallthrough
	case "priority", "fast":
		if price.Priority != (registry.TokenRates{}) {
			rate = price.Priority
		} else {
			scale = 2
		}
	case "flex":
		if price.Flex != (registry.TokenRates{}) {
			rate = price.Flex
		} else {
			scale = 0.5
		}
	}
	if rate.Write1h == 0 && base.Write1h > 0 {
		rate.Write1h = base.Write1h
		if base.Write > 0 {
			rate.Write1h *= rate.Write / base.Write
		}
	}
	if rate.Write12h == 0 && base.Write12h > 0 {
		rate.Write12h = base.Write12h
		if base.Write > 0 {
			rate.Write12h *= rate.Write / base.Write
		}
	}
	long := false
	for i := len(price.Long) - 1; i >= 0; i-- {
		step := price.Long[i]
		if prompt <= step.Above {
			continue
		}
		long = true
		adjust := func(v, standard, extended float64) float64 {
			if standard == 0 {
				return extended
			}
			return v * (extended / standard)
		}
		rate.Input = adjust(rate.Input, base.Input, step.Rates.Input)
		rate.Output = adjust(rate.Output, base.Output, step.Rates.Output)
		rate.Read = adjust(rate.Read, base.Read, step.Rates.Read)
		rate.Write = adjust(rate.Write, base.Write, step.Rates.Write)
		rate.Write1h = adjust(rate.Write1h, base.Input, step.Rates.Input)
		rate.Write12h = adjust(rate.Write12h, base.Input, step.Rates.Input)
		break
	}
	rate.Input *= scale
	rate.Output *= scale
	rate.Read *= scale
	rate.Write *= scale
	rate.Write1h *= scale
	rate.Write12h *= scale
	return rate, long
}

// EstimateDiagnosticCost reports whether the model has a known price.
func EstimateDiagnosticCost(overrides map[string]config.ModelPriceConfig, model string, input, cached, output int64) (float64, bool) {
	if input < 0 || output < 0 || cached < 0 || cached > input {
		return 0, false
	}
	c := newPriceCatalog()
	c.setOverrides(overrides)
	if input == 0 && output == 0 {
		_, _, ok := c.lookup(model)
		return 0, ok
	}
	ch := c.charge(coreusage.Record{
		Provider: "openai",
		Model:    model,
		Detail:   coreusage.Detail{InputTokens: input, CachedTokens: cached, OutputTokens: output},
	}, time.Time{})
	return ch.CostUSD, ch.Unpriced == 0
}
