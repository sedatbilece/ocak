package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/telemetry"
)

var testGPU = telemetry.GPUStats{Name: "NVIDIA GeForce RTX 4060 Ti", Util: 54, MemUsedMB: 6592, MemTotalMB: 8188, TempC: 61, PowerW: 120}

func TestStatusBarTwoLinesLocal(t *testing.T) {
	g := testGPU
	s := statusInfo{
		Side: config.SideLocal, Mode: config.ModeBuild, Model: "qwen35-coder:latest", State: provider.StateReady,
		ContextUsed: 7200, ContextMax: 49152, TokPerSec: 49, LoadedLeft: 28 * time.Minute,
		GPU: &g, GPUFrac: 1, ModelBytes: 6_300_000_000,
	}
	out := renderStatus(s, 160)
	lines := strings.Split(out, "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines:\n%s", len(lines), out)
	}
	for _, want := range []string{"loaded 28m", "7.2K/48K"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("line 1 missing %q: %s", want, lines[0])
		}
	}
	for _, want := range []string{"RTX 4060 Ti", "54%", "VRAM 6.4/8.0 GB", "61°C", "120 W", "model 6.3 GB · 100% GPU", "49 tok/s"} {
		if !strings.Contains(lines[1], want) {
			t.Errorf("line 2 missing %q: %s", want, lines[1])
		}
	}
	for _, w := range []int{60, 100, 160} {
		for i, l := range strings.Split(renderStatus(s, w), "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d line %d: %d cells", w, i, lipgloss.Width(l))
			}
		}
	}

	// Spilled to the CPU, no GPU monitor.
	s.GPU, s.GPUNote, s.GPUFrac = nil, "n/a (no nvidia-smi)", 0.78
	line2 := strings.Split(renderStatus(s, 160), "\n")[1]
	if !strings.Contains(line2, "GPU n/a (no nvidia-smi)") || !strings.Contains(line2, "model GPU 78% / CPU 22%") {
		t.Errorf("spill line: %s", line2)
	}

	// The cloud side keeps one line.
	s.Side = config.SideCloud
	if n := strings.Count(renderStatus(s, 160), "\n"); n != 0 {
		t.Errorf("cloud status has %d extra lines", n)
	}
}

func TestSpillWarningOnceWithSuggestion(t *testing.T) {
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	m, _ := newLocalModel(t, cfg, "")
	g := testGPU
	g.MemUsedMB = 7454 // the model's 6.2 GB + ~1.2 GB for the desktop
	m.gpu = &g
	m.modelInfo = provider.ModelInfo{ID: "big:8b", ContextLength: 40960, SizeBytes: 5027793060,
		Arch: provider.ArchInfo{Layers: 36, KVHeads: 8, HeadDim: 128}}
	m.vram.KVType = "q8_0"
	m.vram.Observe("big:8b", 4096, 5108830042)
	m.vram.Observe("big:8b", 16384, 6084005722)

	st := provider.Status{Model: "big:8b", State: provider.StateReady, ContextLength: 32768,
		SizeBytes: 7957234316, SizeVRAM: 6209520270, ExpiresAt: time.Now().Add(30 * time.Minute)}
	m.handleStatus(statusMsg{st: st})
	m.handleStatus(statusMsg{st: st}) // the 5 s poll sees the same state again
	out := m.renderEntries()
	if n := strings.Count(out, "% on the CPU"); n != 1 {
		t.Fatalf("warned %d times:\n%s", n, out)
	}
	if !strings.Contains(out, "big:8b is 22% on the CPU") || !strings.Contains(out, "num_ctx 16K would fit") {
		t.Errorf("warning:\n%s", out)
	}
	// The loaded size was learned for later estimates.
	if est, measured := m.vram.Estimate(m.modelInfo, 32768); !measured || est != 7957234316 {
		t.Errorf("estimate after observing = %d (measured %v)", est, measured)
	}
}

