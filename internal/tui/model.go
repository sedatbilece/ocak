// Package tui is ocak's terminal interface, built on Bubble Tea.
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
)

// Options configures a new TUI model.
type Options struct {
	Config config.Config
	// Provider is used for both sides unless Providers has an entry for the side.
	Provider  provider.Provider
	Providers map[config.Side]provider.Provider
	// ConfigPath is where /model saves the chosen model. Empty: never save.
	ConfigPath string
	Version    string
	Workdir    string
	// Notice is shown as the first note in the conversation (e.g. config warnings).
	Notice string
}

type entryKind int

const (
	entryUser entryKind = iota
	entryAssistant
	entryNote
	entryError
)

type entry struct {
	kind entryKind
	text string
}

// Layout constants.
const (
	inputLines  = 3
	inputChrome = 2 // top and bottom border
	headerLines = 1
	hintLines   = 1
	statusLines = 1
)

// Model is the root Bubble Tea model.
type Model struct {
	opts Options
	cfg  config.Config
	prov provider.Provider

	width, height int
	ready         bool

	vp   viewport.Model
	ta   textarea.Model
	spin spinner.Model

	entries []entry
	history []provider.Message

	streaming bool
	streamID  int
	stream    <-chan provider.ChatEvent
	cancel    context.CancelFunc

	provStatus provider.Status
	modelInfo  provider.ModelInfo // details of the active local model, zero until fetched
	ctxUsed    int
	tokPerSec  float64

	confirm *sideConfirm  // non-nil while the local→cloud dialog is open
	picker  *modelPicker  // non-nil while the model picker is open
	profile *profilePanel // non-nil while the model settings panel is open
	// pendingProfile is the model whose settings panel opens once its details arrive.
	pendingProfile string
}

// New builds the root model.
func New(opts Options) Model {
	ta := textarea.New()
	ta.Placeholder = "Ask anything, or type /help"
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.SetHeight(inputLines)
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.Focus()

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colAccent)

	m := Model{
		opts: opts,
		cfg:  opts.Config,
		prov: opts.providerFor(opts.Config.General.Side),
		ta:   ta,
		spin: sp,
		vp:   viewport.New(80, 20),
	}
	m.entries = append(m.entries, entry{entryNote,
		fmt.Sprintf("ocak %s · provider: %s · type /help for commands", opts.Version, m.prov.Name())})
	if opts.Notice != "" {
		m.entries = append(m.entries, entry{entryNote, opts.Notice})
	}
	return m
}

// providerFor returns the provider for a side.
func (o Options) providerFor(side config.Side) provider.Provider {
	if p := o.Providers[side]; p != nil {
		return p
	}
	return o.Provider
}

// --- messages ---------------------------------------------------------------

type statusMsg struct {
	st  provider.Status
	err error
}

type streamEventMsg struct {
	id int
	ev provider.ChatEvent
	ok bool
}

func fetchStatus(p provider.Provider) tea.Cmd {
	return func() tea.Msg {
		st, err := p.Status(context.Background())
		return statusMsg{st, err}
	}
}

func waitEvent(id int, ch <-chan provider.ChatEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		return streamEventMsg{id: id, ev: ev, ok: ok}
	}
}

// --- bubbletea --------------------------------------------------------------

func (m Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.startupCmds(), m.spin.Tick)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.ready = true
		m.refresh(true)
		return m, nil

	case statusMsg:
		if msg.err != nil {
			m.provStatus = provider.Status{State: provider.StateError, Detail: msg.err.Error()}
			m.addEntry(entryError, "provider status: "+msg.err.Error())
		} else {
			m.provStatus = msg.st
		}
		return m, nil

	case modelsMsg:
		return m.handleModels(msg)

	case detailsMsg:
		return m.handleDetails(msg)

	case streamEventMsg:
		if msg.id != m.streamID {
			return m, nil // stale event from a cancelled stream
		}
		return m.handleStream(msg)

	case spinner.TickMsg:
		if !m.streaming {
			return m, nil // stop ticking while idle; submit restarts it
		}
		var c tea.Cmd
		m.spin, c = m.spin.Update(msg)
		if m.streaming {
			m.refresh(false)
		}
		return m, c

	case tea.KeyMsg:
		if m.profile != nil {
			return m.handleProfileKey(msg)
		}
		if m.picker != nil {
			return m.handlePickerKey(msg)
		}
		if m.confirm != nil {
			return m.handleConfirmKey(msg)
		}
		switch msg.String() {
		case "ctrl+c":
			m.stopStream("")
			return m, tea.Quit
		case "esc":
			if m.streaming {
				m.stopStream("stopped")
				return m, nil
			}
		case "enter":
			return m.submit()
		case "tab":
			m.toggleMode()
			return m, nil
		case "shift+tab":
			if m.cfg.General.Side == config.SideLocal {
				return m, m.requestSide(config.SideCloud)
			}
			return m, m.requestSide(config.SideLocal)
		case "pgup":
			m.vp.SetYOffset(m.vp.YOffset - m.vp.Height + 1)
			return m, nil
		case "pgdown":
			m.vp.SetYOffset(m.vp.YOffset + m.vp.Height - 1)
			return m, nil
		}
	}

	var c tea.Cmd
	m.ta, c = m.ta.Update(msg)
	cmds = append(cmds, c)
	return m, tea.Batch(cmds...)
}

