package usageledger

import (
	"math"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestEstimateDiagnosticCost(t *testing.T) {
	prices := map[string]config.ModelPriceConfig{
		"diagnostic-fixture": {
			InputPerMillion: 2, CacheReadPerMillion: 1, OutputPerMillion: 4,
			LongThreshold: 100, LongInputMultiplier: 2, LongOutputMultiplier: 3,
		},
	}
	for _, tc := range []struct {
		model                 string
		input, cached, output int64
		want                  float64
		known                 bool
	}{
		{"diagnostic-fixture", 100, 40, 10, 0.0002, true},
		{"diagnostic-fixture", 101, 40, 10, 0.000444, true},
		{"diagnostic-fixture", 0, 0, 0, 0, true},
		{"diagnostic-fixture", 1, 2, 0, 0, false},
		{"unpriced-diagnostic-fixture", 100, 40, 10, 0, false},
	} {
		got, known := EstimateDiagnosticCost(prices, tc.model, tc.input, tc.cached, tc.output)
		if known != tc.known || math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("estimate for %+v = (%v, %v)", tc, got, known)
		}
	}
}
