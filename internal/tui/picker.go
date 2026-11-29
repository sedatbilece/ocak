package tui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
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
	cloud   bool            // rows show context and price instead of size and quantization
	favs    map[string]bool // starred models (cloud), listed first
}

// setFavorites stars ids and moves them to the top, keeping the catalog
// order within both groups. The cursor stays on the model it was on.
func (p *modelPicker) setFavorites(ids []string) {
	sel, ok := p.selected()
	p.favs = map[string]bool{}
	for _, id := range ids {
		p.favs[id] = true
	}
	sort.SliceStable(p.all, func(i, j int) bool { return p.favs[p.all[i].ID] && !p.favs[p.all[j].ID] })
	target := p.current
	if ok {
		target = sel.ID
	}
	p.cursor = 0
	for i, mi := range p.visible() {
		if mi.ID == target {
			p.cursor = i
		}
	}
	p.scroll()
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

// visible returns the models matching the filter. Words are matched as
// case-insensitive substrings of the id; on the cloud side "+tools",
// "+free" and "+think" keep only models with that property, and a size such
// as "128k" keeps models with at least that much context (PLAN.md C2).
func (p *modelPicker) visible() []provider.ModelInfo {
	if p.filter == "" {
		return p.all
	}
	var words []string
	minCtx := 0
	var need []string
	for _, w := range strings.Fields(strings.ToLower(p.filter)) {
		switch {
		case strings.HasPrefix(w, "+") && len(w) > 1:
			need = append(need, w[1:])
		case ctxSizeRe.MatchString(w):
			minCtx = parseCtxSize(w)
		default:
			words = append(words, w)
		}
	}
	var out []provider.ModelInfo
next:
	for _, mi := range p.all {
		id := strings.ToLower(mi.ID)
		for _, w := range words {
			if !strings.Contains(id, w) {
				continue next
			}
		}
		if minCtx > 0 && mi.ContextLength < minCtx {
			continue
		}
		for _, n := range need {
			switch {
			case strings.HasPrefix("tools", n):
				if !mi.SupportsTools {
					continue next
				}
			case strings.HasPrefix("free", n):
				if mi.PriceVaries || mi.PricePromptPerM != 0 || mi.PriceCompletionPerM != 0 {
					continue next
				}
			case strings.HasPrefix("favorite", n), strings.HasPrefix("star", n):
				if !p.favs[mi.ID] {
					continue next
				}
			case strings.HasPrefix("think", n), strings.HasPrefix("reasoning", n):
				if !mi.SupportsThink {
					continue next
				}
			}
		}
		out = append(out, mi)
	}
	return out
}

var ctxSizeRe = regexp.MustCompile(`^\d+k$`)

// parseCtxSize reads "128k" as 128000 (catalog sizes are decimal or binary;
// 128k must match both 128000 and 131072).
func parseCtxSize(s string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(s, "k"))
	return n * 1000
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
	case tea.KeyCtrlF:
		if p.cloud {
			if mi, ok := p.selected(); ok {
				m.toggleFavorite(mi.ID)
			}
		}
	case tea.KeyCtrlC:
		return *m, tea.Quit
	case tea.KeyEnter:
		mi, ok := p.selected()
		if !ok {
			return *m, nil
		}
		m.closePicker()
		if m.cfg.General.Side == config.SideCloud {
			if mi.ID == m.cfg.Cloud.Model {
				return *m, nil
			}
			return *m, m.selectModel(mi.ID, true)
		}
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
	m.picker = newModelPicker(models, m.cfg.ActiveModel())
	m.picker.cloud = m.cfg.General.Side == config.SideCloud
	if m.picker.cloud {
		m.picker.setFavorites(m.cfg.Cloud.FavoriteModels)
	}
	m.ta.Blur()
}

func (m *Model) closePicker() {
	m.picker = nil
	m.ta.Focus()
}

func (m Model) pickerView(width int) string {
	p := m.picker
	vis := p.visible()

	label := "Select local model"
	hint := "  type to filter"
	if p.cloud {
		label = "Select cloud model"
		hint = "  type to filter · +fav +tools +free +think 128k"
	}
	title := lipgloss.NewStyle().Foreground(colAccent).Bold(true).Render(label)
	filter := styleHint.Render(hint)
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
	if p.cloud {
		nameW = width - 42
	}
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
		if p.cloud {
			star := "  "
			if p.favs[mi.ID] {
				star = "★ "
			}
			line = fmt.Sprintf("%s%s%-*s %6s  %s  %s", mark, star, nameW-2, name, formatCtx(mi.ContextLength), priceText(mi), toolsMark(mi))
		}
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
	help := "↑/↓ move · enter select · esc cancel"
	if p.cloud {
		help = "↑/↓ move · enter select · ctrl+f ★ favorite · esc cancel"
	}
	keys := styleHint.Render(help + more)

	box := styleInputBox.BorderForeground(colAccent).Width(width - 2)
	return box.Render(title + filter + "\n" + strings.Join(rows, "\n") + "\n" + keys)
}

// priceText renders prompt/completion prices per 1M tokens: "$3/$15", "free".
func priceText(mi provider.ModelInfo) string {
	if mi.PriceVaries {
		return fmt.Sprintf("%13s", "varies")
	}
	if mi.PricePromptPerM == 0 && mi.PriceCompletionPerM == 0 {
		return fmt.Sprintf("%13s", "free")
	}
	return fmt.Sprintf("%13s", trimPrice(mi.PricePromptPerM)+"/"+trimPrice(mi.PriceCompletionPerM))
}

func trimPrice(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return "$" + s
}

func toolsMark(mi provider.ModelInfo) string {
	if mi.SupportsTools {
		return "tools"
	}
	return "     "
}

// toggleFavorite stars or unstars a cloud model and saves the list to the
// config file (only that key; other runtime changes are not written).
func (m *Model) toggleFavorite(id string) {
	var out []string
	found := false
	for _, f := range m.cfg.Cloud.FavoriteModels {
		if f == id {
			found = true
			continue
		}
		out = append(out, f)
	}
	if !found {
		out = append(out, id)
	}
	if out == nil {
		out = []string{}
	}
	m.cfg.Cloud.FavoriteModels = out
	if m.picker != nil {
		m.picker.setFavorites(out)
	}
	if path := m.opts.ConfigPath; path != "" {
		if cfg, _, err := config.Load(path); err == nil {
			cfg.Cloud.FavoriteModels = out
			if err := config.Save(path, cfg); err != nil {
				m.addEntry(entryError, "favorite not saved: "+err.Error())
			}
		}
	}
}
