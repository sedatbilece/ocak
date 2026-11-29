package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/prompts"
)

// modelSetter is implemented by providers whose active model can change at
// runtime (Ollama). The fake provider has a single fixed model.
type modelSetter interface {
	SetModel(id string)
}

// modelsMsg carries the installed model list. auto is set when the list was
// fetched to pick a model because none is configured.
type modelsMsg struct {
	models []provider.ModelInfo
	err    error
	auto   bool
}

// detailsMsg carries ModelDetails for the active model.
type detailsMsg struct {
	id   string
	info provider.ModelInfo
	err  error
}

func listModels(p provider.Provider, auto bool) tea.Cmd {
	return func() tea.Msg {
		ms, err := p.ListModels(context.Background())
		return modelsMsg{models: ms, err: err, auto: auto}
	}
}

func fetchDetails(p provider.Provider, id string) tea.Cmd {
	return func() tea.Msg {
		info, err := p.ModelDetails(context.Background(), id)
		return detailsMsg{id: id, info: info, err: err}
	}
}

// startupCmds loads the provider status and the active model, picking the
// first installed model when the local side has none configured.
func (m *Model) startupCmds() tea.Cmd {
	cmds := []tea.Cmd{fetchStatus(m.prov)}
	if _, ok := m.prov.(modelSetter); ok && m.cfg.General.Side == config.SideLocal {
		if m.cfg.Local.Model == "" {
			cmds = append(cmds, listModels(m.prov, true))
		} else {
			cmds = append(cmds, fetchDetails(m.prov, m.cfg.Local.Model))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) handleModels(msg modelsMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		m.addEntry(entryError, "list models: "+msg.err.Error())
		return *m, nil
	}
	if msg.auto {
		if len(msg.models) == 0 {
			m.addEntry(entryError, "no local models installed — run `ollama pull <model>` first")
			return *m, nil
		}
		id := msg.models[0].ID
		m.addEntry(entryNote, fmt.Sprintf("local.model is not set; using %s. Use /models and /model <name> to choose.", id))
		return *m, m.selectModel(id, false)
	}
	m.addEntry(entryNote, m.formatModelList(msg.models))
	return *m, nil
}

func (m Model) formatModelList(ms []provider.ModelInfo) string {
	if len(ms) == 0 {
		return "no models installed — run `ollama pull <model>`"
	}
	var b strings.Builder
	b.WriteString("Installed models (/model <name> to select)\n")
	for _, mi := range ms {
		mark := "  "
		if mi.ID == m.cfg.Local.Model {
			mark = "● "
		}
		fmt.Fprintf(&b, "%s%-40s %8s  %s\n", mark, mi.ID, formatBytes(mi.SizeBytes), mi.Quantization)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m *Model) handleDetails(msg detailsMsg) (Model, tea.Cmd) {
	if msg.id != m.cfg.Local.Model {
		return *m, nil // the model changed while the request was in flight
	}
	if msg.err != nil {
		m.modelInfo = provider.ModelInfo{}
		m.addEntry(entryError, fmt.Sprintf("model %s: %v — use /models to see installed models", msg.id, msg.err))
		return *m, nil
	}
	m.modelInfo = msg.info
	want := m.cfg.LocalRequestParams().NumCtx
	if max := msg.info.ContextLength; max > 0 && want > max {
		m.addEntry(entryNote, fmt.Sprintf("num_ctx %s is above %s's maximum; using %s.",
			formatTokens(want), msg.id, formatTokens(max)))
	}
	return *m, nil
}

// selectModel makes id the active local model and optionally saves it to the config file.
func (m *Model) selectModel(id string, persist bool) tea.Cmd {
	m.cfg.Local.Model = id
	m.modelInfo = provider.ModelInfo{}
	m.provStatus = provider.Status{Model: id, State: provider.StateUnknown}
	if s, ok := m.prov.(modelSetter); ok {
		s.SetModel(id)
	}
	if persist {
		if err := saveLocalModel(m.opts.ConfigPath, id); err != nil {
			m.addEntry(entryError, "model selected for this session, but not saved: "+err.Error())
		} else if m.opts.ConfigPath != "" {
			m.addEntry(entryNote, "model: "+id+" (saved to config)")
		} else {
			m.addEntry(entryNote, "model: "+id)
		}
	}
	return tea.Batch(fetchDetails(m.prov, id), fetchStatus(m.prov))
}

// saveLocalModel updates local.model in the config file without writing any
// other runtime change (side, mode, command-line overrides).
func saveLocalModel(path, id string) error {
	if path == "" {
		return nil
	}
	cfg, _, err := config.Load(path)
	if err != nil {
		return err
	}
	cfg.Local.Model = id
	return config.Save(path, cfg)
}

// runModelCommand handles "/model" and "/model <name>".
func (m *Model) runModelCommand(args []string) (Model, tea.Cmd) {
	if _, ok := m.prov.(modelSetter); !ok || m.cfg.General.Side != config.SideLocal {
		m.addEntry(entryError, "/model works on the local side with Ollama for now")
		return *m, nil
	}
	if len(args) == 0 {
		cur := m.cfg.Local.Model
		if cur == "" {
			cur = "none"
		}
		m.addEntry(entryNote, "model: "+cur+" — /models lists installed models")
		return *m, nil
	}
	if m.streaming {
		m.addEntry(entryNote, "a reply is still streaming; press Esc to stop it first")
		return *m, nil
	}
	return *m, m.selectModel(args[0], true)
}

// effectiveNumCtx is the context size sent to Ollama: the configured value,
// capped at the model's maximum once that is known.
func (m Model) effectiveNumCtx() int {
	n := m.cfg.ContextLimit()
	if max := m.modelInfo.ContextLength; max > 0 && n > max {
		n = max
	}
	return n
}

// activeModel is the model to send requests to.
func (m Model) activeModel() string {
	if id := m.cfg.ActiveModel(); id != "" {
		return id
	}
	return m.provStatus.Model
}

// buildRequest assembles the chat request: system prompt plus history, and on
// the local side the num_ctx / num_predict / think / keep_alive settings that
// keep the context under the harness's control (PLAN.md L1).
func (m Model) buildRequest() provider.ChatRequest {
	sys := prompts.System(string(m.cfg.General.Side), string(m.cfg.General.Mode), m.opts.Workdir)
	msgs := make([]provider.Message, 0, len(m.history)+1)
	msgs = append(msgs, provider.Message{Role: provider.RoleSystem, Content: sys})
	msgs = append(msgs, m.history...)

	req := provider.ChatRequest{Model: m.activeModel(), Messages: msgs}
	if m.cfg.General.Side == config.SideCloud {
		req.MaxTokens = m.cfg.Cloud.MaxTokens
		return req
	}
	lp := m.cfg.LocalRequestParams()
	think := lp.Think
	req.MaxTokens = lp.NumPredict
	req.NumCtx = m.effectiveNumCtx()
	req.Think = &think
	req.Temperature = lp.Temperature
	req.KeepAlive = lp.KeepAlive
	return req
}

// formatBytes renders 5027793060 as "4.7 GB".
func formatBytes(n int64) string {
	const gb = 1 << 30
	const mb = 1 << 20
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/gb)
	case n >= mb:
		return fmt.Sprintf("%.0f MB", float64(n)/mb)
	case n > 0:
		return fmt.Sprintf("%d B", n)
	default:
		return "?"
	}
}
