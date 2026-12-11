package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
)

// Appearance (PLAN.md 7.4): the [ui] settings are edited on the Appearance
// tab of /preferences. Colors, theme and background show at once while the
// screen is open (previewAppearance); sizes and the mouse apply on save.

// inputLines is the height of the input box (ui.input_lines).
func (m Model) inputLines() int {
	if n := m.cfg.UI.InputLines; n > 0 {
		return n
	}
	return config.Default().UI.InputLines
}

// previewAppearance shows the draft's colors while /preferences is open.
func (m *Model) previewAppearance(u config.UI) {
	if m.shownUI == u {
		return
	}
	m.shownUI = u
	applyUI(u)
	m.spin.Style = m.spin.Style.Foreground(colAccent)
	m.refresh(false)
}

// applyAppearance makes the running config's [ui] settings take effect:
// palette, input height, layout and mouse capture.
func (m *Model) applyAppearance(prev config.UI) tea.Cmd {
	m.previewAppearance(m.cfg.UI)
	m.ta.SetHeight(m.inputLines())
	m.layout()
	m.refresh(true)
	if prev.Mouse == m.cfg.UI.Mouse {
		return nil
	}
	if m.cfg.UI.Mouse {
		return tea.EnableMouseCellMotion
	}
	return tea.DisableMouse
}

// View paints ocak's own background when ui.background asks for one.
func (m Model) View() string {
	return paintBackground(m.frame(), m.width)
}

// appearanceSample is one line in the current colors, shown on the
// Appearance tab so a theme can be judged before saving.
func appearanceSample() string {
	return strings.Join([]string{
		styleUserPrefix.Render("›") + " " + styleUser.Render("you"),
		styleAssistant.Render("reply"),
		styleNote.Render("note"),
		styleTool.Render("⏺ tool"),
		styleDiffAdd.Render("+ added"),
		styleDiffDel.Render("- removed"),
		styleToolError.Render("⚠ warn"),
		styleError.Render("✗ error"),
		sideStyle(true).Render("LOCAL"),
		sideStyle(false).Render("CLOUD"),
		styleStatus.Render(" status "),
	}, "  ")
}

// fieldSwatch shows the color a field stands for: a theme's palette, the
// painted background, or one color (an override or the theme's).
func fieldSwatch(key, value string) string {
	switch key {
	case "ui.theme":
		t := themeByName(value)
		var b strings.Builder
		for _, c := range []lipgloss.AdaptiveColor{t.accent, t.text, t.ok, t.warn, t.danger, t.local, t.cloud} {
			b.WriteString(lipgloss.NewStyle().Foreground(c).Render("■"))
		}
		return b.String()
	case "ui.background":
		if paintBg == nil {
			return ""
		}
		return swatch(paintBg)
	}
	cols := map[string]lipgloss.AdaptiveColor{
		"ui.colors.accent": colAccent, "ui.colors.text": colText, "ui.colors.muted": colMuted,
		"ui.colors.border": colSubtle, "ui.colors.ok": colOK, "ui.colors.warn": colWarn,
		"ui.colors.danger": colDanger, "ui.colors.local": colLocal, "ui.colors.cloud": colCloud,
		"ui.colors.bar": colBarBack,
	}
	if c, ok := cols[key]; ok {
		return swatch(c)
	}
	return ""
}

// scrollRows keeps a settings tab within max lines: the header stays, the
// rows scroll so the cursor's line is visible, with a marker for what is cut.
func scrollRows(lines []string, header, cursor, max int) []string {
	if len(lines) <= max || max <= header+2 {
		return lines
	}
	rows := lines[header:]
	room := max - header - 2 // two marker lines
	start := cursor - header - room/2
	if start < 0 {
		start = 0
	}
	if start+room > len(rows) {
		start = len(rows) - room
	}
	out := append([]string{}, lines[:header]...)
	out = append(out, styleHint.Render(markIf(start > 0, fmt.Sprintf("  ↑ %d more", start))))
	out = append(out, rows[start:start+room]...)
	below := len(rows) - start - room
	out = append(out, styleHint.Render(markIf(below > 0, fmt.Sprintf("  ↓ %d more", below))))
	return out
}

func markIf(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}
