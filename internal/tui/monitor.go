package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/telemetry"
)

// Live status for the local side (PLAN.md 7.3): nvidia-smi every 2 seconds
// for the GPU line, Ollama's /api/ps every 5 seconds for the model state.

const (
	gpuInterval    = 2 * time.Second
	statusInterval = 5 * time.Second
	vramReserve    = 300 << 20 // VRAM kept free for the driver and display
)

type gpuStartMsg struct {
	ch  <-chan telemetry.GPUStats
	err error
}

type gpuMsg struct {
	s  telemetry.GPUStats
	ok bool
}

type statusTickMsg struct{}

// monitorCmds starts the GPU watcher and the status poller.
func (m *Model) monitorCmds() tea.Cmd {
	if !m.opts.Monitor {
		return nil
	}
	var cmds []tea.Cmd
	switch m.cfg.Local.GPUMonitor {
	case "off":
		m.gpuNote = "monitor off"
	default: // "nvidia-smi"; "nvml" is not implemented yet and uses nvidia-smi
		ctx := m.opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		cmds = append(cmds, func() tea.Msg {
			ch, _, err := telemetry.Watch(ctx, gpuInterval)
			return gpuStartMsg{ch: ch, err: err}
		})
	}
	cmds = append(cmds, statusTick())
	return tea.Batch(cmds...)
}

func statusTick() tea.Cmd {
	return tea.Tick(statusInterval, func(time.Time) tea.Msg { return statusTickMsg{} })
}

func waitGPU(ch <-chan telemetry.GPUStats) tea.Cmd {
	return func() tea.Msg {
		s, ok := <-ch
		return gpuMsg{s: s, ok: ok}
	}
}

func (m *Model) handleGPUStart(msg gpuStartMsg) (Model, tea.Cmd) {
	switch {
	case errors.Is(msg.err, telemetry.ErrNoNvidiaSMI):
		m.gpuNote = "n/a (no nvidia-smi)"
		return *m, nil
	case msg.err != nil:
		m.gpuNote = "n/a"
		m.addEntry(entryError, "GPU monitor: "+msg.err.Error())
		return *m, nil
	}
	m.gpuCh = msg.ch
	return *m, waitGPU(msg.ch)
}

func (m *Model) handleGPU(msg gpuMsg) (Model, tea.Cmd) {
	if !msg.ok {
		m.gpu, m.gpuNote = nil, "monitor stopped"
		return *m, nil
	}
	s := msg.s
	m.gpu = &s
	m.gpuSamples++
	return *m, waitGPU(m.gpuCh)
}

// handleStatusTick polls the provider on the local side; the cloud side has
// its own status in stage 6.
func (m *Model) handleStatusTick() (Model, tea.Cmd) {
	// Ollama: model state and memory. OpenRouter: credit, which the provider
	// re-reads at most every 60 s and after each request.
	if _, ok := m.prov.(modelSetter); ok {
		return *m, tea.Batch(fetchStatus(m.prov), statusTick())
	}
	return *m, statusTick()
}

// handleStatus applies a provider status: learns the model's real memory
// use and warns once when the model does not fit in VRAM.
func (m *Model) handleStatus(msg statusMsg) (Model, tea.Cmd) {
	m.polls++
	if msg.err != nil {
		wasErr := m.provStatus.State == provider.StateError
		m.provStatus = provider.Status{Model: m.provStatus.Model, State: provider.StateError, Detail: msg.err.Error()}
		if !wasErr { // polling every 5 s must not repeat the same error
			m.addEntry(entryError, "provider status: "+msg.err.Error())
		}
		return *m, nil
	}
	if m.provStatus.State == provider.StateError && msg.st.State != provider.StateError && m.polls > 1 {
		name := "Ollama"
		if m.cfg.General.Side == config.SideCloud {
			name = "OpenRouter"
		}
		m.addEntry(entryNote, name+" is reachable again")
	}
	if m.provStatus.State == provider.StateLoading && msg.st.State == provider.StateUnloaded && m.streaming {
		msg.st.State = provider.StateLoading // still loading for the running request
	}
	m.provStatus = msg.st
	st := msg.st
	if st.State != provider.StateReady || st.SizeBytes <= 0 {
		return *m, nil
	}
	if st.ContextLength > 0 {
		m.vram.Observe(st.Model, st.ContextLength, st.SizeBytes)
	}
	if st.SizeVRAM < st.SizeBytes {
		key := fmt.Sprintf("%s@%d", st.Model, st.ContextLength)
		// At startup the first poll can arrive before the GPU sample or the
		// model details that the context suggestion needs: wait up to two
		// more polls (10 s) for them, then warn regardless.
		ready := (m.gpu != nil || m.gpuNote != "") && m.modelInfo.ID == st.Model
		if !m.spillWarned[key] && (ready || m.spillWaits[key] >= 2) {
			m.spillWarned[key] = true
			m.addEntry(entryWarning, m.spillWarning(st))
		} else if !ready {
			m.spillWaits[key]++
		}
	}
	return *m, nil
}

// spillWarning explains a model that partly runs on the CPU and suggests
// the largest context that would fit (PLAN.md L5).
func (m *Model) spillWarning(st provider.Status) string {
	gpu := int(st.GPUFraction()*100 + 0.5)
	msg := fmt.Sprintf("%s is %d%% on the CPU (%.1f of %.1f GB in VRAM at num_ctx %s), so replies are much slower.",
		st.Model, 100-gpu, float64(st.SizeVRAM)/1e9, float64(st.SizeBytes)/1e9, formatCtx(st.ContextLength))
	if avail, ok := m.vramAvailable(); ok && m.modelInfo.ID == st.Model {
		if fit := m.vram.FitContext(m.modelInfo, avail, contextChoices(m.modelInfo.ContextLength)); fit > 0 && fit < st.ContextLength {
			msg += fmt.Sprintf("\nnum_ctx %s would fit: /model → Context.", formatCtx(fit))
		} else if fit == 0 {
			msg += "\nEven the smallest context does not fit; free VRAM or pick a smaller model."
		}
	}
	return msg
}

// contextChoices are the context sizes offered for a model with max context.
func contextChoices(max int) []int {
	var out []int
	for _, n := range []int{4096, 8192, 12288, 16384, 24576, 32768, 49152, 65536, 98304, 131072} {
		if max <= 0 || n <= max {
			out = append(out, n)
		}
	}
	return out
}

// vramAvailable returns the VRAM the active model can use: the card's total
// minus what other programs use (the model's own VRAM counts as available)
// minus a small reserve. Without nvidia-smi it is unknown.
func (m *Model) vramAvailable() (int64, bool) {
	if m.gpu == nil {
		return 0, false
	}
	total := int64(m.gpu.MemTotalMB) << 20
	used := int64(m.gpu.MemUsedMB) << 20
	if m.provStatus.State == provider.StateReady && m.provStatus.Model == m.cfg.Local.Model {
		used -= m.provStatus.SizeVRAM
	}
	if used < 0 {
		used = 0
	}
	return total - used - vramReserve, true
}
