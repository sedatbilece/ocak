package openrouter

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

// The model catalog (PLAN.md C2) is fetched from /models and cached on disk
// for 24 hours, so opening the picker or estimating a switch's cost does not
// hit the network every time.

const catalogTTL = 24 * time.Hour

type catalogFile struct {
	Fetched time.Time   `json:"fetched"`
	Models  []wireModel `json:"models"`
}

// DefaultCacheDir is where the catalog is cached: %LOCALAPPDATA%\ocak on
// Windows, ~/.cache/ocak elsewhere.
func DefaultCacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "ocak")
}

func (p *Provider) cachePath() string {
	if p.cacheDir == "" {
		return ""
	}
	return filepath.Join(p.cacheDir, "openrouter-models.json")
}

// catalog returns the model list: from memory, then the disk cache when it
// is fresh, then the API. A stale cache is still used if the API fails.
func (p *Provider) catalog(ctx context.Context) ([]wireModel, error) {
	p.mu.Lock()
	if p.models != nil && time.Since(p.fetched) < catalogTTL {
		ms := p.models
		p.mu.Unlock()
		return ms, nil
	}
	p.mu.Unlock()

	var cached catalogFile
	if path := p.cachePath(); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &cached)
		}
	}
	if len(cached.Models) > 0 && time.Since(cached.Fetched) < catalogTTL {
		p.setCatalog(cached.Models, cached.Fetched)
		return cached.Models, nil
	}

	fresh, err := p.Client().Models(ctx)
	if err != nil {
		if len(cached.Models) > 0 {
			p.setCatalog(cached.Models, cached.Fetched)
			return cached.Models, nil
		}
		return nil, err
	}
	now := time.Now()
	p.setCatalog(fresh, now)
	if path := p.cachePath(); path != "" {
		if data, err := json.Marshal(catalogFile{Fetched: now, Models: fresh}); err == nil {
			_ = os.MkdirAll(filepath.Dir(path), 0o755)
			tmp := path + ".tmp"
			if os.WriteFile(tmp, data, 0o644) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
	return fresh, nil
}

func (p *Provider) setCatalog(ms []wireModel, fetched time.Time) {
	p.mu.Lock()
	p.models, p.fetched = ms, fetched
	p.mu.Unlock()
}

// info maps a catalog entry to ModelInfo. Prices come per token as strings
// and are stored per 1M tokens.
func info(w wireModel) provider.ModelInfo {
	mi := provider.ModelInfo{
		ID:                  w.ID,
		DisplayName:         w.Name,
		ContextLength:       w.ContextLength,
		MaxOutput:           w.TopProvider.MaxCompletionTokens,
		PricePromptPerM:     perMillion(w.Pricing.Prompt),
		PriceCompletionPerM: perMillion(w.Pricing.Completion),
		PriceVaries:         negative(w.Pricing.Prompt) || negative(w.Pricing.Completion),
	}
	if mi.ContextLength == 0 {
		mi.ContextLength = w.TopProvider.ContextLength
	}
	for _, sp := range w.SupportedParameters {
		switch sp {
		case "tools":
			mi.SupportsTools = true
		case "reasoning", "include_reasoning":
			mi.SupportsThink = true
		}
	}
	for _, m := range w.Architecture.InputModalities {
		if m == "image" {
			mi.SupportsVision = true
		}
	}
	return mi
}

func negative(s string) bool {
	v, err := strconv.ParseFloat(s, 64)
	return err == nil && v < 0
}

func perMillion(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 { // "-1" marks a router model with variable price
		return 0
	}
	return v * 1e6
}

// ListModels returns the catalog sorted by id.
func (p *Provider) ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	ms, err := p.catalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.ModelInfo, 0, len(ms))
	for _, w := range ms {
		out = append(out, info(w))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
