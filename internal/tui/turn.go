package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/tools"
)

// cloudToolOutputLimit is the cloud side's tool output budget (PLAN.md 4.1).
const cloudToolOutputLimit = 10000

// cloudCompactAt is the cloud side's compaction threshold (PLAN.md 4.1).
const cloudCompactAt = 0.85

// sideTools is the configured tool list of the current side.
func (m Model) sideTools() []string {
	if m.cfg.General.Side == config.SideCloud {
		return m.cfg.Cloud.Tools
	}
	return m.cfg.Local.Tools
}

// newAgent builds the agent for one turn from the current side, mode and model.
func (m *Model) newAgent() *agent.Agent {
	plan := m.cfg.General.Mode == config.ModePlan
	names, limit := m.cfg.Local.Tools, m.cfg.Local.ToolOutputLimit
	if m.cfg.General.Side == config.SideCloud {
		names, limit = m.cfg.Cloud.Tools, cloudToolOutputLimit
	}
	m.env.OutputLimit = limit
	m.env.CheckEdits = m.cfg.General.CheckAfterEdit
	m.env.PDFBrowser = m.cfg.General.PDFBrowser
	var cm *agent.ContextManager
	switch {
	case m.cfg.General.Side == config.SideLocal:
		cm = m.ctxm
		cm.Provider = m.prov
		cm.NumCtx = m.effectiveNumCtx()
		cm.NumPredict = m.cfg.LocalRequestParams().NumPredict
		cm.CompactAt = m.cfg.Local.CompactAt
	case m.modelInfo.ContextLength > 0:
		// Cloud: its own manager (own calibration), sized by the model's
		// context from the catalog; an unknown context means no management.
		cm = m.ctxCloud
		cm.Provider = m.prov
		cm.NumCtx = m.modelInfo.ContextLength
		cm.NumPredict = m.cfg.Cloud.MaxTokens
		cm.CompactAt = cloudCompactAt
	}
	if cm != nil {
		cm.Todos = m.env.TodoText
	}
	return &agent.Agent{
		Ctx:       cm,
		Provider:  m.prov,
		Tools:     tools.Select(names, plan),
		Known:     tools.All(),
		Env:       m.env,
		Perm:      m.perm,
		TextTools: m.useTextTools(),
		PlanMode:  plan,
		Bypass:    m.cfg.General.Mode == config.ModeBypass,
	}
}

// useTextTools applies local.tool_mode. In auto mode text tool calls are
// used only when the model is known to lack native tool support.
func (m *Model) useTextTools() bool {
	if m.cfg.General.Side != config.SideLocal {
		return false
	}
	switch m.cfg.LocalRequestParams().ToolMode {
	case config.ToolModeText:
		return true
	case config.ToolModeNative:
		return false
	}
	return m.modelInfo.ID != "" && !m.modelInfo.SupportsTools
}

func (m *Model) submit() (Model, tea.Cmd) {
	text := strings.TrimSpace(m.ta.Value())
	if text == "" {
		return *m, nil
	}
	if !strings.HasPrefix(text, "/key ") { // an argument there may be a key
		m.inputs.add(text)
	}
	if cmd, ok := parseCommand(text); ok {
		m.ta.Reset()
		return m.runCommand(cmd)
	}
	if m.streaming {
		m.addEntry(entryNote, "a reply is still streaming; press Esc to stop it first")
		return *m, nil
	}
	if m.compacting {
		m.addEntry(entryNote, "the cloud model is still compacting the conversation for the local side; wait a moment")
		return *m, nil
	}
	if m.cfg.General.Side == config.SideCloud && m.overBudget() {
		// Keep the message aside so /budget can be typed; it comes back after.
		m.heldMessage = text
		m.ta.Reset()
		m.addEntry(entryWarning, "not sent — "+m.budgetMessage())
		return *m, nil
	}
	m.ta.Reset()
	m.addEntry(entryUser, text)
	m.history = append(m.history, provider.Message{Role: provider.RoleUser, Content: text})

	ag := m.newAgent()
	ctx, cancel := context.WithCancel(context.Background())
	ch := ag.Run(ctx, m.buildRequest(ag))
	m.streamID++
	m.stream, m.cancel, m.streaming = ch, cancel, true
	m.pendingText, m.textTools, m.toolRunning = "", ag.TextTools, false
	if m.provStatus.State == provider.StateUnloaded {
		m.provStatus.State = provider.StateLoading // the first request loads the model
	}
	m.refresh(true)
	return *m, tea.Batch(waitEvent(m.streamID, ch), m.spin.Tick)
}

