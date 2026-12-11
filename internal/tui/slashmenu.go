package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// slashMenuRows is how many suggestions the "/" menu shows at once.
const slashMenuRows = 8

// suggestion is one row of the "/" menu.
type suggestion struct {
	Label, Desc string
	// Insert is the input text after picking this row.
	Insert string
	// Run submits Insert on Enter; otherwise Enter only completes it.
	Run bool
}

// slashSuggestions returns the menu rows for the input text. It is empty for
// chat input, multi-line input, and once a command's arguments are past the
// point where the menu can help.
func slashSuggestions(input string) []suggestion {
	if !strings.HasPrefix(input, "/") || strings.HasPrefix(input, "//") || strings.ContainsAny(input, "\n\t") {
		return nil
	}
	body := input[1:]
	name, rest, hasArgs := strings.Cut(body, " ")
	if !hasArgs {
		return commandSuggestions(strings.ToLower(name))
	}
	spec, ok := findCommand(name)
	if !ok || spec.Choices == nil {
		return nil
	}
	rest = strings.TrimLeft(rest, " ")
	if strings.Contains(rest, " ") {
		return nil // the first argument is done
	}
	return choiceSuggestions(spec, strings.ToLower(rest))
}

func commandSuggestions(prefix string) []suggestion {
	var exact, first, second []suggestion
	for _, s := range commandSpecs {
		row := suggestion{Label: s.Name, Desc: s.Summary, Insert: "/" + s.Name, Run: !s.NeedsArgs}
		if s.Args != "" {
			row.Desc = s.Args + " — " + s.Summary
		}
		if s.NeedsArgs {
			row.Insert += " "
		}
		switch {
		case prefix != "" && (s.Name == prefix || slices.Contains(s.Aliases, prefix)):
			if s.Name != prefix && !s.NeedsArgs {
				row.Insert = "/" + prefix // an alias may differ (/settings opens on another tab)
			}
			exact = append(exact, row) // "/set" picks set, not settings
		case strings.HasPrefix(s.Name, prefix) || hasPrefixAny(s.Aliases, prefix):
			first = append(first, row)
		case strings.Contains(s.Name, prefix):
			second = append(second, row)
		}
	}
	return slices.Concat(exact, first, second)
}

func choiceSuggestions(spec commandSpec, prefix string) []suggestion {
	var first, second []suggestion
	for _, c := range spec.Choices() {
		row := suggestion{Label: c.Value, Desc: c.Desc, Insert: "/" + spec.Name + " " + c.Value, Run: !c.More}
		if c.More {
			row.Insert += " "
		}
		v := strings.ToLower(c.Value)
		switch {
		case strings.HasPrefix(v, prefix):
			first = append(first, row)
		case strings.Contains(v, prefix):
			second = append(second, row)
		}
	}
	return append(first, second...)
}

func hasPrefixAny(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// slashMenu returns the rows to show now; nil when the menu is closed.
func (m Model) slashMenu() []suggestion {
	v := m.ta.Value()
	if v == m.slashDismissed {
		return nil
	}
	return slashSuggestions(v)
}

// syncSlashMenu resets the selection when the input text changes.
func (m *Model) syncSlashMenu() {
	if v := m.ta.Value(); v != m.slashInput {
		m.slashInput, m.slashSel = v, 0
		if v != m.slashDismissed {
			m.slashDismissed = ""
		}
	}
}

// handleSlashMenuKey handles keys while the menu is open. ok is false for
// keys the menu does not use; they go to the input as usual.
func (m *Model) handleSlashMenuKey(msg tea.KeyMsg, rows []suggestion) (Model, tea.Cmd, bool) {
	switch msg.String() {
	case "up", "ctrl+p":
		m.slashSel = (m.slashSel - 1 + len(rows)) % len(rows)
	case "down", "ctrl+n":
		m.slashSel = (m.slashSel + 1) % len(rows)
	case "esc":
		m.slashDismissed = m.ta.Value()
	case "tab":
		m.setInput(rows[m.selIndex(rows)].Insert)
	case "enter":
		row := rows[m.selIndex(rows)]
		m.setInput(row.Insert)
		if row.Run {
			next, cmd := m.submit()
			return next, cmd, true
		}
	default:
		return *m, nil, false
	}
	return *m, nil, true
}

func (m Model) selIndex(rows []suggestion) int {
	if m.slashSel < 0 || m.slashSel >= len(rows) {
		return 0
	}
	return m.slashSel
}

func (m *Model) setInput(s string) {
	m.ta.SetValue(s)
	m.ta.CursorEnd()
	m.syncSlashMenu()
}

// slashMenuView renders the menu under the input box, pi style:
//
//	→ settings  Open the settings screen
//	  model     [name] — Pick the model…
//	  (1/12)
func (m Model) slashMenuView(rows []suggestion, width int) string {
	sel := m.selIndex(rows)
	start := 0
	if sel >= slashMenuRows {
		start = sel - slashMenuRows + 1
	}
	end := min(start+slashMenuRows, len(rows))
	labelW := 0
	for _, r := range rows[start:end] {
		labelW = max(labelW, lipgloss.Width(r.Label))
	}
	descW := width - 2 - labelW - 2
	var lines []string
	for i := start; i < end; i++ {
		r := rows[i]
		label := fmt.Sprintf("%-*s", labelW, r.Label)
		desc := truncateCells(r.Desc, descW)
		if i == sel {
			lines = append(lines, stylePickerCursor.Render("→ "+label+"  "+desc))
		} else {
			lines = append(lines, "  "+styleUser.Render(label)+"  "+styleHint.Render(desc))
		}
	}
	if len(rows) > slashMenuRows {
		lines = append(lines, styleHint.Render(fmt.Sprintf("  (%d/%d)", sel+1, len(rows))))
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(strings.Join(lines, "\n"))
}

// truncateCells cuts s to w cells, ending in "…" when cut.
func truncateCells(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