func (m Model) View() string {
	if !m.ready {
		return "starting ocak…"
	}
	input := styleInputBox
	if !m.streaming {
		input = styleInputBoxActive
	}
	inputArea := input.Width(m.width - 2).Render(m.ta.View())
	switch {
	case m.profile != nil:
		inputArea = m.profileView(m.width)
	case m.picker != nil:
		inputArea = m.pickerView(m.width)
	case m.confirm != nil:
		inputArea = m.confirmView(m.width)
	}
	if m.profile != nil || m.picker != nil || m.confirm != nil {
		// Dialogs can be taller than the input box; shrink the view to fit.
		extra := lipgloss.Height(inputArea) - (inputLines + inputChrome)
		if extra > 0 && m.vp.Height-extra >= 1 {
			m.vp.Height -= extra
			m.vp.GotoBottom()
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		m.headerView(),
		m.vp.View(),
		inputArea,
		m.hintView(),
		renderStatus(m.statusInfo(), m.width),
	)
}

// --- behaviour --------------------------------------------------------------

func (m *Model) submit() (Model, tea.Cmd) {
	text := strings.TrimSpace(m.ta.Value())
	if text == "" {
		return *m, nil
	}
	if cmd, ok := parseCommand(text); ok {
		m.ta.Reset()
		return m.runCommand(cmd)
	}
	if m.streaming {
		m.addEntry(entryNote, "a reply is still streaming; press Esc to stop it first")
		return *m, nil
	}
	m.ta.Reset()
	m.addEntry(entryUser, text)
	m.history = append(m.history, provider.Message{Role: provider.RoleUser, Content: text})
	m.addEntry(entryAssistant, "")

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := m.prov.Chat(ctx, m.buildRequest())
	if err != nil {
		cancel()
		m.entries = m.entries[:len(m.entries)-1]
		m.addEntry(entryError, err.Error())
		return *m, nil
	}
	m.streamID++
	m.stream, m.cancel, m.streaming = ch, cancel, true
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
	case provider.EventTextDelta:
		m.appendAssistant(ev.Text)
	case provider.EventUsage:
		if ev.Usage != nil {
			m.ctxUsed = ev.Usage.PromptTokens + ev.Usage.CompletionTokens
			m.tokPerSec = ev.Usage.TokensPerSecond()
			if ev.Usage.StopReason == "length" {
				m.addEntry(entryNote, fmt.Sprintf("reply cut off at the output limit (%d tokens, num_predict)",
					ev.Usage.CompletionTokens))
			}
		}
	case provider.EventError:
		m.addEntry(entryError, ev.Err.Error())
	case provider.EventDone:
		// The channel closes right after; finishStream runs then.
	}
	m.refresh(false)
	return *m, waitEvent(m.streamID, m.stream)
}

// finishStream records the assistant reply in history and resets stream state.
func (m *Model) finishStream() {
	if !m.streaming {
		return
	}
	if last := m.lastAssistant(); last != nil {
		m.history = append(m.history, provider.Message{Role: provider.RoleAssistant, Content: last.text})
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.streaming, m.stream, m.cancel = false, nil, nil
	m.refresh(false)
}

// stopStream cancels an in-flight reply, keeping the partial text.
func (m *Model) stopStream(note string) {
	if !m.streaming {
		return
	}
	m.streamID++ // ignore events still in flight
	m.finishStream()
	if note != "" {
		m.addEntry(entryNote, note)
	}
}

func (m *Model) runCommand(c command) (Model, tea.Cmd) {
	switch c.Name {
	case "help", "?":
		m.addEntry(entryNote, helpText)
	case "clear":
		m.stopStream("")
		m.entries, m.history, m.ctxUsed, m.tokPerSec = nil, nil, 0, 0
		m.addEntry(entryNote, "conversation cleared")
	case "quit", "exit", "q":
		m.stopStream("")
		return *m, tea.Quit
	case "side":
		if len(c.Args) == 1 && (c.Args[0] == "local" || c.Args[0] == "cloud") {
			return *m, m.requestSide(config.Side(c.Args[0]))
		} else {
			m.addEntry(entryError, "usage: /side local|cloud")
		}
	case "mode":
		if len(c.Args) == 1 && (c.Args[0] == "build" || c.Args[0] == "plan") {
			m.cfg.General.Mode = config.Mode(c.Args[0])
			m.addEntry(entryNote, "mode: "+c.Args[0])
		} else {
			m.addEntry(entryError, "usage: /mode build|plan")
		}
	case "model", "models":
		return m.runModelCommand(c.Args)
	default:
		m.addEntry(entryError, fmt.Sprintf("unknown command /%s — type /help", c.Name))
	}
	return *m, nil
}

func (m *Model) toggleMode() {
	if m.cfg.General.Mode == config.ModeBuild {
		m.cfg.General.Mode = config.ModePlan
	} else {
		m.cfg.General.Mode = config.ModeBuild
	}
}

// --- helpers ----------------------------------------------------------------

func (m *Model) addEntry(k entryKind, text string) {
	m.entries = append(m.entries, entry{k, text})
	m.refresh(true)
}

func (m *Model) lastAssistant() *entry {
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].kind == entryAssistant {
			return &m.entries[i]
		}
	}
	return nil
}

