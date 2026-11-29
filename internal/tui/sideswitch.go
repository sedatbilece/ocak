package tui

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/prompts"
)

// Switching from local to cloud would send the local conversation to a remote
// server, so it always asks first when there is history to send. The user can
// send the history, start a fresh cloud conversation (nothing is sent), or cancel.

// sideConfirm holds a pending local→cloud switch awaiting the user's answer.
type sideConfirm struct {
	messages int
	tokens   int
}

// requestSide switches to target, asking for confirmation when that would send
// local history to the cloud.
func (m *Model) requestSide(target config.Side) tea.Cmd {
	if target == m.cfg.General.Side {
		m.addEntry(entryNote, "already on "+string(target))
		return nil
	}
	if target == config.SideCloud && len(m.history) > 0 {
		m.stopStream("stopped")
		m.confirm = &sideConfirm{messages: len(m.history), tokens: estimateTokens(m.history)}
		m.ta.Blur()
		// The dialog shows the cost of sending the history once the cloud
		// model's price is known (from the cached catalog).
		return fetchCloudInfo(m.opts.providerFor(config.SideCloud), m.cfg.Cloud.Model)
	}
	if target == config.SideLocal && len(m.history) > 0 {
		if cmd := m.compactForLocal(); cmd != nil {
			return cmd
		}
	}
	return m.applySide(target, "")
}

// cloudInfoMsg carries the cloud model's details for the switch dialog.
type cloudInfoMsg struct{ info provider.ModelInfo }

func fetchCloudInfo(p provider.Provider, id string) tea.Cmd {
	if id == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		mi, err := p.ModelDetails(ctx, id)
		if err != nil {
			return cloudInfoMsg{}
		}
		return cloudInfoMsg{info: mi}
	}
}

// localCompactedMsg carries the history the cloud model compacted before a
// switch to local.
type localCompactedMsg struct {
	history []provider.Message
	report  *agent.Compaction
	err     error
}

// compactForLocal starts compacting the history with the cloud model when it
// would not fit the local context (PLAN.md 4.3): the small local model
// cannot read a history that does not fit its window, the cloud model can.
// It returns nil when no compaction is needed or possible.
func (m *Model) compactForLocal() tea.Cmd {
	if m.compacting || m.cfg.General.Side != config.SideCloud || m.cfg.Cloud.Model == "" {
		return nil
	}
	if k, ok := m.prov.(interface{ HasKey() bool }); ok && !k.HasKey() {
		return nil
	}
	lp := m.cfg.LocalRequestParams()
	cm := &agent.ContextManager{
		Provider: m.prov, NumCtx: lp.NumCtx, NumPredict: lp.NumPredict,
		CompactAt: m.cfg.Local.CompactAt, Todos: m.env.TodoText,
	}
	sys := prompts.System(string(config.SideLocal), string(m.cfg.General.Mode), m.opts.Workdir)
	req := provider.ChatRequest{Model: m.cfg.Cloud.Model,
		Messages: append([]provider.Message{{Role: provider.RoleSystem, Content: sys}}, m.history...)}
	total := cm.Estimate(req).Total
	if total <= cm.Threshold() {
		return nil
	}
	m.stopStream("stopped")
	m.compacting = true
	m.addEntry(entryNote, fmt.Sprintf("the conversation (~%s tokens) does not fit the local context (%s); "+
		"the cloud model summarizes it before switching…", formatTokens(total), formatCtx(cm.NumCtx)))
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		out, rep := cm.Prepare(ctx, req)
		if rep == nil {
			return localCompactedMsg{err: fmt.Errorf("nothing could be compacted")}
		}
		return localCompactedMsg{history: out.Messages[1:], report: rep}
	}
}

// handleLocalCompacted finishes a cloud→local switch after compaction.
func (m *Model) handleLocalCompacted(msg localCompactedMsg) (Model, tea.Cmd) {
	m.compacting = false
	if m.cfg.General.Side != config.SideCloud {
		return *m, nil // switched another way meanwhile
	}
	if msg.report != nil && msg.report.SummaryUsage != nil {
		m.addCost(*msg.report.SummaryUsage)
	}
	if msg.err != nil {
		return *m, m.applySide(config.SideLocal, "compacting before the switch failed ("+msg.err.Error()+
			"); the local model compacts on its first request instead.")
	}
	m.history = msg.history
	return *m, m.applySide(config.SideLocal, "compacted by the cloud model: "+msg.report.String()+
		".\nThe conversation above stays on screen; the local model sees the summary.")
}

