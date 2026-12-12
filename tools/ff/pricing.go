package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// ModelPriceOverride stores a user-customized price in USD per million tokens.
type ModelPriceOverride struct {
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	CacheWrite1h float64 `json:"cacheWrite1h,omitempty"`
	Multiplier   float64 `json:"multiplier,omitempty"` // 0 means inherit 1.0
}

// PricingConfig is persisted at %LOCALAPPDATA%\FileFeed\pricing.json.
type PricingConfig struct {
	Currency         string                        `json:"currency"`         // "CNY" or "USD"
	CustomFxRate     float64                       `json:"customFxRate"`     // 0 = use auto fx rate
	GlobalMultiplier float64                       `json:"globalMultiplier"` // default 1.0
	Overrides        map[string]ModelPriceOverride `json:"overrides"`
}

// ResolvedModelPrice is the effective unit pricing resolved for one model ID.
type ResolvedModelPrice struct {
	Model        string  `json:"model"`
	DisplayName  string  `json:"displayName,omitempty"`
	Source       string  `json:"source"` // "custom" | "catalog" | "unpriced"
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	CacheWrite1h float64 `json:"cacheWrite1h,omitempty"`
	Multiplier   float64 `json:"multiplier"`
	Priced       bool    `json:"priced"`
}

// CatalogModelEntry is one searchable entry from the models.dev catalog.
type CatalogModelEntry struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Provider    string  `json:"provider"`
	Input       float64 `json:"input"`
	Output      float64 `json:"output"`
	CacheRead   float64 `json:"cacheRead"`
	CacheWrite  float64 `json:"cacheWrite"`
	CacheWrite1h float64 `json:"cacheWrite1h,omitempty"`
}

// PricingState is the complete billing & model price snapshot sent to the UI.
type PricingState struct {
	Config           PricingConfig                 `json:"config"`
	CNYPerUSD        float64                       `json:"cnyPerUsd"`
	FxUpdatedAt      string                        `json:"fxUpdatedAt,omitempty"`
	FxStale          bool                          `json:"fxStale"`
	CatalogUpdatedAt string                        `json:"catalogUpdatedAt,omitempty"`
	CatalogCount     int                           `json:"catalogCount"`
	Models           map[string]ResolvedModelPrice `json:"models"`
}

// modelUsageRow captures one model's token & cost contribution inside a session or heatmap bucket.
type modelUsageRow struct {
	Model        string  `json:"model"`
	Input        int     `json:"input"`
	Output       int     `json:"output"`
	CacheRead    int     `json:"cacheRead"`
	CacheWrite   int     `json:"cacheWrite"`
	CacheWrite1h int     `json:"cacheWrite1h,omitempty"`
	CostUSD      float64 `json:"costUsd"`
	Priced       bool    `json:"priced"`
}

var (
	datedModelSuffix = regexp.MustCompile(`-(?:20\d{2}-?\d{2}-?\d{2}|\d{4})$`)
	catalogProviders = []string{
		"anthropic", "openai", "google", "deepseek", "xai", "zai",
		"moonshotai", "alibaba", "mistral", "minimax", "openrouter",
		"opencode", "vercel", "fireworks-ai", "togetherai",
	}
	pricingMu    sync.RWMutex
	pricingCache struct {
		loaded  bool
		cfg     PricingConfig
		gen     int64
		catGen  int64
		memo    map[string]ResolvedModelPrice
		seeded  bool
	}
)

func defaultPricingConfig() PricingConfig {
	return PricingConfig{
		Currency:         "CNY",
		CustomFxRate:     0,
		GlobalMultiplier: 1.0,
		Overrides:        map[string]ModelPriceOverride{},
	}
}

func normalizePricingConfig(cfg PricingConfig) PricingConfig {
	if cfg.Currency != "USD" && cfg.Currency != "CNY" {
		cfg.Currency = "CNY"
	}
	if cfg.GlobalMultiplier <= 0 {
		cfg.GlobalMultiplier = 1.0
	}
	if cfg.CustomFxRate < 0 {
		cfg.CustomFxRate = 0
	}
	if cfg.Overrides == nil {
		cfg.Overrides = map[string]ModelPriceOverride{}
	}
	return cfg
}

