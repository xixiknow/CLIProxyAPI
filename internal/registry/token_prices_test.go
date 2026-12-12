package registry

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPricingCatalogRefreshKeepsLastGoodRates(t *testing.T) {
	old := refreshedPrices.Load()
	defer refreshedPrices.Store(old)
	file := filepath.Join(t.TempDir(), "prices.json")
	refresh := func(data string) error {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		raw, err := pricingCatalogUpdater.fetch(context.Background(), file)
		if err != nil {
			t.Fatal(err)
		}
		_, err = pricingCatalogUpdater.publish(raw)
		return err
	}
	if err := refresh(`{"example":{"input_cost_per_token":0.000002,"output_cost_per_token":0.000004,"input_cost_per_token_above_128k_tokens":0.000003,"output_cost_per_token_priority":0.000006}}`); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{}`, `null`, `{"example":{"input_cost_per_token":-1,"output_cost_per_token":1}}`} {
		if refresh(bad) == nil {
			t.Fatal("accepted invalid catalog")
		}
	}
	p, src, ok := LookupTokenPrice("example")
	if !ok || src != "catalog" || p.Base.Input != 2 || p.Priority.Output != 6 || len(p.Long) != 1 || p.Long[0].Above != 128000 || p.Long[0].Rates.Input != 3 {
		t.Fatalf("bad rates: %+v", p)
	}
	if _, src, ok := LookupTokenPrice("gpt-5.4-mini"); !ok || src != "embedded" {
		t.Fatal("missing fallback")
	}
}
