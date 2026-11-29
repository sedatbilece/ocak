package ollama

import (
	"math"
	"os"
	"strings"
	"sync"

	"github.com/sedatbilece/ocak/internal/provider"
)

// VRAM estimation (PLAN.md L5). A model's memory is roughly
//
//	weights + bytes-per-context-token × num_ctx
//
// The per-token cost is the KV cache (layers with a cache × KV heads ×
// (key+value length) × element size) plus compute buffers that also grow
// with the context. Measurements from /api/ps replace the formula as soon
// as they exist: one loaded size fixes the base, two sizes at different
// contexts fix the per-token cost too.

// kvElementSize returns bytes per KV element for OLLAMA_KV_CACHE_TYPE.
func kvElementSize(kvType string) float64 {
	switch strings.ToLower(strings.TrimSpace(kvType)) {
	case "q8_0":
		return 1.0625 // 8 bits + a 16-bit scale per 32 values
	case "q4_0":
		return 0.5625
	}
	return 2 // f16, Ollama's default
}

// KVCacheType returns the KV cache type Ollama is likely using. The server
// usually runs as the same user, so its environment matches ours.
func KVCacheType() string {
	if v := os.Getenv("OLLAMA_KV_CACHE_TYPE"); v != "" {
		return v
	}
	return "f16"
}

// graphOverhead covers compute buffers that grow with the context. Measured
// on qwen3 8B (+1%) and qwen3.5 9B (+18–29%) with q8_0 KV cache.
const graphOverhead = 1.2

type vramObs struct {
	ctx  int
	size int64
}

// VRAMEstimator predicts a model's memory at a given num_ctx. It learns
// from the sizes Ollama reports for loaded models.
type VRAMEstimator struct {
	KVType string // OLLAMA_KV_CACHE_TYPE; empty = KVCacheType()

	mu  sync.Mutex
	obs map[string][]vramObs
}

// Observe records a model's real size at a context length (from /api/ps).
func (e *VRAMEstimator) Observe(model string, ctx int, size int64) {
	if ctx <= 0 || size <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.obs == nil {
		e.obs = map[string][]vramObs{}
	}
	list := e.obs[model]
	for i, o := range list {
		if o.ctx == ctx {
			list[i].size = size
			return
		}
	}
	e.obs[model] = append(list, vramObs{ctx, size})
}

// PerToken returns the estimated bytes one context token costs, and whether
// it was measured.
func (e *VRAMEstimator) PerToken(mi provider.ModelInfo) (float64, bool) {
	e.mu.Lock()
	list := append([]vramObs(nil), e.obs[mi.ID]...)
	e.mu.Unlock()
	if len(list) >= 2 {
		lo, hi := list[0], list[0]
		for _, o := range list {
			if o.ctx < lo.ctx {
				lo = o
			}
			if o.ctx > hi.ctx {
				hi = o
			}
		}
		if hi.ctx > lo.ctx && hi.size > lo.size {
			return float64(hi.size-lo.size) / float64(hi.ctx-lo.ctx), true
		}
	}
	kv := e.KVType
	if kv == "" {
		kv = KVCacheType()
	}
	return float64(mi.Arch.KVElementsPerToken()) * kvElementSize(kv) * graphOverhead, false
}

// Estimate returns the model's expected memory in bytes at num_ctx, and
// whether it is based on a measurement of this model.
func (e *VRAMEstimator) Estimate(mi provider.ModelInfo, ctx int) (int64, bool) {
	perTok, _ := e.PerToken(mi)
	e.mu.Lock()
	list := append([]vramObs(nil), e.obs[mi.ID]...)
	e.mu.Unlock()
	if len(list) > 0 {
		// Base from the observation closest to the requested context.
		best := list[0]
		for _, o := range list {
			if abs(o.ctx-ctx) < abs(best.ctx-ctx) {
				best = o
			}
		}
		return best.size + int64(math.Round(perTok*float64(ctx-best.ctx))), true
	}
	if mi.SizeBytes <= 0 {
		return 0, false
	}
	// No measurement: the weights file is a slightly high base (3–7% above
	// what Ollama loads), which errs on the safe side.
	return mi.SizeBytes + int64(math.Round(perTok*float64(ctx))), false
}

// FitContext returns the largest of the given context sizes whose estimate
// fits in avail bytes, or 0 if none does.
func (e *VRAMEstimator) FitContext(mi provider.ModelInfo, avail int64, sizes []int) int {
	best := 0
	for _, n := range sizes {
		if est, _ := e.Estimate(mi, n); est > 0 && est <= avail && n > best {
			best = n
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
