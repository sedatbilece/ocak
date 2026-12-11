// Package tui is ocak's terminal interface, built on Bubble Tea.
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
	"github.com/sedatbilece/ocak/internal/telemetry"
	"github.com/sedatbilece/ocak/internal/tools"
)

// Options configures a new TUI model.
type Options struct {
	Config config.Config
	// Provider is used for both sides unless Providers has an entry for the side.
	Provider  provider.Provider
	Providers map[config.Side]provider.Provider
	// ConfigPath is where /model saves the chosen model. Empty: never save.
	ConfigPath string
	// KeyPath is where /key saves the encrypted OpenRouter key; KeySource
	// says where the current key came from: "env", "saved" or "".
	KeyPath   string
	KeySource string
	Version   string
	Workdir   string
	// Notice is shown as the first note in the conversation (e.g. config warnings).
	Notice string
	// Monitor starts the live status: the nvidia-smi watcher and the 5 s
	// model status poll. Off in tests.
	Monitor bool
	// Context ends background work (the nvidia-smi watcher) when cancelled.
	Context context.Context
}

type entryKind int

const (
	entryUser entryKind = iota
	entryAssistant
	entryNote
	entryError
	entryTool      // a tool call and, once finished, its result summary
	entryToolError // a tool call that failed or was refused
	entryWarning   // something degrades the session (CPU spill, truncated prompt)
	entryThinking  // the model's reasoning; one line unless expanded (Ctrl+O)
)

type entry struct {
	kind entryKind
	text string
	diff string // a file tool's change, shown under its line (PLAN.md 7.2)

	// Tool entries (docs/ARAYUZ-EKSIKLER.md #5-#9).
	tool   string    // tool name
	output string    // the full result, shown when expanded (Ctrl+O)
	live   string    // output printed so far while the tool runs
	start  time.Time // when the tool started
	// superseded: a todo list that a later todo call replaced; collapsed it
	// shows only its line, so the chat holds one full list (the newest).
	superseded bool
}

// Layout constants (the input height is ui.input_lines).
const (
	inputChrome = 2 // top and bottom border
	headerLines = 1
	hintLines   = 1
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
	// bypassWarned: the bypass note was shown this session (setMode).
	bypassWarned bool
	// quitArmed: Ctrl+C was pressed on an empty input; another one quits.
	quitArmed bool
	// expanded (Ctrl+O): tool outputs, diffs and thinking are shown in full.
	expanded bool
	history  []provider.Message

	streaming bool
	streamID  int
	stream    <-chan agent.Event
	cancel    context.CancelFunc
	// pendingText is assistant text streamed since the last committed message;
	// it is saved to history if the turn is stopped.
	pendingText string
	textTools   bool // the running turn uses text tool calls (see agent.TextTools)
	toolRunning bool // a tool started and has not reported its result yet

	env      *tools.Env
	perm     *permission.Checker
	ctxm     *agent.ContextManager    // local side; lives for the session (calibration)
	ctxCloud *agent.ContextManager    // cloud side, separate calibration
	ask      *agent.PermissionRequest // non-nil while a permission question is open

	provStatus provider.Status
	modelInfo  provider.ModelInfo // details of the active model of the current side, zero until fetched
	ctxUsed    int
	tokPerSec  float64

	// Local status (stage 4).
	gpu         *telemetry.GPUStats
	gpuNote     string
	gpuCh       <-chan telemetry.GPUStats
	gpuSamples  int // GPU samples received (tests)
	polls       int // model status polls answered (tests)
	vram        *ollama.VRAMEstimator
	spillWarned map[string]bool
	spillWaits  map[string]int

	// Cloud cost (stage 6).
	lastCost      float64 // USD of the last cloud request
	sessionCost   float64 // USD spent on the cloud side this session
	cloudRequests int
	cacheFrac     float64            // cached share of the last cloud prompt
	budgetExtra   float64            // raised with /budget for this session
	heldMessage   string             // a message refused over budget, restored after /budget
	cloudInfo     provider.ModelInfo // cloud model details for the switch dialog's estimate
	cloudNoticed  bool               // the "data leaves this computer" note was shown
	compacting    bool               // the cloud model is compacting before a switch to local
	keyDlg        *keyDialog         // non-nil while /key is open
	keySource     string             // where the OpenRouter key came from: "env", "saved" or ""

	confirm  *sideConfirm    // non-nil while the local→cloud dialog is open
	picker   *modelPicker    // non-nil while the model picker is open
	profile  *profilePanel   // non-nil while the model settings panel is open
	settings *settingsScreen // non-nil while /preferences (/settings) is open
	// pendingProfile is the model whose settings panel opens once its details arrive.
	pendingProfile string

	// "/" command menu: selected row, the input it was for, and the input
	// text the menu was closed for with Esc (it reopens once the text changes).
	slashSel       int
	slashInput     string
	slashDismissed string

	// inputs: sent messages and commands, recalled with ↑/↓ (#11).
	inputs inputHistory

	// shownUI: the appearance the styles were last built from (prefs.go).
	shownUI config.UI
}

