package main

import (
	"math"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

func TestComputeTokenCostUSD(t *testing.T) {
	cfg := PricingConfig{Currency: "CNY", GlobalMultiplier: 1.5}
	price := ResolvedModelPrice{
		Model:        "claude-sonnet-5",
		Source:       "custom",
		Input:        3.0,
		Output:       15.0,
		CacheRead:    0.3,
		CacheWrite:   3.75,
		CacheWrite1h: 6.0,
		Multiplier:   0.8,
		Priced:       true,
	}
	tokens := sessions.Tokens{
		Input:        1_000_000,
		Output:       200_000,
		CacheRead:    500_000,
		CacheWrite:   300_000, // 200k 5m + 100k 1h
		CacheWrite1h: 100_000,
	}
	// Base: 3.0 + 3.0 + 0.15 + 0.2*3.75 (0.75) + 0.1*6.0 (0.60) = 7.50
	// Effective mult: 1.5 * 0.8 = 1.2 => 9.00
	got := computeTokenCostUSD(cfg, price, tokens)
	if math.Abs(got-9.0) > 1e-9 {
		t.Fatalf("cost = %v, want 9.0", got)
	}

	// Unpriced model must return 0.
	unpriced := ResolvedModelPrice{Model: "unknown-model", Priced: false}
	if got := computeTokenCostUSD(cfg, unpriced, tokens); got != 0 {
		t.Fatalf("unpriced cost = %v, want 0", got)
	}
}

func TestPricingConfigPersistenceAndOverride(t *testing.T) {
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", root)
	} else {
		t.Setenv("XDG_CACHE_HOME", root)
	}
	pricingMu.Lock()
	pricingCache.loaded = false
	pricingCache.memo = nil
	pricingMu.Unlock()

	saved, err := savePricingConfig(PricingConfig{
		Currency:         "USD",
		CustomFxRate:     7.35,
		GlobalMultiplier: 0.8,
		Overrides: map[string]ModelPriceOverride{
			"my-relay/custom-x": {Input: 1.2, Output: 4.8, CacheRead: 0.1, CacheWrite: 1.5, Multiplier: 1.25},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Currency != "USD" || saved.CustomFxRate != 7.35 || saved.GlobalMultiplier != 0.8 {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	pricingMu.Lock()
	pricingCache.loaded = false
	pricingCache.memo = nil
	pricingMu.Unlock()

	reloaded := loadPricingConfig()
	resolved := resolveModelPrice(reloaded, "my-relay/custom-x")
	if !resolved.Priced || resolved.Source != "custom" || resolved.Input != 1.2 || resolved.Multiplier != 1.25 {
		t.Fatalf("unexpected resolved price: %+v", resolved)
	}
}