func TestSpillWarningWaitsForGPUData(t *testing.T) {
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	m, _ := newLocalModel(t, cfg, "")
	m.modelInfo = provider.ModelInfo{ID: "big:8b", ContextLength: 40960, SizeBytes: 5027793060,
		Arch: provider.ArchInfo{Layers: 36, KVHeads: 8, HeadDim: 128}}
	st := provider.Status{Model: "big:8b", State: provider.StateReady, ContextLength: 32768, SizeBytes: 7957234316, SizeVRAM: 6209520270}

	m.handleStatus(statusMsg{st: st}) // the GPU monitor has not reported yet
	if strings.Contains(m.renderEntries(), "on the CPU") {
		t.Fatal("warned before the GPU data arrived")
	}
	g := testGPU
	g.MemUsedMB = 7454
	m.gpu = &g
	m.handleStatus(statusMsg{st: st})
	if out := m.renderEntries(); !strings.Contains(out, "on the CPU") || !strings.Contains(out, "would fit") {
		t.Errorf("warning after GPU data:\n%s", out)
	}

	// Without GPU data at all, it still warns after two more polls.
	m2, _ := newLocalModel(t, cfg, "")
	for i := 0; i < 3; i++ {
		m2.handleStatus(statusMsg{st: st})
	}
	if n := strings.Count(m2.renderEntries(), "on the CPU"); n != 1 {
		t.Errorf("no-GPU case warned %d times", n)
	}
}

func TestStatusErrorsAreNotRepeated(t *testing.T) {
	m, _ := newLocalModel(t, config.Default(), "")
	before := strings.Count(m.renderEntries(), "provider status:")
	for i := 0; i < 3; i++ {
		m.handleStatus(statusMsg{err: errTest("ollama is not reachable")})
	}
	if n := strings.Count(m.renderEntries(), "provider status:") - before; n != 1 {
		t.Errorf("error shown %d times", n)
	}
	m.handleStatus(statusMsg{st: provider.Status{State: provider.StateUnloaded}})
	if !strings.Contains(m.renderEntries(), "Ollama is reachable again") {
		t.Error("no recovery note")
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }

func TestVRAMNoteInSettingsPanel(t *testing.T) {
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	m, _ := newLocalModel(t, cfg, "")
	g := testGPU
	g.MemUsedMB = 1200 // nothing loaded: ~6.6 GB free for the model
	m.gpu = &g
	mi := provider.ModelInfo{ID: "big:8b", SizeBytes: 5027793060, Arch: provider.ArchInfo{Layers: 36, KVHeads: 8, HeadDim: 128}}
	m.vram.KVType = "q8_0"

	note, _ := m.vramNote(mi, 8192)
	if !strings.HasPrefix(note, "~5.") || !strings.Contains(note, "free VRAM") || strings.Contains(note, "spills") {
		t.Errorf("8K note = %q", note)
	}
	note, _ = m.vramNote(mi, 32768)
	if !strings.Contains(note, "spills to CPU") {
		t.Errorf("32K note = %q", note)
	}
	m.gpu = nil
	if note, _ = m.vramNote(mi, 8192); !strings.Contains(note, "GPU size unknown") {
		t.Errorf("no GPU note = %q", note)
	}
}

func TestLayoutFollowsStatusHeight(t *testing.T) {
	m := newTestModel() // local side, two status lines
	local := m.vp.Height
	m = press(m, keyOf(0)) // no-op key keeps state
	m.applySide(config.SideCloud, "")
	if m.vp.Height != local+1 {
		t.Errorf("viewport %d on cloud, %d on local", m.vp.Height, local)
	}
}

func TestStatusShowsContextOcakSendsAndPendingReload(t *testing.T) {
	s := statusInfo{Side: config.SideLocal, Mode: config.ModeBuild, Model: "q", State: provider.StateReady,
		ContextUsed: 10700, ContextMax: 49152, LoadedCtx: 16384, GPUFrac: -1}
	out := renderStatus(s, 160)
	if !strings.Contains(out, "10.7K/48K") || !strings.Contains(out, "loaded 16K → 48K next message") {
		t.Errorf("status:\n%s", out)
	}
	s.LoadedCtx = 49152
	if out := renderStatus(s, 160); strings.Contains(out, "next message") {
		t.Errorf("reload shown although sizes match:\n%s", out)
	}
}
