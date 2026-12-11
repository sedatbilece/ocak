package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
)

// The /preferences screen (PLAN.md 8.1, 7.4; /settings opens it on the
// General tab): tabs on the left, the tab's fields on the right. Changes go to a draft that is validated as a whole on every
// change; Ctrl+S applies and saves the changed keys, Esc discards.

var profileFields = []string{"num_ctx", "num_predict", "temperature", "think", "tool_mode"}

type settingsScreen struct {
	draft    config.Config
	tab, row int
	order    []string // changed keys, in change order
	dirty    map[string]bool

	editing bool
	input   textinput.Model

	msg     string
	msgErr  bool
	discard bool // Esc was pressed once with unsaved changes

	models   []string // Models tab: profiles plus the current model
	modelIdx int

	hostStatus string // result of the last address check
}

// settingsRow is one line of the right-hand side.
type settingsRow struct {
	field    config.Field
	selector bool // the Models tab's model selector
}

func (m *Model) openSettings(tab string) (Model, tea.Cmd) {
	if m.streaming {
		m.addEntry(entryNote, "a reply is still streaming; press Esc to stop it first")
		return *m, nil
	}
	s := &settingsScreen{draft: m.savedView(), dirty: map[string]bool{}}
	for i, t := range config.Tabs {
		if t == tab {
			s.tab = i
		}
	}
	s.input = textinput.New()
	s.input.Prompt = ""
	s.input.CharLimit = 500
	s.models = settingsModels(s.draft)
	for i, id := range s.models {
		if id == s.draft.Local.Model {
			s.modelIdx = i
		}
	}
	switch m.provStatus.State {
	case provider.StateError:
		s.hostStatus = "✗ not reachable"
	case "", provider.StateUnknown:
	default:
		s.hostStatus = "✓ reachable"
	}
	m.settings = s
	m.ta.Blur()
	return *m, checkHost(s.draft.Local.Host)
}

