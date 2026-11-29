package ollama

import (
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
)

// Real numbers measured on an RTX 4060 Ti with Ollama 0.40.19,
// OLLAMA_KV_CACHE_TYPE=q8_0 and flash attention (29.11.2026).
var (
	qwen3 = provider.ModelInfo{ID: "qwen3", SizeBytes: 5027793060,
		Arch: provider.ArchInfo{Layers: 36, KVHeads: 8, HeadDim: 128, KeyLen: 128, ValueLen: 128}}
	qwen35 = provider.ModelInfo{ID: "qwen35", SizeBytes: 5_600_000_000,
		Arch: provider.ArchInfo{Layers: 32, KVHeads: 4, HeadDim: 256, KeyLen: 256, ValueLen: 256, KVLayers: 8}}
	measured = map[string]map[int]int64{
		"qwen3":  {4096: 5108830042, 16384: 6084005722, 32768: 7957234316},
		"qwen35": {4096: 5285504613, 16384: 5537162853, 32768: 5906261605},
	}
)

func within(t *testing.T, what string, got, want int64, pct float64) {
	t.Helper()
	diff := float64(got-want) / float64(want) * 100
	if diff > pct || diff < -pct {
		t.Errorf("%s: estimate %.2f GB, real %.2f GB (%+.1f%%, allowed ±%.0f%%)", what, float64(got)/1e9, float64(want)/1e9, diff, pct)
	}
}

func TestHybridArchFromShow(t *testing.T) {
	mi := infoFromShow("q", showResponse{ModelInfo: map[string]any{
		"general.architecture":           "qwen35",
		"qwen35.block_count":             float64(32),
		"qwen35.attention.head_count":    float64(16),
		"qwen35.attention.head_count_kv": float64(4),
		"qwen35.attention.key_length":    float64(256),
		"qwen35.attention.value_length":  float64(256),
		"qwen35.full_attention_interval": float64(4),
		"qwen35.attention.recurrent_layers": []any{true, true, true, false, true, true, true, false,
			true, true, true, false, true, true, true, false, true, true, true, false, true, true, true, false,
			true, true, true, false, true, true, true, false},
	}})
	if mi.Arch.CacheLayers() != 8 || mi.Arch.KVElementsPerToken() != 8*4*512 {
		t.Errorf("arch = %+v", mi.Arch)
	}
	// Without the per-layer list the interval gives the same answer.
	mi = infoFromShow("q", showResponse{ModelInfo: map[string]any{
		"general.architecture": "x", "x.block_count": float64(32), "x.full_attention_interval": float64(4),
	}})
	if mi.Arch.KVLayers != 8 {
		t.Errorf("interval: %+v", mi.Arch)
	}
}

func TestFormulaMatchesMeasurements(t *testing.T) {
	// Before anything is loaded, the formula must be within ~10% and must
	// not underestimate by much (underestimating hides CPU spill).
	e := &VRAMEstimator{KVType: "q8_0"}
	for _, mi := range []provider.ModelInfo{qwen3, qwen35} {
		for ctx, real := range measured[mi.ID] {
			est, fromMeasure := e.Estimate(mi, ctx)
			if fromMeasure {
				t.Fatal("no measurement given")
			}
			within(t, mi.ID+" formula", est, real, 10)
			if est < real*97/100 {
				t.Errorf("%s at %d: formula underestimates (%d < %d)", mi.ID, ctx, est, real)
			}
		}
	}
	// The hybrid model costs about a quarter per token.
	p3, _ := e.PerToken(qwen3)
	p35, _ := e.PerToken(qwen35)
	if r := p3 / p35; r < 3.5 || r > 5 {
		t.Errorf("per-token ratio qwen3/qwen35 = %.1f", r)
	}
}

func TestMeasurementsImproveTheEstimate(t *testing.T) {
	// qwen35 stays fully on the GPU: memory grows linearly with the context.
	e := &VRAMEstimator{KVType: "q8_0"}
	e.Observe("qwen35", 4096, measured["qwen35"][4096])
	est, fromMeasure := e.Estimate(qwen35, 32768)
	if !fromMeasure {
		t.Error("measurement not used")
	}
	within(t, "qwen35 one measurement", est, measured["qwen35"][32768], 5)
	e.Observe("qwen35", 16384, measured["qwen35"][16384])
	est, _ = e.Estimate(qwen35, 32768)
	within(t, "qwen35 two measurements", est, measured["qwen35"][32768], 3)
	if _, m := e.PerToken(qwen35); !m {
		t.Error("per-token cost not measured after two observations")
	}

	// qwen3 at 32K spilled to the CPU (6.2 of 8.0 GB on the GPU), where
	// Ollama's size grows faster than linearly. The estimate cannot match
	// it, but it must still say "does not fit" for the ~6.9 GB available.
	e = &VRAMEstimator{KVType: "q8_0"}
	e.Observe("qwen3", 4096, measured["qwen3"][4096])
	e.Observe("qwen3", 16384, measured["qwen3"][16384])
	within(t, "qwen3 16K", func() int64 { v, _ := e.Estimate(qwen3, 16384); return v }(), measured["qwen3"][16384], 1)
	if est, _ := e.Estimate(qwen3, 32768); est <= 6_900_000_000 {
		t.Errorf("qwen3 at 32K estimated %.2f GB: would wrongly fit", float64(est)/1e9)
	}
}

func TestFitContext(t *testing.T) {
	e := &VRAMEstimator{KVType: "q8_0"}
	e.Observe("qwen3", 4096, measured["qwen3"][4096])
	e.Observe("qwen3", 16384, measured["qwen3"][16384])
	// ~6.9 GB free for the model on an 8 GB card with the desktop running.
	avail := int64(6_900_000_000)
	sizes := []int{4096, 8192, 16384, 24576, 32768, 40960}
	if got := e.FitContext(qwen3, avail, sizes); got != 24576 {
		t.Errorf("qwen3 fits %d", got)
	}
	if got := e.FitContext(qwen35, avail, sizes); got != 40960 {
		t.Errorf("qwen35 fits %d", got)
	}
	if got := e.FitContext(qwen3, 1_000_000_000, sizes); got != 0 {
		t.Errorf("nothing should fit 1 GB, got %d", got)
	}
}
