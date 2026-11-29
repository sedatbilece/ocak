package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/provider"
)

// pickerRows is the number of model rows visible at once; the list scrolls.
const pickerRows = 8

// modelPicker is the keyboard-driven model list opened by /model and /models.
// Typing filters the list, ↑/↓ move, Enter selects, Esc closes.
type modelPicker struct {
	all     []provider.ModelInfo
	filter  string
	cursor  int // index into visible()
	offset  int // first visible row
	current string
}

func newModelPicker(models []provider.ModelInfo, current string) *modelPicker {
	p := &modelPicker{all: models, current: current}
	for i, mi := range models {
		if mi.ID == current {
			p.cursor = i
		}
	}
	p.scroll()
	return p
}

// visible returns the models matching the filter (case-insensitive substring).
func (p *modelPicker) visible() []provider.ModelInfo {
	if p.filter == "" {
		return p.all
	}
	f := strings.ToLower(p.filter)
	var out []provider.ModelInfo
	for _, mi := range p.all {
		if strings.Contains(strings.ToLower(mi.ID), f) {
			out = append(out, mi)
		}
	}
	return out
}

func (p *modelPicker) move(delta int) {
	n := len(p.visible())
	if n == 0 {
		return
	}
	p.cursor = (p.cursor + delta + n) % n // wrap around at both ends
	p.scroll()
}

// scroll keeps the cursor inside the visible window.
func (p *modelPicker) scroll() {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+pickerRows {
		p.offset = p.cursor - pickerRows + 1
	}
	if p.offset < 0 {
		p.offset = 0
	}
}

func (p *modelPicker) setFilter(f string) {
	p.filter = f
	p.cursor, p.offset = 0, 0
}

// selected returns the model under the cursor.
func (p *modelPicker) selected() (provider.ModelInfo, bool) {
	vis := p.visible()
	if p.cursor < 0 || p.cursor >= len(vis) {
		return provider.ModelInfo{}, false
	}
	return vis[p.cursor], true
}

// handlePickerKey processes a key while the picker is open.
func (m *Model) handlePickerKey(k tea.KeyMsg) (Model, tea.Cmd) {
	p := m.picker
	switch k.Type {
	case tea.KeyUp, tea.KeyShiftTab:
		p.move(-1)
	case tea.KeyDown, tea.KeyTab:
		p.move(1)
	case tea.KeyPgUp:
		p.move(-pickerRows)
	case tea.KeyPgDown:
		p.move(pickerRows)
	case tea.KeyHome:
		p.cursor = 0
		p.scroll()
	case tea.KeyEnd:
		p.cursor = len(p.visible()) - 1
		p.scroll()
	case tea.KeyEsc:
		m.closePicker()
	case tea.KeyCtrlC:
		return *m, tea.Quit
	case tea.KeyEnter:
		mi, ok := p.selected()
		if !ok {
			return *m, nil
		}
		m.closePicker()
		// Step two: the settings panel opens once the model's details are known.
		if mi.ID == m.cfg.Local.Model {
			if m.modelInfo.ID == mi.ID {
				m.openProfile(m.modelInfo)
				return *m, nil
			}
			m.pendingProfile = mi.ID
			return *m, fetchDetails(m.prov, mi.ID)
		}
		m.pendingProfile = mi.ID
		return *m, m.selectModel(mi.ID, true)
	case tea.KeyBackspace:
		if r := []rune(p.filter); len(r) > 0 {
			p.setFilter(string(r[:len(r)-1]))
		}
	case tea.KeyRunes, tea.KeySpace:
		p.setFilter(p.filter + string(k.Runes))
	}
	return *m, nil
}

func (m *Model) openPicker(models []provider.ModelInfo) {
	m.picker = newModelPicker(models, m.cfg.Local.Model)
	m.ta.Blur()
}

func (m *Model) closePicker() {
	m.picker = nil
	m.ta.Focus()
}

func (m Model) pickerView(width int) string {
	p := m.picker
	vis := p.visible()

	title := lipgloss.NewStyle().Foreground(colAccent).Bold(true).Render("Select local model")
	filter := styleHint.Render("  type to filter")
	if p.filter != "" {
		filter = styleUser.Render("  filter: " + p.filter + "▏")
	}

	var rows []string
	if len(vis) == 0 {
		rows = append(rows, styleNote.Render("  no model matches"))
	}
	end := p.offset + pickerRows
	if end > len(vis) {
		end = len(vis)
	}
	nameW := width - 30
	if nameW < 12 {
		nameW = 12
	}
	for i := p.offset; i < end; i++ {
		mi := vis[i]
		mark := "  "
		if mi.ID == p.current {
			mark = "● "
		}
		name := mi.ID
		if r := []rune(name); len(r) > nameW {
			name = string(r[:nameW-1]) + "…"
		}
		line := fmt.Sprintf("%s%-*s %8s  %s", mark, nameW, name, formatBytes(mi.SizeBytes), mi.Quantization)
		if i == p.cursor {
			line = stylePickerCursor.Render("›" + line)
		} else {
			line = " " + line
		}
		rows = append(rows, line)
	}
	more := ""
	if len(vis) > pickerRows {
		more = fmt.Sprintf("  %d/%d", p.cursor+1, len(vis))
	}
	keys := styleHint.Render("↑/↓ move · enter select · esc cancel" + more)

	box := styleInputBox.BorderForeground(colAccent).Width(width - 2)
	return box.Render(title + filter + "\n" + strings.Join(rows, "\n") + "\n" + keys)
}
