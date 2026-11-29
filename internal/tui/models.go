package tui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/prompts"
)

// modelSetter is implemented by providers whose active model can change at
// runtime (Ollama, OpenRouter). The fake provider has a single fixed model.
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
// first installed model when the local side has none configured. The cloud
// side never picks a model on its own: that would choose what to pay for.
func (m *Model) startupCmds() tea.Cmd {
	cmds := []tea.Cmd{fetchStatus(m.prov)}
	if _, ok := m.prov.(modelSetter); ok {
		switch id := m.cfg.ActiveModel(); {
		case id != "":
			cmds = append(cmds, fetchDetails(m.prov, id))
		case m.cfg.General.Side == config.SideLocal:
			cmds = append(cmds, listModels(m.prov, true))
		default:
			m.addEntry(entryNote, "no cloud model selected — use /model to pick one")
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) handleModels(msg modelsMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		m.addEntry(entryError, "list models: "+msg.err.Error())
		return *m, nil
	}
	if len(msg.models) == 0 {
		if m.cfg.General.Side == config.SideCloud {
			m.addEntry(entryError, "the cloud model list is empty")
		} else {
			m.addEntry(entryError, "no local models installed — run `ollama pull <model>` first")
		}
		return *m, nil
	}
	if msg.auto {
		id := msg.models[0].ID
		m.addEntry(entryNote, fmt.Sprintf("local.model is not set; using %s. Use /model to choose another.", id))
		return *m, m.selectModel(id, false)
	}
	if m.streaming || m.confirm != nil {
		return *m, nil // something else took over the input meanwhile
	}
	m.openPicker(msg.models)
	return *m, nil
}

func (m *Model) handleDetails(msg detailsMsg) (Model, tea.Cmd) {
	if msg.id != m.cfg.ActiveModel() {
		return *m, nil // the model or side changed while the request was in flight
	}
	openPanel := m.pendingProfile == msg.id
	m.pendingProfile = ""
	if msg.err != nil {
		m.modelInfo = provider.ModelInfo{}
		m.addEntry(entryError, fmt.Sprintf("model %s: %v — use /models to see installed models", msg.id, msg.err))
		return *m, nil
	}
	m.modelInfo = msg.info
	if m.cfg.General.Side == config.SideCloud {
		if !msg.info.SupportsTools {
			m.addEntry(entryWarning, msg.id+" does not support tool calls on OpenRouter; ocak cannot edit files or run commands with it")
		}
		return *m, nil
	}
	if openPanel && !m.streaming && m.confirm == nil && m.picker == nil {
		m.openProfile(msg.info) // the panel shows the capped context itself
		return *m, nil
	}
	want := m.cfg.LocalRequestParams().NumCtx
	if max := msg.info.ContextLength; max > 0 && want > max {
		m.addEntry(entryNote, fmt.Sprintf("num_ctx %s is above %s's maximum; using %s.",
			formatCtx(want), msg.id, formatCtx(max)))
	}
	return *m, nil
}

// selectModel makes id the active model of the current side and optionally
// saves it to the config file.
func (m *Model) selectModel(id string, persist bool) tea.Cmd {
	side := m.cfg.General.Side
	if side == config.SideCloud {
		m.cfg.Cloud.Model = id
	} else {
		m.cfg.Local.Model = id
	}
	m.modelInfo = provider.ModelInfo{}
	m.provStatus = provider.Status{Model: id, State: provider.StateUnknown}
	if s, ok := m.prov.(modelSetter); ok {
		s.SetModel(id)
	}
	if persist {
		if err := saveModel(m.opts.ConfigPath, side, id); err != nil {
			m.addEntry(entryError, "model selected for this session, but not saved: "+err.Error())
		} else if m.opts.ConfigPath != "" {
			m.addEntry(entryNote, "model: "+id+" (saved to config)")
		} else {
			m.addEntry(entryNote, "model: "+id)
		}
	}
	return tea.Batch(fetchDetails(m.prov, id), fetchStatus(m.prov))
}

// saveModel updates local.model or cloud.model in the config file without
// writing any other runtime change (side, mode, command-line overrides).
func saveModel(path string, side config.Side, id string) error {
	if path == "" {
		return nil
	}
	cfg, _, err := config.Load(path)
	if err != nil {
		return err
	}
	if side == config.SideCloud {
		cfg.Cloud.Model = id
	} else {
		cfg.Local.Model = id
	}
	return config.Save(path, cfg)
}

// runModelCommand handles "/model" and "/models" (open the picker) and
// "/model <name>" (select directly).
func (m *Model) runModelCommand(args []string) (Model, tea.Cmd) {
	if _, ok := m.prov.(modelSetter); !ok {
		m.addEntry(entryError, "/model: the "+m.prov.Name()+" provider has a fixed model")
		return *m, nil
	}
	if m.streaming {
		m.addEntry(entryNote, "a reply is still streaming; press Esc to stop it first")
		return *m, nil
	}
	if len(args) == 0 {
		return *m, listModels(m.prov, false) // opens the picker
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
// keep the context under the harness's control (PLAN.md L1). Models without
// native tool calling get the tool list in the system prompt.
func (m Model) buildRequest(ag *agent.Agent) provider.ChatRequest {
	sys := prompts.System(string(m.cfg.General.Side), string(m.cfg.General.Mode), m.opts.Workdir)
	if ag != nil && ag.TextTools {
		sys += agent.TextToolPrompt(ag.Tools)
	}
	hist := m.history
	if ag != nil {
		// Calls to tools this side does not have become notes (PLAN.md 4.3).
		avail := map[string]bool{}
		for _, t := range ag.Known {
			for _, on := range ag.Tools {
				if on.Name() == t.Name() {
					avail[t.Name()] = true
				}
			}
		}
		if m.cfg.General.Mode == config.ModePlan {
			for _, n := range m.sideTools() { // plan mode hides tools, it does not remove them
				avail[n] = true
			}
		}
		hist = agent.AdaptHistory(hist, avail)
	}
	msgs := make([]provider.Message, 0, len(hist)+1)
	msgs = append(msgs, provider.Message{Role: provider.RoleSystem, Content: sys})
	msgs = append(msgs, hist...)

	req := provider.ChatRequest{Model: m.activeModel(), Messages: msgs}
	if m.cfg.General.Side == config.SideCloud {
		req.MaxTokens = m.cfg.Cloud.MaxTokens
		req.Reasoning = m.cfg.Cloud.Reasoning
		req.Fallbacks = m.cfg.Cloud.FallbackModels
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
