package registry

import (
	"context"
	_ "embed"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/MoeForge/moego/json"
)

// Numeric token rates extracted from Terra's LiteLLM fallback catalog.
//
//go:embed models/token_prices.json
var embeddedPrices []byte

const pricingURL = "https://raw.githubusercontent.com/Wei-Shaw/model-price-repo/main/model_prices_and_context_window.json"

// TokenRates holds USD per million tokens in mutually exclusive buckets.
type TokenRates struct {
	Input, Output, Read, Write, Write1h, Write12h float64
}

type ContextRates struct {
	Above int64
	Rates TokenRates
}

type TokenPrice struct {
	Base, Priority, Flex, Ultrafast TokenRates
	Long                            []ContextRates
}

type priceTable map[string]TokenPrice

var fallbackPrices = func() priceTable {
	prices, err := parsePrices(embeddedPrices)
	if err != nil {
		panic(err)
	}
	return prices
}()

var refreshedPrices atomic.Pointer[priceTable]

var pricingCatalogUpdater = &catalogUpdater{
	fetch: func(ctx context.Context, source string) ([]byte, error) {
		if source == embeddedCatalogSource {
			return nil, nil
		}
		if source == "" {
			source = pricingURL
		}
		return readCatalogSource(ctx, source)
	},
	publish: func(data []byte) ([]string, error) {
		if data == nil {
			refreshedPrices.Store(nil)
			return nil, nil
		}
		table, err := parsePrices(data)
		if err != nil {
			return nil, err
		}
		refreshedPrices.Store(&table)
		return nil, nil
	},
}

// LookupTokenPrice returns a read-only price snapshot. Catalogs may contain
// only a subset of models; embedded rates fill gaps, never override a refresh.
func LookupTokenPrice(model string) (TokenPrice, string, bool) {
	if table := refreshedPrices.Load(); table != nil {
		if p, ok := (*table)[model]; ok {
			return p, "catalog", true
		}
	}
	p, ok := fallbackPrices[model]
	return p, "embedded", ok
}

func parsePrices(data []byte) (priceTable, error) {
	var rows map[string]json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	out := make(priceTable)
	for name, raw := range rows {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || name == "sample_spec" {
			continue
		}
		var row map[string]json.RawMessage
		if json.Unmarshal(raw, &row) != nil || row["input_cost_per_token"] == nil || row["output_cost_per_token"] == nil {
			continue
		}
		var invalid bool
		read := func(key string, fallback float64) float64 {
			raw, ok := row[key]
			if !ok {
				return fallback
			}
			var value float64
			if string(raw) == "null" || json.Unmarshal(raw, &value) != nil || math.IsNaN(value) || value < 0 || value > 1e6 {
				invalid = true
			}
			return value * 1e6
		}
		rates := func(suffix string, base TokenRates) TokenRates {
			return TokenRates{
				Input:  read("input_cost_per_token"+suffix, base.Input),
				Output: read("output_cost_per_token"+suffix, base.Output),
				Read:   read("cache_read_input_token_cost"+suffix, base.Read),
				Write:  read("cache_creation_input_token_cost"+suffix, base.Write),
			}
		}
		base := rates("", TokenRates{})
		base.Write1h = read("cache_creation_input_token_cost_above_1hr", base.Write)
		base.Write12h = read("cache_creation_input_token_cost_above_12hr", base.Write)
		price := TokenPrice{Base: base}
		if row["input_cost_per_token_ultrafast"] != nil {
			price.Ultrafast = rates("_ultrafast", base)
		}
		if row["input_cost_per_token_priority"] != nil || row["output_cost_per_token_priority"] != nil {
			price.Priority = rates("_priority", base)
		}
		if row["input_cost_per_token_flex"] != nil || row["output_cost_per_token_flex"] != nil {
			price.Flex = rates("_flex", base)
		}
		for key := range row {
			const prefix = "input_cost_per_token_above_"
			if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, "k_tokens") {
				continue
			}
			k, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(key, prefix), "k_tokens"), 10, 32)
			if err != nil || k <= 0 {
				continue
			}
			suffix := strings.TrimPrefix(key, "input_cost_per_token")
			tier := rates(suffix, base)
			if base.Input > 0 {
				factor := tier.Input / base.Input
				if row["cache_read_input_token_cost"+suffix] == nil {
					tier.Read = base.Read * factor
				}
				if row["cache_creation_input_token_cost"+suffix] == nil {
					tier.Write = base.Write * factor
				}
			}
			price.Long = append(price.Long, ContextRates{Above: k * 1000, Rates: tier})
		}
		// Explicit Terra rules override any LiteLLM above-Nk fields, including
		// an explicit zero threshold that disables the ladder.
		if row["long_context_input_token_threshold"] != nil {
			var rule struct {
				Above     int64   `json:"long_context_input_token_threshold"`
				Inclusive bool    `json:"long_context_threshold_inclusive"`
				Input     float64 `json:"long_context_input_cost_multiplier"`
				Output    float64 `json:"long_context_output_cost_multiplier"`
				Read      float64 `json:"long_context_cache_read_cost_multiplier"`
			}
			if json.Unmarshal(raw, &rule) != nil || rule.Above < 0 || rule.Input < 0 || rule.Output < 0 || rule.Read < 0 {
				invalid = true
			}
			price.Long = nil
			if rule.Above > 0 {
				if rule.Inclusive {
					rule.Above--
				}
				if rule.Input == 0 {
					rule.Input = 1
				}
				if rule.Output == 0 {
					rule.Output = 1
				}
				if rule.Read == 0 {
					rule.Read = rule.Input
				}
				price.Long = []ContextRates{{Above: rule.Above, Rates: TokenRates{Input: base.Input * rule.Input, Output: base.Output * rule.Output, Read: base.Read * rule.Read, Write: base.Write * rule.Input}}}
			}
		}
		if invalid {
			return nil, fmt.Errorf("invalid token price for %q", name)
		}
		sort.Slice(price.Long, func(i, j int) bool { return price.Long[i].Above < price.Long[j].Above })
		out[name] = price
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("catalog has no token prices")
	}
	return out, nil
}
