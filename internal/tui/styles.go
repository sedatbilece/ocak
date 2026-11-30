package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
)

// Palette. AdaptiveColor picks the light or dark value from the terminal background.
var (
	colAccent  = lipgloss.AdaptiveColor{Light: "#5A3FD6", Dark: "#A08CFF"}
	colMuted   = lipgloss.AdaptiveColor{Light: "#6B6B76", Dark: "#8A8A96"}
	colSubtle  = lipgloss.AdaptiveColor{Light: "#D9D9E0", Dark: "#3A3A44"}
	colText    = lipgloss.AdaptiveColor{Light: "#1C1C22", Dark: "#E6E6EC"}
	colOK      = lipgloss.AdaptiveColor{Light: "#1F8A4C", Dark: "#4CC38A"}
	colWarn    = lipgloss.AdaptiveColor{Light: "#A86400", Dark: "#F0B429"}
	colDanger  = lipgloss.AdaptiveColor{Light: "#C62828", Dark: "#FF6B6B"}
	colLocal   = lipgloss.AdaptiveColor{Light: "#0B7A75", Dark: "#3CC8C0"}
	colCloud   = lipgloss.AdaptiveColor{Light: "#1E5BB8", Dark: "#6EA8FF"}
	colBarBack = lipgloss.AdaptiveColor{Light: "#ECECF1", Dark: "#24242C"}
)

var (
	styleHeader     = lipgloss.NewStyle().Foreground(colMuted)
	styleHeaderName = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleUserPrefix = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleUser       = lipgloss.NewStyle().Foreground(colText).Bold(true)
	styleAssistant  = lipgloss.NewStyle().Foreground(colText)
	styleNote       = lipgloss.NewStyle().Foreground(colMuted).Italic(true)
	styleError      = lipgloss.NewStyle().Foreground(colDanger)
	styleInputBox   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colSubtle).
			Padding(0, 1)
	styleInputBoxActive = styleInputBox.BorderForeground(colAccent)
	styleStatus         = lipgloss.NewStyle().Background(colBarBack).Foreground(colText)
	styleStatusMuted    = lipgloss.NewStyle().Background(colBarBack).Foreground(colMuted)
	styleHint           = lipgloss.NewStyle().Foreground(colMuted)
	stylePickerCursor   = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleTool           = lipgloss.NewStyle().Foreground(colLocal)
	styleToolError      = lipgloss.NewStyle().Foreground(colWarn)
	styleDiffAdd        = lipgloss.NewStyle().Foreground(colOK)
	styleDiffDel        = lipgloss.NewStyle().Foreground(colDanger)
)

func sideStyle(local bool) lipgloss.Style {
	c := colCloud
	if local {
		c = colLocal
	}
	return lipgloss.NewStyle().Background(c).Foreground(lipgloss.Color("#FFFFFF")).Bold(true).Padding(0, 1)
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
