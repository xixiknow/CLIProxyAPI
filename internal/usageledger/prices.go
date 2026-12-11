package usageledger

import (
	"sort"
	"strings"
	"sync"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

// ModelPrice defines USD cost per 1,000,000 tokens.
type ModelPrice struct {
	InputPerMillion         float64
	OutputPerMillion        float64
	CacheReadPerMillion     float64
	CacheCreationPerMillion float64
}

type priceRule struct {
	prefix string
	price  ModelPrice
}

// builtinPriceRules provides official list-price approximations (USD per 1M tokens)
// ordered from most-specific prefix to broadest family fallback.
var builtinPriceRules = []priceRule{
	// OpenAI / Codex GPT-5 family
	{prefix: "gpt-5-nano", price: ModelPrice{InputPerMillion: 0.05, OutputPerMillion: 0.40, CacheReadPerMillion: 0.005}},
	{prefix: "gpt-5-mini", price: ModelPrice{InputPerMillion: 0.25, OutputPerMillion: 2.00, CacheReadPerMillion: 0.025}},
	{prefix: "gpt-5-pro", price: ModelPrice{InputPerMillion: 15.00, OutputPerMillion: 120.00, CacheReadPerMillion: 1.50}},
	{prefix: "gpt-5.4-mini", price: ModelPrice{InputPerMillion: 0.25, OutputPerMillion: 2.00, CacheReadPerMillion: 0.025}},
	{prefix: "gpt-5.4-nano", price: ModelPrice{InputPerMillion: 0.05, OutputPerMillion: 0.40, CacheReadPerMillion: 0.005}},
	{prefix: "gpt-5.4", price: ModelPrice{InputPerMillion: 2.50, OutputPerMillion: 15.00, CacheReadPerMillion: 0.25}},
	{prefix: "gpt-5.3-codex", price: ModelPrice{InputPerMillion: 1.75, OutputPerMillion: 14.00, CacheReadPerMillion: 0.175}},
	{prefix: "gpt-5.2-codex", price: ModelPrice{InputPerMillion: 1.75, OutputPerMillion: 14.00, CacheReadPerMillion: 0.175}},
	{prefix: "gpt-5.1-codex-mini", price: ModelPrice{InputPerMillion: 0.25, OutputPerMillion: 2.00, CacheReadPerMillion: 0.025}},
	{prefix: "gpt-5.1-codex", price: ModelPrice{InputPerMillion: 1.25, OutputPerMillion: 10.00, CacheReadPerMillion: 0.125}},
	{prefix: "gpt-5-codex", price: ModelPrice{InputPerMillion: 1.25, OutputPerMillion: 10.00, CacheReadPerMillion: 0.125}},
	{prefix: "gpt-5", price: ModelPrice{InputPerMillion: 1.25, OutputPerMillion: 10.00, CacheReadPerMillion: 0.125}},
	{prefix: "codex-mini", price: ModelPrice{InputPerMillion: 1.50, OutputPerMillion: 6.00, CacheReadPerMillion: 0.375}},
	// OpenAI GPT-4 / o-series
	{prefix: "gpt-4.1-nano", price: ModelPrice{InputPerMillion: 0.10, OutputPerMillion: 0.40, CacheReadPerMillion: 0.025}},
	{prefix: "gpt-4.1-mini", price: ModelPrice{InputPerMillion: 0.40, OutputPerMillion: 1.60, CacheReadPerMillion: 0.10}},
	{prefix: "gpt-4.1", price: ModelPrice{InputPerMillion: 2.00, OutputPerMillion: 8.00, CacheReadPerMillion: 0.50}},
	{prefix: "gpt-4o-mini", price: ModelPrice{InputPerMillion: 0.15, OutputPerMillion: 0.60, CacheReadPerMillion: 0.075}},
	{prefix: "gpt-4o", price: ModelPrice{InputPerMillion: 2.50, OutputPerMillion: 10.00, CacheReadPerMillion: 1.25}},
	{prefix: "o4-mini", price: ModelPrice{InputPerMillion: 1.10, OutputPerMillion: 4.40, CacheReadPerMillion: 0.275}},
	{prefix: "o3-mini", price: ModelPrice{InputPerMillion: 1.10, OutputPerMillion: 4.40, CacheReadPerMillion: 0.55}},
	{prefix: "o3-pro", price: ModelPrice{InputPerMillion: 20.00, OutputPerMillion: 80.00, CacheReadPerMillion: 5.00}},
	{prefix: "o3", price: ModelPrice{InputPerMillion: 2.00, OutputPerMillion: 8.00, CacheReadPerMillion: 0.50}},
	{prefix: "o1-mini", price: ModelPrice{InputPerMillion: 1.10, OutputPerMillion: 4.40, CacheReadPerMillion: 0.55}},
	{prefix: "o1", price: ModelPrice{InputPerMillion: 15.00, OutputPerMillion: 60.00, CacheReadPerMillion: 7.50}},
	// Anthropic Claude family
	{prefix: "claude-opus-4", price: ModelPrice{InputPerMillion: 15.00, OutputPerMillion: 75.00, CacheReadPerMillion: 1.50, CacheCreationPerMillion: 18.75}},
	{prefix: "claude-sonnet-4", price: ModelPrice{InputPerMillion: 3.00, OutputPerMillion: 15.00, CacheReadPerMillion: 0.30, CacheCreationPerMillion: 3.75}},
	{prefix: "claude-haiku-4", price: ModelPrice{InputPerMillion: 1.00, OutputPerMillion: 5.00, CacheReadPerMillion: 0.10, CacheCreationPerMillion: 1.25}},
	{prefix: "claude-3-7-sonnet", price: ModelPrice{InputPerMillion: 3.00, OutputPerMillion: 15.00, CacheReadPerMillion: 0.30, CacheCreationPerMillion: 3.75}},
	{prefix: "claude-3-5-sonnet", price: ModelPrice{InputPerMillion: 3.00, OutputPerMillion: 15.00, CacheReadPerMillion: 0.30, CacheCreationPerMillion: 3.75}},
	{prefix: "claude-3-5-haiku", price: ModelPrice{InputPerMillion: 0.80, OutputPerMillion: 4.00, CacheReadPerMillion: 0.08, CacheCreationPerMillion: 1.00}},
	// Google Gemini family
	{prefix: "gemini-2.5-pro", price: ModelPrice{InputPerMillion: 1.25, OutputPerMillion: 10.00, CacheReadPerMillion: 0.3125}},
	{prefix: "gemini-2.5-flash-lite", price: ModelPrice{InputPerMillion: 0.10, OutputPerMillion: 0.40, CacheReadPerMillion: 0.025}},
	{prefix: "gemini-2.5-flash", price: ModelPrice{InputPerMillion: 0.30, OutputPerMillion: 2.50, CacheReadPerMillion: 0.075}},
	{prefix: "gemini-3-pro", price: ModelPrice{InputPerMillion: 2.00, OutputPerMillion: 12.00, CacheReadPerMillion: 0.20}},
	{prefix: "gemini-3-flash", price: ModelPrice{InputPerMillion: 0.50, OutputPerMillion: 3.00, CacheReadPerMillion: 0.05}},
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
		rules = append(rules, priceRule{
			prefix: prefix,
			price: ModelPrice{
				InputPerMillion:         v.InputPerMillion,
				OutputPerMillion:        v.OutputPerMillion,
				CacheReadPerMillion:     v.CacheReadPerMillion,
				CacheCreationPerMillion: v.CacheCreationPerMillion,
			},
		})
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

func (c *priceCatalog) lookup(model string) (ModelPrice, bool) {
	norm := normalizeModelForPricing(model)
	if norm == "" {
		return ModelPrice{}, false
	}
	if c != nil {
		c.mu.RLock()
		overrides := c.overrides
		c.mu.RUnlock()
		for _, r := range overrides {
			if norm == r.prefix || strings.HasPrefix(norm, r.prefix) {
				return r.price, true
			}
		}
	}
	for _, r := range builtinPriceRules {
		if norm == r.prefix || strings.HasPrefix(norm, r.prefix) {
			return r.price, true
		}
	}
	return ModelPrice{}, false
}

// EstimateCostUSD estimates official USD cost for a request's token counts.
func (c *priceCatalog) EstimateCostUSD(model string, uncachedInput, cacheRead, cacheCreation, output int64) float64 {
	price, ok := c.lookup(model)
	if !ok {
		return 0
	}
	if uncachedInput < 0 {
		uncachedInput = 0
	}
	if cacheRead < 0 {
		cacheRead = 0
	}
	if cacheCreation < 0 {
		cacheCreation = 0
	}
	if output < 0 {
		output = 0
	}
	const perMillion = 1_000_000.0
	cost := float64(uncachedInput)*price.InputPerMillion/perMillion +
		float64(cacheRead)*price.CacheReadPerMillion/perMillion +
		float64(cacheCreation)*price.CacheCreationPerMillion/perMillion +
		float64(output)*price.OutputPerMillion/perMillion
	if cost < 0 {
		return 0
	}
	return cost
}
