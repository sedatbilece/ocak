package tui

import (
	"fmt"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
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
		return nil
	}
	return m.applySide(target, "")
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
	return m.startupCmds()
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