func pricingConfigPath() string {
	root, err := appData()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "pricing.json")
}

func loadPricingConfig() PricingConfig {
	pricingMu.RLock()
	if pricingCache.loaded {
		cfg := pricingCache.cfg
		pricingMu.RUnlock()
		return cfg
	}
	pricingMu.RUnlock()

	cfg := defaultPricingConfig()
	if p := pricingConfigPath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			var disk PricingConfig
			if json.Unmarshal(b, &disk) == nil {
				cfg = normalizePricingConfig(disk)
			}
		}
	}
	pricingMu.Lock()
	pricingCache.cfg = cfg
	pricingCache.loaded = true
	pricingCache.memo = map[string]ResolvedModelPrice{}
	pricingMu.Unlock()
	return cfg
}

func savePricingConfig(cfg PricingConfig) (PricingConfig, error) {
	cfg = normalizePricingConfig(cfg)
	p := pricingConfigPath()
	if p != "" {
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			return cfg, err
		}
		if err := writeAtomic(p, func(w io.Writer) error {
			enc := json.NewEncoder(w)
			enc.SetIndent("", "  ")
			return enc.Encode(cfg)
		}); err != nil {
			return cfg, err
		}
	}
	pricingMu.Lock()
	pricingCache.cfg = cfg
	pricingCache.loaded = true
	pricingCache.gen++
	pricingCache.memo = map[string]ResolvedModelPrice{}
	pricingMu.Unlock()
	return cfg, nil
}

func ensureCatalogSeeded() {
	pricingMu.Lock()
	if pricingCache.seeded {
		pricingMu.Unlock()
		return
	}
	pricingCache.seeded = true
	pricingMu.Unlock()
	catalog.Seed()
}

func makersForModel(id string) []string {
	for _, m := range []struct{ prefix, provider string }{
		{"claude", "anthropic"}, {"gpt", "openai"}, {"o1", "openai"}, {"o3", "openai"}, {"o4", "openai"},
		{"codex", "openai"}, {"gemini", "google"}, {"deepseek", "deepseek"}, {"grok", "xai"},
		{"glm", "zai"}, {"kimi", "moonshotai"}, {"qwen", "alibaba"}, {"mistral", "mistral"},
		{"devstral", "mistral"}, {"minimax", "minimax"},
	} {
		if strings.HasPrefix(id, m.prefix) {
			return []string{m.provider}
		}
	}
	return nil
}

func lookupCatalogPrice(model string) (catalog.Price, bool) {
	ensureCatalogSeeded()
	m := strings.TrimSpace(model)
	if m == "" {
		return catalog.Price{}, false
	}
	bare := strings.ToLower(m[strings.LastIndexByte(m, '/')+1:])
	candidates := []string{bare}
	if stripped := datedModelSuffix.ReplaceAllString(bare, ""); stripped != "" && stripped != bare {
		candidates = append(candidates, stripped)
	}
	if pn := provider.PricedName(bare); pn != "" && pn != bare {
		candidates = append(candidates, pn)
	}
	if trimmed, ok := strings.CutSuffix(bare, "-build"); ok && trimmed != "" {
		candidates = append(candidates, trimmed)
	}

	// 1. Official maker catalog first (same logic as Magpie's sessions.priceOf).
	for _, id := range candidates {
		if mk := makersForModel(id); len(mk) > 0 {
			if pr, ok := catalog.PricedBy(mk, id); ok {
				return provider.AgyScoped(m, pr), true
			}
		}
	}
	// 2. Grok Build fast variant (2x).
	if base, ok := provider.GrokBuildFast(bare); ok {
		if pr, ok := catalog.PricedBy(makersForModel(base), base); ok {
			return pr.Times(provider.GrokFastTimes), true
		}
	}
	// 3. Canonical maker lookup across all labs in models.dev.
	for _, id := range candidates {
		if pr, ok := catalog.MakerPriced(catalogProviders, id); ok {
			return provider.AgyScoped(m, pr), true
		}
	}
	// 4. Broad fallback across major catalog providers (e.g. OpenRouter, OpenCode, etc.).
	for _, id := range candidates {
		if pr, ok := catalog.PricedBy(catalogProviders, id); ok {
			return provider.AgyScoped(m, pr), true
		}
	}
	return catalog.Price{}, false
}