func settingsModels(c config.Config) []string {
	seen := map[string]bool{}
	var out []string
	for id := range c.Models {
		seen[id] = true
		out = append(out, id)
	}
	if id := c.Local.Model; id != "" && !seen[id] {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *settingsScreen) rows() []settingsRow {
	tab := config.Tabs[s.tab]
	if tab == "Models" {
		rows := []settingsRow{{selector: true}}
		if len(s.models) == 0 {
			return rows
		}
		for _, n := range profileFields {
			if f, ok := config.FieldByKey("models." + s.models[s.modelIdx] + "." + n); ok {
				rows = append(rows, settingsRow{field: f})
			}
		}
		return rows
	}
	var rows []settingsRow
	for _, f := range config.Fields() {
		if f.Tab == tab {
			rows = append(rows, settingsRow{field: f})
		}
	}
	return rows
}

func (s *settingsScreen) current() settingsRow {
	rows := s.rows()
	if s.row >= len(rows) {
		s.row = len(rows) - 1
	}
	return rows[s.row]
}

// setValue validates value into the draft and marks the key changed.
func (s *settingsScreen) setValue(f config.Field, value string) tea.Cmd {
	if value == "-" && f.Tab == "Models" {
		value = ""
	}
	if err := checkToolList(f.Key, value); err != nil {
		s.msg, s.msgErr = err.Error(), true
		return nil
	}
	before := f.Get(s.draft)
	if err := f.Set(&s.draft, value); err != nil {
		s.msg, s.msgErr = err.Error(), true
		return nil
	}
	s.msg, s.msgErr, s.discard = "", false, false
	if f.Get(s.draft) != before && !s.dirty[f.Key] {
		s.dirty[f.Key] = true
		s.order = append(s.order, f.Key)
	}
	if f.Key == "local.host" && before != f.Get(s.draft) {
		s.hostStatus = "checking…"
		return checkHost(s.draft.Local.Host)
	}
	return nil
}

// step changes a value by one: next option, toggle, or next preset number.
func (s *settingsScreen) step(f config.Field, dir int) tea.Cmd {
	cur := f.Get(s.draft)
	switch f.Kind {
	case config.KindBool:
		if cur == "on" {
			return s.setValue(f, "off")
		}
		return s.setValue(f, "on")
	case config.KindEnum:
		i := 0
		for j, o := range f.Options {
			if o == cur {
				i = j
			}
		}
		n := len(f.Options)
		return s.setValue(f, f.Options[((i+dir)%n+n)%n])
	case config.KindInt, config.KindFloat:
		steps := f.Steps
		if len(steps) == 0 && strings.HasSuffix(f.Key, ".num_ctx") {
			steps = []float64{4096, 8192, 12288, 16384, 24576, 32768, 49152, 65536, 98304, 131072}
		}
		if len(steps) == 0 && strings.HasSuffix(f.Key, ".num_predict") {
			steps = []float64{512, 1024, 2048, 4096, 8192, 16384}
		}
		if len(steps) == 0 && strings.HasSuffix(f.Key, ".temperature") {
			steps = []float64{0, 0.2, 0.4, 0.6, 0.7, 0.8, 1, 1.2}
		}
		v, _ := strconv.ParseFloat(cur, 64)
		if cur == "" && dir < 0 {
			return nil
		}
		var pick float64
		found := false
		for _, st := range steps {
			if dir > 0 && st > v+1e-9 && (!found || st < pick) {
				pick, found = st, true
			}
			if dir < 0 && st < v-1e-9 && (!found || st > pick) {
				pick, found = st, true
			}
		}
		if !found {
			return nil
		}
		return s.setValue(f, strconv.FormatFloat(pick, 'f', -1, 64))
	}
	return nil
}

func (m *Model) handleSettingsKey(k tea.KeyMsg) (Model, tea.Cmd) {
	next, cmd := m.settingsKey(k)
	if s := next.settings; s != nil {
		next.previewAppearance(s.draft.UI)
	}
	return next, cmd
}

func (m *Model) settingsKey(k tea.KeyMsg) (Model, tea.Cmd) {
	s := m.settings
	if s.editing {
		switch k.Type {
		case tea.KeyEnter:
			s.editing = false
			s.input.Blur()
			return *m, s.setValue(s.current().field, s.input.Value())
		case tea.KeyEsc:
			s.editing = false
			s.input.Blur()
			return *m, nil
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(k)
		return *m, cmd
	}

	rows := s.rows()
	r := s.current()
	switch k.String() {
	case "tab":
		s.tab, s.row = (s.tab+1)%len(config.Tabs), 0
	case "shift+tab":
		s.tab, s.row = (s.tab+len(config.Tabs)-1)%len(config.Tabs), 0
	case "up", "k":
		s.row = (s.row + len(rows) - 1) % len(rows)
	case "down", "j":
		s.row = (s.row + 1) % len(rows)
	case "left", "right", " ":
		dir := 1
		if k.String() == "left" {
			dir = -1
		}
		if r.selector {
			if n := len(s.models); n > 0 {
				s.modelIdx = ((s.modelIdx+dir)%n + n) % n
			}
			return *m, nil
		}
		return *m, s.step(r.field, dir)
	case "enter":
		if r.selector {
			return *m, nil
		}
		switch r.field.Kind {
		case config.KindBool, config.KindEnum:
			return *m, s.step(r.field, 1)
		}
		s.editing = true
		s.input.SetValue(r.field.Get(s.draft))
		s.input.CursorEnd()
		s.input.Width = 40
		return *m, s.input.Focus()
	case "delete", "backspace":
		// Clears a color override (back to the theme's color).
		if !r.selector && r.field.Color && r.field.Kind == config.KindString {
			return *m, s.setValue(r.field, "")
		}
	case "ctrl+s":
		return m.saveSettings()
	case "esc":
		if len(s.order) > 0 && !s.discard {
			s.discard = true
			s.msg, s.msgErr = fmt.Sprintf("%d unsaved change(s): Ctrl+S saves, Esc again discards", len(s.order)), true
			return *m, nil
		}
		m.closeSettings()
		if len(s.order) > 0 {
			m.addEntry(entryNote, "settings: changes discarded")
		}
	}
	return *m, nil
}

func (m *Model) saveSettings() (Model, tea.Cmd) {
	s := m.settings
	m.closeSettings()
	if len(s.order) == 0 {
		m.addEntry(entryNote, "settings: nothing changed")
		return *m, nil
	}
	notes, cmd := m.commitSettings(s.draft, s.order)
	var b strings.Builder
	for _, k := range s.order {
		f, _ := config.FieldByKey(k)
		fmt.Fprintf(&b, "%s = %s\n", k, display(f.Get(s.draft)))
	}
	m.addEntry(entryNote, b.String()+strings.Join(notes, "\n"))
	return *m, cmd
}

func (m *Model) closeSettings() {
	m.settings = nil
	m.previewAppearance(m.cfg.UI) // back to the saved look if the preview was discarded
	m.ta.Focus()
	m.refresh(true)
}

func (m *Model) handleHostCheck(msg hostCheckMsg) (Model, tea.Cmd) {
	status := "✓ Ollama " + msg.version
	if msg.err != nil {
		status = "✗ " + msg.err.Error()
	}
	if s := m.settings; s != nil && s.draft.Local.Host == msg.host {
		s.hostStatus = status
		return *m, nil
	}
	if msg.host == m.cfg.Local.Host {
		if msg.err != nil {
			m.addEntry(entryError, "Ollama address "+msg.host+": "+msg.err.Error())
		} else {
			m.addEntry(entryNote, fmt.Sprintf("%s at %s", status, msg.host))
		}
	}
	return *m, nil
}

// --- view -------------------------------------------------------------------

func (m Model) settingsView(width, height int) string {
	s := m.settings
	tabW := 14
	var tabs []string
	for i, t := range config.Tabs {
		line := "  " + t
		if i == s.tab {
			line = stylePickerCursor.Render("▸ " + t)
		}
		tabs = append(tabs, line)
	}

	rows := s.rows()
	var lines []string
	title := config.Tabs[s.tab]
	if title == "Models" {
		title = "Model profiles (empty = use the Local default)"
	}
	lines = append(lines, lipgloss.NewStyle().Bold(true).Render(title), "")
	if title == "Cloud" {
		// The key is not a config value: it is entered with /key and saved encrypted.
		lines = append(lines, fmt.Sprintf("  %-19s %s", "API key", styleUser.Render(m.keyStatus()))+
			"  "+styleHint.Render("change with /key"), "")
	}
	if title == "Appearance" {
		lines = append(lines, "  "+appearanceSample(), "")
	}
	header := len(lines)
	cursorLine := header
	for i, r := range rows {
		if i == s.row {
			cursorLine = len(lines)
		}
		cursor := "  "
		if i == s.row {
			cursor = stylePickerCursor.Render("› ")
		}
		if r.selector {
			name := "(no profiles yet: /model creates one)"
			if len(s.models) > 0 {
				name = "‹ " + s.models[s.modelIdx] + " ›"
			}
			lines = append(lines, cursor+fmt.Sprintf("%-20s %s", "Model", name), "")
			continue
		}
		f := r.field
		mark := " "
		if s.dirty[f.Key] {
			mark = stylePickerCursor.Render("•")
		}
		val := display(f.Get(s.draft))
		if n, err := strconv.Atoi(f.Get(s.draft)); err == nil && n >= 1024 &&
			(strings.HasSuffix(f.Key, "num_ctx") || strings.HasSuffix(f.Key, "num_predict")) {
			val = fmt.Sprintf("%d (%s)", n, formatCtx(n))
		}
		if f.Color && f.Get(s.draft) == "" {
			val = "(theme)"
		}
		if f.Kind == config.KindEnum || f.Kind == config.KindBool || f.Kind == config.KindInt || f.Kind == config.KindFloat {
			val = "‹ " + val + " ›"
		}
		valStyle := styleUser
		if i == s.row {
			valStyle = stylePickerCursor
		}
		valText := valStyle.Render(val)
		if sw := fieldSwatch(f.Key, f.Get(s.draft)); sw != "" {
			valText += " " + sw
		}
		if s.editing && i == s.row {
			valText = s.input.View()
		}
		note, noteStyle := m.settingsNote(f)
		lines = append(lines, cursor+mark+fmt.Sprintf("%-19s ", f.Label)+valText+"  "+noteStyle.Render(note))
	}

	// Help for the selected field, then messages.
	help := ""
	if r := s.current(); !r.selector {
		help = r.field.Key + " · " + r.field.Help
	} else {
		help = "←/→ choose the model whose profile to edit"
	}
	footer := []string{"", styleHint.Render(help)}
	if s.msg != "" {
		st := styleNote
		if s.msgErr {
			st = styleError
		}
		footer = append(footer, st.Render(s.msg))
	}

	inner := height - 2
	lines = scrollRows(lines, header, cursorLine, inner-len(footer))
	left := lipgloss.NewStyle().Width(tabW).Height(inner).Render(strings.Join(tabs, "\n"))
	right := lipgloss.NewStyle().Width(width - tabW - 6).Render(strings.Join(append(lines, footer...), "\n"))
	sep := styleHint.Render(strings.TrimSuffix(strings.Repeat("│ \n", inner), "\n"))
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, sep, right)
	box := styleInputBox.BorderForeground(colAccent).Width(width - 2).Height(height - 2)
	return lipgloss.NewStyle().MaxHeight(height).Render(box.Render(body))
}

// settingsNote is the live check shown next to a value: the address check,
// or the estimated VRAM for context sizes.
func (m Model) settingsNote(f config.Field) (string, lipgloss.Style) {
	s := m.settings
	switch {
	case f.Key == "local.host":
		st := styleHint
		switch {
		case strings.HasPrefix(s.hostStatus, "✓"):
			st = lipgloss.NewStyle().Foreground(colOK)
		case strings.HasPrefix(s.hostStatus, "✗"):
			st = lipgloss.NewStyle().Foreground(colDanger)
		}
		return s.hostStatus, st
	case f.Key == "local.num_ctx":
		if p, ok := s.draft.Models[s.draft.Local.Model]; ok && p.NumCtx > 0 {
			return fmt.Sprintf("%s's profile uses %s", s.draft.Local.Model, formatCtx(p.NumCtx)), styleHint
		}
		if m.modelInfo.ID == s.draft.Local.Model {
			return m.vramNote(m.modelInfo, s.draft.Local.NumCtx)
		}
	case strings.HasPrefix(f.Key, "models.") && strings.HasSuffix(f.Key, ".num_ctx"):
		model := strings.TrimSuffix(strings.TrimPrefix(f.Key, "models."), ".num_ctx")
		if n := s.draft.Models[model].NumCtx; n > 0 && m.modelInfo.ID == model {
			return m.vramNote(m.modelInfo, n)
		}
	}
	return "", styleHint
}