func (m *Model) handleStream(msg streamEventMsg) (Model, tea.Cmd) {
	if !msg.ok {
		m.finishStream()
		return *m, fetchStatus(m.prov) // the model is loaded now; refresh VRAM and context
	}
	ev := msg.ev
	switch ev.Kind {
	case agent.EventTextDelta:
		m.appendAssistant(ev.Text)
		m.pendingText += ev.Text
	case agent.EventMessage:
		m.history = append(m.history, *ev.Message)
		m.pendingText = ""
	case agent.EventThinkingDelta:
		m.appendThinking(ev.Text)
	case agent.EventToolStart:
		e := entry{kind: entryTool, text: "⏺ " + ev.Describe, start: time.Now()}
		if ev.Call != nil {
			e.tool = ev.Call.Name
		}
		m.entries = append(m.entries, e)
		m.toolRunning = true
		m.refresh(true)
	case agent.EventToolOutput:
		m.appendLive(ev.Text)
	case agent.EventToolResult:
		m.showToolResult(ev)
	case agent.EventPermission:
		m.ask = ev.Permission
		m.ta.Blur()
		m.refresh(true)
		return *m, nil // the loop waits for the answer; handleAskKey resumes reading
	case agent.EventUsage:
		if ev.Usage != nil {
			m.ctxUsed = ev.Usage.PromptTokens + ev.Usage.CompletionTokens
			m.tokPerSec = ev.Usage.TokensPerSecond()
			if ev.Usage.StopReason == "length" {
				limit := "num_predict"
				if m.cfg.General.Side == config.SideCloud {
					limit = "cloud.max_tokens"
				}
				m.addEntry(entryNote, fmt.Sprintf("reply cut off at the output limit (%d tokens, %s)",
					ev.Usage.CompletionTokens, limit))
			}
			if m.cfg.General.Side == config.SideCloud && m.addCost(*ev.Usage) {
				// PLAN.md C3: the agent stops when the session budget is spent.
				m.stopStream("")
				m.addEntry(entryWarning, m.budgetMessage())
				m.refresh(true)
				return *m, fetchStatus(m.prov)
			}
		}
	case agent.EventError:
		m.addEntry(entryError, ev.Err.Error())
	case agent.EventNote:
		m.addEntry(entryNote, ev.Text)
	case agent.EventWarning:
		m.addEntry(entryWarning, ev.Text)
	case agent.EventCompacted:
		if ev.Usage != nil && m.cfg.General.Side == config.SideCloud {
			m.addCost(*ev.Usage) // the summary request is paid too
		}
		m.history = ev.History
		m.addEntry(entryNote, "── "+ev.Text+" ──\nThe conversation above stays on screen; the model sees the summary instead.")
	}
	m.refresh(false)
	return *m, waitEvent(m.streamID, m.stream)
}

// showToolResult completes the running tool's line, or adds a line for a
// call that never started (refused, unknown tool).
func (m *Model) showToolResult(ev agent.Event) {
	r := ev.Result
	kind, mark := entryTool, "⎿ "
	if r.IsError {
		kind, mark = entryToolError, "⎿ ✗ "
	}
	tool := ""
	if ev.Call != nil {
		tool = ev.Call.Name
	}
	summary := r.Summary
	if summary == "" {
		summary = firstLineOf(r.Output)
	}
	if r.IsError && tool != "bash" {
		// The whole message, not its first 100 characters (#7); bash
		// errors keep their summary and show the command's output.
		if msg := toolBody(entry{output: r.Output}); msg != "" {
			summary = strings.Join(headLines(strings.Split(msg, "\n"), errorLines), "\n")
		}
	}
	// Multi-line summaries (the todo list) are indented under the mark.
	summary = strings.ReplaceAll(summary, "\n", "\n"+strings.Repeat(" ", 2+lipgloss.Width(mark)))
	diff := ""
	if !r.IsError {
		diff = r.Diff
	}
	done := entry{kind: kind, text: "⏺ " + ev.Describe + "\n  " + mark + summary, diff: diff, tool: tool, output: r.Output}
	if tool == "todo" && !r.IsError {
		// Only the newest list is shown in full; earlier ones keep their line.
		for i := range m.entries {
			if m.entries[i].tool == "todo" && m.entries[i].kind == entryTool {
				m.entries[i].superseded = true
			}
		}
	}
	n := len(m.entries)
	if m.toolRunning && n > 0 && m.entries[n-1].kind == entryTool && m.entries[n-1].text == "⏺ "+ev.Describe {
		done.start = m.entries[n-1].start
		m.entries[n-1] = done
		m.toolRunning = false
		m.refresh(true)
		return
	}
	m.toolRunning = false
	m.entries = append(m.entries, done)
	m.refresh(true)
}