func resolveModelPrice(cfg PricingConfig, model string) ResolvedModelPrice {
	key := strings.TrimSpace(model)
	if key == "" {
		return ResolvedModelPrice{Model: model, Source: "unpriced", Multiplier: 1}
	}
	catGen := catalog.Resets()
	pricingMu.RLock()
	if pricingCache.catGen == catGen && pricingCache.memo != nil {
		if cached, ok := pricingCache.memo[key]; ok {
			pricingMu.RUnlock()
			return cached
		}
	}
	pricingMu.RUnlock()

	bare := strings.ToLower(key[strings.LastIndexByte(key, '/')+1:])
	displayName := catalog.NameOf(bare)
	if displayName == "" {
		displayName = key
	}

	var out ResolvedModelPrice
	if ov, ok := cfg.Overrides[key]; ok {
		out = overrideToResolved(key, displayName, ov)
	} else if ov, ok := cfg.Overrides[bare]; ok {
		out = overrideToResolved(key, displayName, ov)
	} else if pr, ok := lookupCatalogPrice(key); ok {
		catalog.OneHourFor(bare, &pr)
		out = ResolvedModelPrice{
			Model:        key,
			DisplayName:  displayName,
			Source:       "catalog",
			Input:        pr.Input,
			Output:       pr.Output,
			CacheRead:    pr.CacheRead,
			CacheWrite:   pr.CacheWrite,
			CacheWrite1h: pr.CacheWrite1h,
			Multiplier:   1.0,
			Priced:       true,
		}
	} else {
		out = ResolvedModelPrice{
			Model:       key,
			DisplayName: displayName,
			Source:      "unpriced",
			Multiplier:  1.0,
			Priced:      false,
		}
	}

	pricingMu.Lock()
	if pricingCache.catGen != catGen || pricingCache.memo == nil {
		pricingCache.catGen = catGen
		pricingCache.memo = map[string]ResolvedModelPrice{}
	}
	pricingCache.memo[key] = out
	pricingMu.Unlock()
	return out
}

func overrideToResolved(model, displayName string, ov ModelPriceOverride) ResolvedModelPrice {
	mult := ov.Multiplier
	if mult <= 0 {
		mult = 1.0
	}
	cw1h := ov.CacheWrite1h
	if cw1h <= 0 && ov.CacheWrite > 0 && strings.Contains(strings.ToLower(model), "claude") {
		cw1h = 2 * ov.Input
	}
	return ResolvedModelPrice{
		Model:        model,
		DisplayName:  displayName,
		Source:       "custom",
		Input:        ov.Input,
		Output:       ov.Output,
		CacheRead:    ov.CacheRead,
		CacheWrite:   ov.CacheWrite,
		CacheWrite1h: cw1h,
		Multiplier:   mult,
		Priced:       true,
	}
}

func computeTokenCostUSD(cfg PricingConfig, price ResolvedModelPrice, t sessions.Tokens) float64 {
	if !price.Priced {
		return 0
	}
	cw1h := min(t.CacheWrite1h, t.CacheWrite)
	cw5m := max(0, t.CacheWrite-cw1h)
	cw1hPrice := price.CacheWrite1h
	if cw1hPrice <= 0 {
		cw1hPrice = price.CacheWrite
	}
	base := (float64(t.Input)*price.Input +
		float64(t.Output)*price.Output +
		float64(t.CacheRead)*price.CacheRead +
		float64(cw5m)*price.CacheWrite +
		float64(cw1h)*cw1hPrice) / 1_000_000.0
	mult := cfg.GlobalMultiplier
	if mult <= 0 {
		mult = 1.0
	}
	if price.Multiplier > 0 {
		mult *= price.Multiplier
	}
	return base * mult
}

