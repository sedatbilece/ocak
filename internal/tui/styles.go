package tui

import (
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
)

// The palette and styles are package state rebuilt by applyUI from the
// [ui] settings (theme, color overrides, borders, background). Bubble Tea
// calls Update and View from one goroutine, so this is not shared between
// goroutines. AdaptiveColor picks the light or dark value from the terminal
// background (or from ui.background when ocak paints its own).
var (
	colAccent, colMuted, colSubtle, colText    lipgloss.AdaptiveColor
	colOK, colWarn, colDanger, colLocal        lipgloss.AdaptiveColor
	colCloud, colBarBack, colBadgeText, colBkg lipgloss.AdaptiveColor

	styleHeader, styleHeaderName, styleUserPrefix, styleUser lipgloss.Style
	styleAssistant, styleNote, styleError                    lipgloss.Style
	styleInputBox, styleInputBoxActive                       lipgloss.Style
	styleStatus, styleStatusMuted, styleHint                 lipgloss.Style
	stylePickerCursor, styleTool, styleToolError             lipgloss.Style
	styleDiffAdd, styleDiffDel                               lipgloss.Style

	// paintBg is the background ocak paints behind everything; nil leaves
	// the terminal's own.
	paintBg lipgloss.TerminalColor
)

var (
	termDarkOnce sync.Once
	termDark     bool // the terminal's own background, detected once
)

func init() { applyUI(config.Default().UI) }

// applyUI rebuilds the palette and styles from the appearance settings.
func applyUI(u config.UI) {
	termDarkOnce.Do(func() { termDark = lipgloss.HasDarkBackground() })
	t := themeByName(u.Theme)
	pick := func(theme lipgloss.AdaptiveColor, override string) lipgloss.AdaptiveColor {
		if override == "" {
			return theme
		}
		return lipgloss.AdaptiveColor{Light: override, Dark: override}
	}
	o := u.Colors
	colAccent = pick(t.accent, o.Accent)
	colText = pick(t.text, o.Text)
	colMuted = pick(t.muted, o.Muted)
	colSubtle = pick(t.subtle, o.Border)
	colOK = pick(t.ok, o.OK)
	colWarn = pick(t.warn, o.Warn)
	colDanger = pick(t.danger, o.Danger)
	colLocal = pick(t.local, o.Local)
	colCloud = pick(t.cloud, o.Cloud)
	colBarBack = pick(t.bar, o.Bar)
	colBadgeText = t.badge
	colBkg = t.bg

	// Background: a painted one decides light or dark for adaptive colors.
	paintBg = nil
	dark := termDark
	switch bg := u.Background; {
	case bg == "theme":
		c := t.bg.Light
		if termDark {
			c = t.bg.Dark
		}
		paintBg = lipgloss.Color(c)
	case strings.HasPrefix(bg, "#"):
		paintBg = lipgloss.Color(bg)
		dark = isDarkHex(bg)
	}
	lipgloss.SetHasDarkBackground(dark)

	border := borderByName(u.Border)
	styleHeader = lipgloss.NewStyle().Foreground(colMuted)
	styleHeaderName = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleUserPrefix = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleUser = lipgloss.NewStyle().Foreground(colText).Bold(true)
	styleAssistant = lipgloss.NewStyle().Foreground(colText)
	styleNote = lipgloss.NewStyle().Foreground(colMuted).Italic(true)
	styleError = lipgloss.NewStyle().Foreground(colDanger)
	styleInputBox = lipgloss.NewStyle().Border(border).BorderForeground(colSubtle).Padding(0, 1)
	styleInputBoxActive = styleInputBox.BorderForeground(colAccent)
	styleStatus = lipgloss.NewStyle().Background(colBarBack).Foreground(colText)
	styleStatusMuted = lipgloss.NewStyle().Background(colBarBack).Foreground(colMuted)
	styleHint = lipgloss.NewStyle().Foreground(colMuted)
	stylePickerCursor = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleTool = lipgloss.NewStyle().Foreground(colLocal)
	styleToolError = lipgloss.NewStyle().Foreground(colWarn)
	styleDiffAdd = lipgloss.NewStyle().Foreground(colOK)
	styleDiffDel = lipgloss.NewStyle().Foreground(colDanger)
}

func borderByName(name string) lipgloss.Border {
	switch name {
	case "normal":
		return lipgloss.NormalBorder()
	case "thick":
		return lipgloss.ThickBorder()
	case "double":
		return lipgloss.DoubleBorder()
	}
	return lipgloss.RoundedBorder()
}

// isDarkHex reports whether a #RGB/#RRGGBB color is dark (relative luminance < 0.5).
func isDarkHex(hex string) bool {
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return true
	}
	ch := func(i int) float64 {
		v, _ := strconv.ParseUint(h[i:i+2], 16, 8)
		return float64(v) / 255
	}
	return 0.2126*ch(0)+0.7152*ch(2)+0.0722*ch(4) < 0.5
}

// paintBackground fills the whole frame with paintBg: every line starts
// with the background, gets it back after each reset, and is padded to the
// full width. Styles with their own background (status bar, badges) keep it.
func paintBackground(view string, width int) string {
	if paintBg == nil {
		return view
	}
	probe := lipgloss.NewStyle().Background(paintBg).Foreground(colText).Render("x")
	i := strings.Index(probe, "x")
	if i <= 0 {
		return view // no colors (tests, NO_COLOR)
	}
	return paintLines(view, width, probe[:i])
}

// paintLines puts the background sequence on at the start of every line and
// after every reset, and pads each line to width.
func paintLines(view string, width int, on string) string {
	lines := strings.Split(view, "\n")
	for n, l := range lines {
		l = strings.ReplaceAll(l, "\x1b[0m", "\x1b[0m"+on)
		l = strings.ReplaceAll(l, "\x1b[m", "\x1b[m"+on)
		if pad := width - lipgloss.Width(l); pad > 0 {
			l += strings.Repeat(" ", pad)
		}
		lines[n] = on + l + "\x1b[0m"
	}
	return strings.Join(lines, "\n")
}

// swatch shows a color as a small block, for /preferences.
func swatch(c lipgloss.TerminalColor) string {
	return lipgloss.NewStyle().Foreground(c).Render("■■")
}

func sideStyle(local bool) lipgloss.Style {
	c := colCloud
	if local {
		c = colLocal
	}
	return lipgloss.NewStyle().Background(c).Foreground(colBadgeText).Bold(true).Padding(0, 1)
}

// styleMode colors the status bar's mode label (bypass has its own red badge).
func styleMode(m config.Mode) lipgloss.Style {
	c := colAccent
	if m == config.ModePlan {
		c = colWarn
	}
	return lipgloss.NewStyle().Background(colBarBack).Foreground(c).Bold(true)
}

// levelColor maps a 0..1 usage ratio to ok/warn/danger.
func levelColor(ratio float64) lipgloss.AdaptiveColor {
	switch {
	case ratio >= 0.75:
		return colDanger
	case ratio >= 0.60:
		return colWarn
	default:
		return colOK
	}
}