// finishStream resets stream state after the turn ends or is stopped.
func (m *Model) finishStream() {
	if !m.streaming {
		return
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.streaming, m.stream, m.cancel, m.toolRunning = false, nil, nil, false
	m.refresh(false)
}

// stopStream cancels a running turn. Partial text is kept in the history and
// tool calls left without a result get a "cancelled" result, so the next
// request is still a valid conversation.
func (m *Model) stopStream(note string) {
	if !m.streaming {
		return
	}
	m.streamID++ // ignore events still in flight
	if m.ask != nil {
		m.ask = nil
		m.ta.Focus()
	}
	if strings.TrimSpace(m.pendingText) != "" {
		m.history = append(m.history, provider.Message{Role: provider.RoleAssistant, Content: m.pendingText})
		m.pendingText = ""
	}
	m.history = closeOpenToolCalls(m.history, m.textTools)
	m.finishStream()
	if note != "" {
		m.addEntry(entryNote, note)
	}
}

// closeOpenToolCalls adds a result for every tool call of the last assistant
// message that has none.
func closeOpenToolCalls(h []provider.Message, textTools bool) []provider.Message {
	last := -1
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Role == provider.RoleAssistant {
			last = i
			break
		}
	}
	if last < 0 || len(h[last].ToolCalls) == 0 {
		return h
	}
	answered := len(h) - last - 1
	for _, c := range h[last].ToolCalls[min(answered, len(h[last].ToolCalls)):] {
		msg := provider.Message{Role: provider.RoleTool, Content: "Error: cancelled by the user.", ToolCallID: c.ID, ToolName: c.Name}
		if textTools {
			msg = provider.Message{Role: provider.RoleUser, Content: fmt.Sprintf("[%s result]\nError: cancelled by the user.", c.Name), Synthetic: true}
		}
		h = append(h, msg)
	}
	return h
}

// appendAssistant adds streamed text to the reply being written, starting a
// new reply block after tool lines.
func (m *Model) appendAssistant(s string) {
	if n := len(m.entries); n > 0 && m.entries[n-1].kind == entryAssistant {
		m.entries[n-1].text += s
		return
	}
	m.entries = append(m.entries, entry{kind: entryAssistant, text: s})
}

// lastIsText reports whether the conversation ends with visible reply text
// (then no spinner is needed).
func (m Model) lastIsText() bool {
	n := len(m.entries)
	return n > 0 && m.entries[n-1].kind == entryAssistant &&
		strings.TrimSpace(agent.StripToolMarkup(m.entries[n-1].text)) != ""
}

// --- permission dialog ------------------------------------------------------

func (m *Model) handleAskKey(k tea.KeyMsg) (Model, tea.Cmd) {
	var ans agent.Answer
	switch k.String() {
	case "y", "Y":
		ans = agent.AnswerYes
	case "n", "N":
		ans = agent.AnswerNo
	case "a", "A":
		ans = agent.AnswerAlways
	case "esc":
		ans = agent.AnswerStop
	default:
		return *m, nil
	}
	req := m.ask
	m.ask = nil
	m.ta.Focus()
	req.Reply <- ans // buffered: never blocks
	if ans == agent.AnswerAlways {
		what := req.Always
		if what == "" {
			what = req.Tool
		}
		m.addEntry(entryNote, what+" allowed for the rest of this session")
	}
	m.refresh(true)
	return *m, waitEvent(m.streamID, m.stream)
}

// askPreviewLines limits the diff/command shown in the dialog.
const askPreviewLines = 14

func (m Model) askView(width int) string {
	r := m.ask
	title := lipgloss.NewStyle().Foreground(colWarn).Bold(true).Render("Allow " + r.Tool + "?")
	body := styleUser.Render(r.Describe)
	if r.Reason != "" {
		body += "\n" + styleToolError.Render("⚠ "+r.Reason)
	}
	if r.Preview != "" {
		lines := strings.Split(r.Preview, "\n")
		if len(lines) > askPreviewLines {
			more := len(lines) - askPreviewLines
			lines = append(lines[:askPreviewLines], fmt.Sprintf("… %d more lines", more))
		}
		body += "\n" + colorDiff(lines)
	}
	always := "[a] always (this session)"
	if r.Always != "" && r.Always != r.Tool {
		always = "[a] always: " + r.Always + " (this session)"
	}
	keys := styleHint.Render("[y] yes   [n] no   " + always + "   [esc] no, and stop")
	box := styleInputBox.BorderForeground(colWarn).Width(width - 2)
	return box.Render(title + "\n" + body + "\n" + keys)
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// chatDiffLines limits the diff shown under a file tool's line in the chat.
const chatDiffLines = 20

// renderDiff draws a file tool's diff under its line in the chat, indented
// and cut to maxLines.
func renderDiff(diff string, width, maxLines int) string {
	lines := strings.Split(diff, "\n")
	if len(lines) > maxLines {
		more := len(lines) - maxLines
		lines = append(lines[:maxLines], fmt.Sprintf("… %d more lines", more))
	}
	for i, l := range lines {
		lines[i] = lipgloss.NewStyle().MaxWidth(width - 4).Render(l)
	}
	return lipgloss.NewStyle().PaddingLeft(4).Render(colorDiff(lines))
}

// colorDiff colors diffPreview lines: added green, removed red, the rest muted.
func colorDiff(lines []string) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "+ "):
			out[i] = styleDiffAdd.Render(l)
		case strings.HasPrefix(l, "- "):
			out[i] = styleDiffDel.Render(l)
		default:
			out[i] = styleHint.Render(l)
		}
	}
	return strings.Join(out, "\n")
}