func priceSessionModels(cfg PricingConfig, models []sessions.Model) ([]modelUsageRow, float64, int) {
	if len(models) == 0 {
		return nil, 0, 0
	}
	rows := make([]modelUsageRow, 0, len(models))
	var totalCost float64
	unpriced := 0
	for _, m := range models {
		t := m.Tokens
		if t.Input == 0 && t.Output == 0 && t.CacheRead == 0 && t.CacheWrite == 0 {
			continue
		}
		p := resolveModelPrice(cfg, m.Model)
		cost := computeTokenCostUSD(cfg, p, t)
		if p.Priced {
			totalCost += cost
		} else {
			unpriced++
		}
		rows = append(rows, modelUsageRow{
			Model:        m.Model,
			Input:        t.Input,
			Output:       t.Output,
			CacheRead:    t.CacheRead,
			CacheWrite:   t.CacheWrite,
			CacheWrite1h: t.CacheWrite1h,
			CostUSD:      cost,
			Priced:       p.Priced,
		})
	}
	return rows, totalCost, unpriced
}

func countCatalogModels() int {
	ensureCatalogSeeded()
	seen := map[string]bool{}
	for _, pid := range catalogProviders {
		for _, m := range catalog.ProviderShared(pid) {
			if m.Price != nil {
				seen[strings.ToLower(m.ID)] = true
			}
		}
	}
	return len(seen)
}

func buildPricingState(all []sessions.Managed) PricingState {
	ensureCatalogSeeded()
	cfg := loadPricingConfig()
	rate := fx.Soon()
	models := map[string]ResolvedModelPrice{}
	for _, s := range all {
		for _, m := range s.Models {
			if m.Model == "" {
				continue
			}
			if _, exists := models[m.Model]; !exists {
				models[m.Model] = resolveModelPrice(cfg, m.Model)
			}
		}
	}
	for id := range cfg.Overrides {
		if _, exists := models[id]; !exists {
			models[id] = resolveModelPrice(cfg, id)
		}
	}
	var catUpdated string
	if src := catalog.Source(); src != "" {
		if st, err := os.Stat(src); err == nil {
			catUpdated = st.ModTime().Local().Format(time.RFC3339)
		}
	}
	var fxUpdated string
	if !rate.At.IsZero() {
		fxUpdated = rate.At.Local().Format(time.RFC3339)
	}
	return PricingState{
		Config:           cfg,
		CNYPerUSD:        rate.CNYPerUSD,
		FxUpdatedAt:      fxUpdated,
		FxStale:          rate.Stale(),
		CatalogUpdatedAt: catUpdated,
		CatalogCount:     countCatalogModels(),
		Models:           models,
	}
}

func syncPricingCatalog(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var catErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		catErr = catalog.Sync(ctx)
	}()
	go func() {
		defer wg.Done()
		_ = fx.Get(ctx)
	}()
	wg.Wait()
	pricingMu.Lock()
	pricingCache.memo = map[string]ResolvedModelPrice{}
	pricingMu.Unlock()
	return catErr
}

func searchCatalogModels(query string, limit int) []CatalogModelEntry {
	ensureCatalogSeeded()
	if limit <= 0 {
		limit = 60
	}
	words := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	type scored struct {
		entry CatalogModelEntry
		score int
	}
	seen := map[string]bool{}
	var hits []scored
	for _, pid := range catalogProviders {
		for _, m := range catalog.ProviderShared(pid) {
			if m.Price == nil {
				continue
			}
			key := strings.ToLower(m.ID)
			if seen[key] {
				continue
			}
			hay := strings.ToLower(m.ID + " " + m.Name + " " + pid)
			score := 0
			matched := true
			for _, w := range words {
				if strings.EqualFold(m.ID, w) {
					score += 10
				} else if strings.HasPrefix(key, w) {
					score += 6
				} else if strings.Contains(key, w) {
					score += 4
				} else if strings.Contains(hay, w) {
					score += 2
				} else {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
			seen[key] = true
			pr := *m.Price
			catalog.OneHourFor(m.ID, &pr)
			hits = append(hits, scored{
				entry: CatalogModelEntry{
					ID:           m.ID,
					Name:         m.Name,
					Provider:     pid,
					Input:        pr.Input,
					Output:       pr.Output,
					CacheRead:    pr.CacheRead,
					CacheWrite:   pr.CacheWrite,
					CacheWrite1h: pr.CacheWrite1h,
				},
				score: score,
			})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].entry.ID < hits[j].entry.ID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]CatalogModelEntry, len(hits))
	for i, h := range hits {
		out[i] = h.entry
	}
	return out
}