// New builds the root model.
func New(opts Options) Model {
	ta := textarea.New()
	ta.Placeholder = "Ask anything, or type /help"
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	applyUI(opts.Config.UI)
	ta.SetHeight(opts.Config.UI.InputLines)
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.Focus()

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colAccent)

	m := Model{
		opts:     opts,
		cfg:      opts.Config,
		prov:     opts.providerFor(opts.Config.General.Side),
		ta:       ta,
		spin:     sp,
		vp:       viewport.New(80, 20),
		env:      tools.NewEnv(opts.Workdir, opts.Config.Local.ToolOutputLimit),
		perm:     permission.New(opts.Config.Permissions),
		ctxm:     &agent.ContextManager{},
		ctxCloud: &agent.ContextManager{},
		vram:     &ollama.VRAMEstimator{},

		keySource:   opts.KeySource,
		shownUI:     opts.Config.UI,
		spillWarned: map[string]bool{},
		spillWaits:  map[string]int{},
	}
	m.entries = append(m.entries, entry{kind: entryNote, text: fmt.Sprintf("ocak %s · provider: %s · type /help for commands", opts.Version, m.prov.Name())})
	if opts.Notice != "" {
		m.entries = append(m.entries, entry{kind: entryNote, text: opts.Notice})
	}
	if m.cfg.General.Side == config.SideCloud {
		m.cloudNotice()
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
	ev agent.Event
	ok bool
}

func fetchStatus(p provider.Provider) tea.Cmd {
	return func() tea.Msg {
		st, err := p.Status(context.Background())
		return statusMsg{st, err}
	}
}

func waitEvent(id int, ch <-chan agent.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		return streamEventMsg{id: id, ev: ev, ok: ok}
	}
}

// --- bubbletea --------------------------------------------------------------

func (m Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.startupCmds(), m.monitorCmds(), m.spin.Tick)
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
		return m.handleStatus(msg)

	case statusTickMsg:
		return m.handleStatusTick()

	case gpuStartMsg:
		return m.handleGPUStart(msg)

	case gpuMsg:
		return m.handleGPU(msg)

	case hostCheckMsg:
		return m.handleHostCheck(msg)

	case modelsMsg:
		return m.handleModels(msg)

	case detailsMsg:
		return m.handleDetails(msg)

	case cloudInfoMsg:
		if msg.info.ID != "" {
			m.cloudInfo = msg.info
		}
		return m, nil

	case localCompactedMsg:
		return m.handleLocalCompacted(msg)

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

	case tea.MouseMsg:
		// The wheel scrolls the conversation (#1); other mouse events are
		// ignored. Text is selected with Shift+drag while the mouse is captured.
		if m.settings == nil && msg.Action == tea.MouseActionPress {
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.vp.ScrollUp(m.cfg.UI.ScrollLines)
			case tea.MouseButtonWheelDown:
				m.vp.ScrollDown(m.cfg.UI.ScrollLines)
			}
		}
		return m, nil

	case tea.KeyMsg:
		if isControlRunes(msg) {
			// On Windows a bare Ctrl press (and its auto-repeat) arrives as the
			// rune \x00; typed into a filter or the input it hides everything.
			return m, nil
		}
		if msg.Type == tea.KeyCtrlC {
			if c, done := m.handleCtrlC(); done {
				return m, c
			}
			msg = tea.KeyMsg{Type: tea.KeyEsc} // an open dialog closes as with esc
		} else {
			m.quitArmed = false
		}
		if m.settings != nil {
			return m.handleSettingsKey(msg)
		}
		if m.ask != nil {
			return m.handleAskKey(msg)
		}
		if m.keyDlg != nil {
			return m.handleKeyDialogKey(msg)
		}
		if m.profile != nil {
			return m.handleProfileKey(msg)
		}
		if m.picker != nil {
			return m.handlePickerKey(msg)
		}
		if m.confirm != nil {
			return m.handleConfirmKey(msg)
		}
		if rows := m.slashMenu(); len(rows) > 0 {
			if next, c, ok := m.handleSlashMenuKey(msg, rows); ok {
				return next, c
			}
		}
		switch msg.String() {
		case "esc":
			if m.streaming {
				m.stopStream("stopped")
				return m, nil
			}
		case "enter":
			return m.submit()
		case "up", "down":
			if m.recallInput(msg.String() == "up") {
				return m, nil
			}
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
		case "ctrl+home":
			m.vp.GotoTop()
			return m, nil
		case "ctrl+end":
			m.vp.GotoBottom()
			return m, nil
		case "ctrl+o":
			m.expanded = !m.expanded
			m.refresh(false)
			return m, nil
		}
	}

	var c tea.Cmd
	m.ta, c = m.ta.Update(msg)
	m.syncSlashMenu()
	cmds = append(cmds, c)
	return m, tea.Batch(cmds...)
}

