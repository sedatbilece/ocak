package tui

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
)

// TestLiveStatusAndSpill is the stage 4 acceptance check, run against the
// real GPU and Ollama: the status bar refreshes every 2 s and a model that
// does not fit in VRAM triggers the CPU-spill warning. It loads
// OCAK_SPILL_MODEL (default qwen3 8B) at num_ctx 32768, which does not fit
// an 8 GB card. Skipped unless OCAK_LIVE=1.
//
//	OCAK_LIVE=1 go test ./internal/tui -run Live -v -timeout 10m
func TestLiveStatusAndSpill(t *testing.T) {
	if os.Getenv("OCAK_LIVE") == "" {
		t.Skip("set OCAK_LIVE=1 to run against the real GPU and Ollama")
	}
	model := os.Getenv("OCAK_SPILL_MODEL")
	if model == "" {
		model = "huihui_ai/qwen3-abliterated:8b"
	}
	cfg := config.Default()
	cfg.Local.Model = model
	cfg.Models[model] = config.ModelProfile{NumCtx: 32768, NumPredict: 64}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := New(Options{
		Config: cfg, Provider: ollama.New(cfg.Local.Host, model), Version: "live", Workdir: t.TempDir(),
		Monitor: true, Context: ctx,
	})
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan tea.Model, 1)
	go func() {
		final, err := p.Run()
		if err != nil {
			t.Error(err)
		}
		done <- final
	}()

	p.Send(tea.WindowSizeMsg{Width: 140, Height: 40})
	time.Sleep(500 * time.Millisecond)
	for _, r := range "Say hi in one word." {
		p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	p.Send(tea.KeyMsg{Type: tea.KeyEnter})
	start := time.Now()

	// Wait for the reply and at least two status polls after it.
	time.Sleep(45 * time.Second)
	p.Quit()
	final := (<-done).(Model)
	took := time.Since(start)

	t.Logf("GPU samples: %d in %s · status polls: %d", final.gpuSamples, took.Round(time.Second), final.polls)
	t.Logf("status bar:\n%s", renderStatus(final.statusInfo(), 140))
	out := final.renderEntries()
	t.Logf("conversation:\n%s", out)

	if final.gpu == nil {
		t.Fatalf("no GPU data (%s)", final.gpuNote)
	}
	// 2 s interval: about one sample every 2 s.
	if want := int(took/(2*time.Second)) - 3; final.gpuSamples < want {
		t.Errorf("%d GPU samples in %s, want >= %d", final.gpuSamples, took.Round(time.Second), want)
	}
	if final.polls < 5 {
		t.Errorf("only %d model status polls", final.polls)
	}
	if final.provStatus.State != provider.StateReady || final.provStatus.ContextLength != 32768 {
		t.Errorf("model status = %+v", final.provStatus)
	}
	if !strings.Contains(out, "% on the CPU") {
		t.Error("no CPU-spill warning")
	}
	avail, ok := final.vramAvailable()
	t.Logf("modelInfo.ID=%q avail=%.2f GB (%v) · warning now: %s", final.modelInfo.ID, float64(avail)/1e9, ok, final.spillWarning(final.provStatus))
	if !strings.Contains(out, "would fit") {
		t.Error("the spill warning has no context suggestion")
	}
}
