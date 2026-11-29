package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
)

// statusInfo is everything the status bar shows. It is plain data so the
// formatting functions can be unit-tested without a running program.
type statusInfo struct {
	Side        config.Side
	Mode        config.Mode
	Model       string
	State       provider.ModelState
	ContextUsed int
	ContextMax  int
	TokPerSec   float64
	Streaming   bool
	Provider    string
}

// formatTokens renders 7234 as "7.2K" and 512 as "512".
func formatTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return trimZero(fmt.Sprintf("%.1fM", float64(n)/1_000_000))
	case n >= 1000:
		return trimZero(fmt.Sprintf("%.1fK", float64(n)/1000))
	default:
		return fmt.Sprintf("%d", n)
	}
}

func trimZero(s string) string { return strings.Replace(s, ".0", "", 1) }

// contextBar renders a fixed-width bar such as "███████░░░".
func contextBar(used, max, width int) string {
	if width <= 0 {
		return ""
	}
	filled := 0
	if max > 0 {
		filled = int(float64(used) / float64(max) * float64(width))
		if filled > width {
			filled = width
		}
		if filled < 0 {
			filled = 0
		}
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

// contextText renders "7.2K/16K 45%", or "7.2K/?" when the limit is unknown.
func contextText(used, max int) string {
	if max <= 0 {
		return formatTokens(used) + "/?"
	}
	pct := int(float64(used) / float64(max) * 100)
	return fmt.Sprintf("%s/%s %d%%", formatTokens(used), formatCtx(max), pct)
}

// renderStatus draws the one-line status bar at the given width.
func renderStatus(s statusInfo, width int) string {
	local := s.Side == config.SideLocal
	side := sideStyle(local).Render(strings.ToUpper(string(s.Side)))

	model := s.Model
	if model == "" {
		model = "no model"
	}
	stateDot := lipgloss.NewStyle().Background(colBarBack).Foreground(stateColor(s.State)).Render("●")
	left := side + styleStatus.Render(" "+model+" ") + stateDot + styleStatusMuted.Render(" "+string(s.State)+" ")

	ratio := 0.0
	if s.ContextMax > 0 {
		ratio = float64(s.ContextUsed) / float64(s.ContextMax)
	}
	bar := lipgloss.NewStyle().Background(colBarBack).Foreground(levelColor(ratio)).Render(contextBar(s.ContextUsed, s.ContextMax, 10))
	ctx := styleStatusMuted.Render(" ctx ") + bar + styleStatus.Render(" "+contextText(s.ContextUsed, s.ContextMax)+" ")

	right := ""
	if s.Streaming {
		right += styleStatusMuted.Render(" streaming… ")
	}
	if s.TokPerSec > 0 {
		right += styleStatus.Render(fmt.Sprintf(" %.0f tok/s ", s.TokPerSec))
	}
	if local {
		right += styleStatusMuted.Render(" GPU n/a ")
	}
	right += styleStatusMuted.Render(" " + string(s.Mode) + " ")

	gap := width - lipgloss.Width(left) - lipgloss.Width(ctx) - lipgloss.Width(right)
	if gap < 1 {
		// Too narrow: drop the context bar text first, then the right block.
		ctx = styleStatus.Render(" " + contextText(s.ContextUsed, s.ContextMax) + " ")
		gap = width - lipgloss.Width(left) - lipgloss.Width(ctx) - lipgloss.Width(right)
		if gap < 1 {
			right = ""
			gap = width - lipgloss.Width(left) - lipgloss.Width(ctx)
		}
	}
	if gap < 0 {
		gap = 0
	}
	line := left + ctx + styleStatus.Render(strings.Repeat(" ", gap)) + right
	return lipgloss.NewStyle().MaxWidth(width).Render(line)
}

func stateColor(st provider.ModelState) lipgloss.AdaptiveColor {
	switch st {
	case provider.StateReady:
		return colOK
	case provider.StateLoading:
		return colWarn
	case provider.StateError:
		return colDanger
	default:
		return colMuted
	}
}

// formatCtx renders context sizes, which are usually multiples of 1024:
// 16384 as "16K", 40960 as "40K". Other values fall back to formatTokens.
func formatCtx(n int) string {
	if n >= 1024 && n%1024 == 0 {
		return fmt.Sprintf("%dK", n/1024)
	}
	return formatTokens(n)
}