// applySide performs the switch and leaves a divider in the conversation.
func (m *Model) applySide(target config.Side, detail string) tea.Cmd {
	m.stopStream("stopped")
	m.cfg.General.Side = target
	m.prov = m.opts.providerFor(target)
	m.provStatus = provider.Status{}
	m.layout() // the status bar has two lines on the local side, one on the cloud side
	line := fmt.Sprintf("── switched to %s ──", sideLabel(target))
	if detail != "" {
		line += "\n" + detail
	}
	m.addEntry(entryNote, line)
	m.modelInfo = provider.ModelInfo{}
	if target == config.SideCloud {
		m.cloudNotice()
	}
	return m.startupCmds()
}

// cloudNotice tells, once per session, that the cloud side sends data out
// (PLAN.md 10), and how to fix a missing API key.
func (m *Model) cloudNotice() {
	if k, ok := m.prov.(interface{ HasKey() bool }); ok && !k.HasKey() {
		m.addEntry(entryError, "no OpenRouter API key: type /key to enter it (saved encrypted for your Windows account), or set OPENROUTER_API_KEY.")
	}
	if m.cloudNoticed || m.prov.Name() != "openrouter" {
		return
	}
	m.cloudNoticed = true
	m.addEntry(entryNote, "Cloud side: your messages and everything the tools read (file contents, command output) "+
		"are sent to OpenRouter and the model provider.")
}

// handleConfirmKey processes a key while the switch dialog is open.
func (m *Model) handleConfirmKey(k tea.KeyMsg) (Model, tea.Cmd) {
	c := m.confirm
	switch k.String() {
	case "s", "S":
		m.closeConfirm()
		return *m, m.applySide(config.SideCloud,
			fmt.Sprintf("%d messages (~%s tokens) of local history will be sent with the next request.",
				c.messages, formatTokens(c.tokens)))
	case "n", "N":
		m.closeConfirm()
		m.history, m.ctxUsed, m.tokPerSec = nil, 0, 0
		return *m, m.applySide(config.SideCloud,
			"New cloud conversation: the local history above was NOT sent and is no longer in context.")
	case "esc", "c", "C":
		m.closeConfirm()
		m.addEntry(entryNote, "switch cancelled; still on local")
	case "ctrl+c":
		return *m, tea.Quit
	}
	return *m, nil
}

func (m *Model) closeConfirm() {
	m.confirm = nil
	m.ta.Focus()
}

func (m Model) confirmView(width int) string {
	c := m.confirm
	title := lipgloss.NewStyle().Foreground(colWarn).Bold(true).Render("Switch to CLOUD?")
	body := fmt.Sprintf("This local conversation has %d messages (~%s tokens).\n"+
		"Sending it means it leaves this computer and goes to OpenRouter and the model provider.",
		c.messages, formatTokens(c.tokens))
	if est := m.sendEstimate(c.tokens); est != "" {
		body += "\n" + est
	}
	keys := styleHint.Render("[s] send history   [n] new cloud conversation (send nothing)   [esc] cancel")
	box := styleInputBox.BorderForeground(colWarn).Width(width - 2)
	return box.Render(title + "\n" + body + "\n" + keys)
}

func sideLabel(s config.Side) string {
	if s == config.SideCloud {
		return "CLOUD"
	}
	return "LOCAL"
}

// estimateTokens is a rough chars/4 estimate used before a provider reports
// real counts.
func estimateTokens(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		n += utf8.RuneCountInString(m.Content)/4 + 4
	}
	return n
}

// sendEstimate is the cost of sending tokens of history as input to the
// cloud model, or "" while its price is unknown.
func (m Model) sendEstimate(tokens int) string {
	mi := m.cloudInfo
	if mi.ID == "" || mi.ID != m.cfg.Cloud.Model {
		return ""
	}
	if mi.PriceVaries {
		return mi.ID + " picks a model per request, so the cost of sending it depends on that model."
	}
	if mi.PricePromptPerM == 0 {
		return mi.ID + " is free: sending costs nothing."
	}
	cost := float64(tokens) * mi.PricePromptPerM / 1e6
	return fmt.Sprintf("With %s (%s per 1M input tokens) the first request costs about %s; every later request sends it again.",
		mi.ID, trimPrice(mi.PricePromptPerM), formatUSD(cost))
}