func (m *Model) appendAssistant(s string) {
	if e := m.lastAssistant(); e != nil {
		e.text += s
	}
}

func (m *Model) layout() {
	w := m.width
	if w < 20 {
		w = 20
	}
	m.ta.SetWidth(w - 4) // border + padding
	vh := m.height - headerLines - (inputLines + inputChrome) - hintLines - statusLines
	if vh < 3 {
		vh = 3
	}
	m.vp.Width, m.vp.Height = w, vh
}

// refresh re-renders the conversation. It keeps the view pinned to the
// bottom if it was already there (or force is set).
func (m *Model) refresh(force bool) {
	if !m.ready {
		return
	}
	atBottom := m.vp.AtBottom()
	m.vp.SetContent(m.renderEntries())
	if force || atBottom {
		m.vp.GotoBottom()
	}
}

func (m Model) renderEntries() string {
	w := m.vp.Width - 2
	if w < 10 {
		w = 10
	}
	var b strings.Builder
	for i, e := range m.entries {
		if i > 0 {
			b.WriteString("\n")
		}
		switch e.kind {
		case entryUser:
			b.WriteString(styleUserPrefix.Render("› ") + styleUser.Width(w-2).Render(e.text))
		case entryAssistant:
			text := e.text
			if text == "" && m.streaming && i == len(m.entries)-1 {
				b.WriteString(m.spin.View() + styleNote.Render(" thinking…"))
				break
			}
			b.WriteString(styleAssistant.Width(w).Render(text))
		case entryNote:
			b.WriteString(styleNote.Width(w).Render(e.text))
		case entryError:
			b.WriteString(styleError.Width(w).Render("✗ " + e.text))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (m Model) headerView() string {
	left := styleHeaderName.Render("ocak") + styleHeader.Render(" "+m.opts.Version+" · "+shortPath(m.opts.Workdir))
	right := styleHeader.Render("stage 1 · " + m.prov.Name() + " provider")
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return lipgloss.NewStyle().MaxWidth(m.width).Render(left)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) hintView() string {
	h := "enter send · alt+enter newline · tab mode · shift+tab side · /help"
	if m.streaming {
		h = "esc stop · ctrl+c quit"
	}
	return styleHint.MaxWidth(m.width).Render(" " + h)
}

func (m Model) statusInfo() statusInfo {
	model := m.activeModel()
	ctxMax := m.effectiveNumCtx()
	if m.cfg.General.Side == config.SideCloud {
		ctxMax = 0
	}
	if m.provStatus.State == provider.StateReady && m.provStatus.ContextLength > 0 {
		ctxMax = m.provStatus.ContextLength
	}
	state := m.provStatus.State
	if state == "" {
		state = provider.StateUnknown
	}
	return statusInfo{
		Side:        m.cfg.General.Side,
		Mode:        m.cfg.General.Mode,
		Model:       model,
		State:       state,
		ContextUsed: m.ctxUsed,
		ContextMax:  ctxMax,
		TokPerSec:   m.tokPerSec,
		Streaming:   m.streaming,
		Provider:    m.prov.Name(),
	}
}

// shortPath replaces the home directory with ~ and keeps the last two elements.
func shortPath(p string) string {
	if p == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(strings.ToLower(p), strings.ToLower(home)) {
		p = "~" + p[len(home):]
	}
	parts := strings.Split(filepath.ToSlash(p), "/")
	if len(parts) > 3 {
		parts = append([]string{"…"}, parts[len(parts)-2:]...)
	}
	return strings.Join(parts, "/")
}