// frame is the whole screen; View (prefs.go) adds the background.
func (m Model) frame() string {
	if !m.ready {
		return "starting ocak…"
	}
	if m.settings != nil {
		// The settings screen takes the conversation and input area.
		return lipgloss.JoinVertical(lipgloss.Left,
			m.headerView(),
			m.settingsView(m.width, m.vp.Height+m.inputLines()+inputChrome),
			m.hintView(),
			renderStatus(m.statusInfo(), m.width),
		)
	}
	input := styleInputBox
	if !m.streaming {
		input = styleInputBoxActive
	}
	inputArea := input.Width(m.width - 2).Render(m.ta.View())
	switch {
	case m.ask != nil:
		inputArea = m.askView(m.width)
	case m.profile != nil:
		inputArea = m.profileView(m.width)
	case m.picker != nil:
		inputArea = m.pickerView(m.width)
	case m.confirm != nil:
		inputArea = m.confirmView(m.width)
	case m.keyDlg != nil:
		inputArea = m.keyDialogView(m.width)
	default:
		if rows := m.slashMenu(); len(rows) > 0 {
			inputArea = lipgloss.JoinVertical(lipgloss.Left, inputArea, m.slashMenuView(rows, m.width))
		}
	}
	if lipgloss.Height(inputArea) > m.inputLines()+inputChrome {
		// Dialogs can be taller than the input box; shrink the view to fit.
		extra := lipgloss.Height(inputArea) - (m.inputLines() + inputChrome)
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

func (m *Model) runCommand(c command) (Model, tea.Cmd) {
	switch c.Name {
	case "help", "?":
		if len(c.Args) == 0 {
			m.addEntry(entryNote, helpText())
		} else if spec, ok := findCommand(c.Args[0]); ok {
			m.addEntry(entryNote, commandHelp(spec))
		} else {
			m.addEntry(entryError, fmt.Sprintf("unknown command /%s — type /help", strings.TrimPrefix(c.Args[0], "/")))
		}
	case "clear":
		m.stopStream("")
		m.entries, m.history, m.ctxUsed, m.tokPerSec = nil, nil, 0, 0
		m.env.SetTodos(nil)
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
		switch mode := config.Mode(strings.ToLower(strings.Join(c.Args, ""))); mode {
		case config.ModeBuild, config.ModePlan:
			m.setMode(mode)
			m.addEntry(entryNote, "mode: "+string(mode))
		case config.ModeBypass:
			m.setMode(mode)
		default:
			m.addEntry(entryError, "usage: /mode build|plan|bypass")
		}
	case "model", "models":
		return m.runModelCommand(c.Args)
	case "tokens":
		m.addEntry(entryNote, m.tokensReport())
	case "set":
		return m.runSetCommand(c.Args)
	case "get":
		return m.runGetCommand(c.Args)
	case "preferences", "prefs":
		return m.openSettings("Appearance")
	case "settings":
		return m.openSettings("General")
	case "budget":
		m.runBudgetCommand(c.Args)
	case "key":
		return m.runKeyCommand(c.Args)
	default:
		m.addEntry(entryError, fmt.Sprintf("unknown command /%s — type /help", c.Name))
	}
	return *m, nil
}

// handleCtrlC (PLAN.md 7.5): Ctrl+C never quits by accident. It closes an
// open dialog (done is false: the caller treats it as esc), stops a reply,
// clears the input, and only then quits on a second press in a row.
func (m *Model) handleCtrlC() (tea.Cmd, bool) {
	if m.settings != nil || m.ask != nil || m.keyDlg != nil || m.profile != nil || m.picker != nil || m.confirm != nil {
		m.quitArmed = false
		return nil, false
	}
	switch {
	case m.streaming:
		m.quitArmed = false
		m.stopStream("stopped")
	case m.ta.Value() != "":
		m.quitArmed = false
		m.ta.Reset()
	case m.quitArmed:
		m.stopStream("")
		return tea.Quit, true
	default:
		m.quitArmed = true
	}
	m.refresh(false)
	return nil, true
}

// toggleMode cycles build → plan → bypass → build (Tab).
func (m *Model) toggleMode() {
	switch m.cfg.General.Mode {
	case config.ModeBuild:
		m.setMode(config.ModePlan)
	case config.ModePlan:
		m.setMode(config.ModeBypass)
	default:
		m.setMode(config.ModeBuild)
	}
}

// setMode switches the agent mode. Entering bypass the first time in a
// session leaves a note, since nothing asks for approval from then on;
// after that the status bar's BYPASS badge is enough (Tab cycles through it).
func (m *Model) setMode(mode config.Mode) {
	m.cfg.General.Mode = mode
	if mode == config.ModeBypass && !m.bypassWarned {
		m.bypassWarned = true
		m.addEntry(entryWarning, "bypass mode: tools run without asking for approval. "+
			"Rules set to deny (bash_deny, writing outside the project) still apply. Tab leaves bypass.")
	}
}

// --- helpers ----------------------------------------------------------------

func (m *Model) addEntry(k entryKind, text string) {
	m.entries = append(m.entries, entry{kind: k, text: text})
	m.refresh(true)
}

func (m *Model) layout() {
	w := m.width
	if w < 20 {
		w = 20
	}
	m.ta.SetWidth(w - 4) // border + padding
	vh := m.height - headerLines - (m.inputLines() + inputChrome) - hintLines - m.statusInfo().statusHeight()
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
	first := true
	for _, e := range m.entries {
		if e.kind == entryAssistant || e.kind == entryThinking {
			if e.kind == entryAssistant {
				e.text = agent.StripToolMarkup(e.text) // text-mode tool calls are shown as tool lines
			}
			if strings.TrimSpace(e.text) == "" {
				continue // placeholder, or a reply that only called tools
			}
		}
		if !first {
			b.WriteString("\n")
		}
		first = false
		switch e.kind {
		case entryUser:
			b.WriteString(styleUserPrefix.Render("› ") + styleUser.Width(w-2).Render(e.text))
		case entryAssistant:
			b.WriteString(styleAssistant.Width(w).Render(strings.TrimSpace(e.text)))
		case entryTool, entryToolError:
			b.WriteString(m.renderTool(e, w))
		case entryThinking:
			b.WriteString(m.renderThinking(e, w))
		case entryNote:
			b.WriteString(styleNote.Width(w).Render(e.text))
		case entryError:
			b.WriteString(styleError.Width(w).Render("✗ " + e.text))
		case entryWarning:
			b.WriteString(styleToolError.Bold(true).Width(w).Render("⚠ " + e.text))
		}
		b.WriteString("\n")
	}
	if m.streaming && m.ask == nil && !m.lastIsText() {
		label := " thinking…"
		if n := len(m.entries); n > 0 && m.entries[n-1].kind == entryTool && m.toolRunning {
			label = " running…"
			if st := m.entries[n-1].start; !st.IsZero() {
				label += " " + time.Since(st).Round(time.Second).String()
			}
		}
		if !first {
			b.WriteString("\n")
		}
		b.WriteString(m.spin.View() + styleNote.Render(label) + "\n")
	}
	return b.String()
}

func (m Model) headerView() string {
	left := styleHeaderName.Render("ocak") + styleHeader.Render(" "+m.opts.Version+" · "+shortPath(m.opts.Workdir))
	right := styleHeader.Render(m.prov.Name())
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return lipgloss.NewStyle().MaxWidth(m.width).Render(left)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) hintView() string {
	h := "enter send · alt+enter newline · tab mode (" + string(m.cfg.General.Mode) + ") · shift+tab side · / commands · ctrl+o " + m.expandWord()
	if s := m.settings; s != nil {
		h = "tab next tab · ↑/↓ field · ←/→ change · enter edit · del clear color · ctrl+s save · esc close"
		if s.editing {
			h = "enter accept · esc cancel"
		}
	} else if m.ask == nil && m.picker == nil && m.profile == nil && m.confirm == nil && m.keyDlg == nil &&
		len(m.slashMenu()) > 0 {
		h = "↑/↓ select · tab complete · enter run · esc close"
	} else if m.streaming {
		h = "esc or ctrl+c stop · ctrl+o " + m.expandWord()
	}
	if below := m.linesBelow(); below > 0 && m.settings == nil {
		// Scrolled up (#3): say how far, and how to get back.
		h = fmt.Sprintf("↑ scrolled · %d lines below · ctrl+end bottom · wheel/pgup/pgdn scroll", below)
		if m.streaming {
			h = "esc stop · " + h
		}
	}
	if m.quitArmed {
		h = "press ctrl+c again to quit (or /exit)"
	}
	return styleHint.MaxWidth(m.width).Render(" " + h)
}

func (m Model) statusInfo() statusInfo {
	model := m.activeModel()
	ctxMax := m.effectiveNumCtx()
	if m.cfg.General.Side == config.SideCloud {
		ctxMax = m.modelInfo.ContextLength
	}
	// The bar shows the context ocak sends. Ollama may still hold the model
	// with another size (an earlier session, another program); that is shown
	// next to the state and changes with the next message.
	loadedCtx := 0
	if m.cfg.General.Side == config.SideLocal && m.provStatus.State == provider.StateReady && m.provStatus.ContextLength > 0 {
		loadedCtx = m.provStatus.ContextLength
		if ctxMax <= 0 {
			ctxMax = loadedCtx
		}
	}
	state := m.provStatus.State
	if state == "" {
		state = provider.StateUnknown
	}
	si := statusInfo{
		Side:        m.cfg.General.Side,
		Mode:        m.cfg.General.Mode,
		Model:       model,
		State:       state,
		ContextUsed: m.ctxUsed,
		ContextMax:  ctxMax,
		TokPerSec:   m.tokPerSec,
		Streaming:   m.streaming,
		Provider:    m.prov.Name(),
		GPU:         m.gpu,
		GPUNote:     m.gpuNote,
		GPUFrac:     -1,
		LoadedCtx:   loadedCtx,

		LastCost:    m.lastCost,
		SessionCost: m.sessionCost,
		Budget:      m.budgetLimit(),
		Credit:      m.provStatus.CreditRemainingUSD,
		CreditKnown: m.provStatus.CreditKnown,
		CacheFrac:   -1,
		Requests:    m.cloudRequests,
	}
	if m.cloudRequests > 0 {
		si.CacheFrac = m.cacheFrac
	}
	if st := m.provStatus; st.State == provider.StateReady && st.SizeBytes > 0 {
		si.GPUFrac = st.GPUFraction()
		si.ModelBytes = st.SizeBytes
		if !st.ExpiresAt.IsZero() {
			if left := time.Until(st.ExpiresAt); left > 0 {
				si.LoadedLeft = left
			}
		}
	}
	return si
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

// Close ends what the session started: background bash jobs.
func (m Model) Close() {
	if m.env != nil {
		m.env.StopJobs()
	}
}

// isControlRunes reports a rune key made only of control characters, which
// is never text the user meant to type.
func isControlRunes(k tea.KeyMsg) bool {
	if k.Type != tea.KeyRunes || len(k.Runes) == 0 {
		return false
	}
	for _, r := range k.Runes {
		if r >= 0x20 && r != 0x7f {
			return false
		}
	}
	return true
}
