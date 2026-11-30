package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/telemetry"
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

	// Local side (stage 4).
	LoadedLeft time.Duration       // keep_alive time left; 0 = unknown
	GPU        *telemetry.GPUStats // nil when not available
	GPUNote    string              // why GPU is nil: "off", "n/a", an error
	GPUFrac    float64             // model share in VRAM, 0..1; -1 unknown
	ModelBytes int64               // model size in memory (Ollama)
	LoadedCtx  int                 // context the model is loaded with now; 0 unknown

	// Cloud side (stage 6).
	LastCost    float64 // USD, last request
	SessionCost float64 // USD, this session
	Budget      float64 // session limit, 0 = none
	Credit      float64 // remaining USD
	CreditKnown bool
	CacheFrac   float64 // cached share of the last prompt; -1 unknown
	Requests    int     // cloud requests this session
}

// statusHeight is the number of lines the status bar takes.
func (s statusInfo) statusHeight() int {
	if s.Side == config.SideLocal {
		return 2
	}
	return 1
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

// renderStatus draws the status bar: one line on the cloud side, two on the
// local side (model and context, then GPU).
func renderStatus(s statusInfo, width int) string {
	first := renderMainLine(s, width)
	if s.Side != config.SideLocal {
		return first
	}
	return first + "\n" + renderGPULine(s, width)
}

// renderMainLine is the side, model, state, context and mode line.
func renderMainLine(s statusInfo, width int) string {
	local := s.Side == config.SideLocal
	side := sideStyle(local).Render(strings.ToUpper(string(s.Side)))

	model := s.Model
	if model == "" {
		model = "no model"
	}
	stateDot := lipgloss.NewStyle().Background(colBarBack).Foreground(stateColor(s.State)).Render("●")
	state := string(s.State)
	if s.State == provider.StateReady && s.LoadedLeft > 0 {
		state = "loaded " + formatDuration(s.LoadedLeft)
	}
	if s.State == provider.StateReady && s.LoadedCtx > 0 && s.ContextMax > 0 && s.LoadedCtx != s.ContextMax {
		state = fmt.Sprintf("loaded %s → %s next message", formatCtx(s.LoadedCtx), formatCtx(s.ContextMax))
	}
	left := side + styleStatus.Render(" "+model+" ") + stateDot + styleStatusMuted.Render(" "+state+" ")

	ratio := 0.0
	if s.ContextMax > 0 {
		ratio = float64(s.ContextUsed) / float64(s.ContextMax)
	}
	bar := lipgloss.NewStyle().Background(colBarBack).Foreground(levelColor(ratio)).Render(contextBar(s.ContextUsed, s.ContextMax, 10))
	ctx := styleStatusMuted.Render(" ctx ") + bar + styleStatus.Render(" "+contextText(s.ContextUsed, s.ContextMax)+" ")

	// The mode is never dropped: Tab changes it and it decides whether
	// tools ask for approval.
	mode := styleStatus.Render(" ") + styleMode(s.Mode).Render(" "+string(s.Mode)+" ")
	if s.Mode == config.ModeBypass {
		// Impossible to miss: nothing asks for approval in this mode.
		mode = styleStatus.Render(" ") + lipgloss.NewStyle().Background(colDanger).Foreground(lipgloss.Color("#FFFFFF")).Bold(true).Render(" BYPASS ")
	}
	// Optional parts, dropped from the end when the line is too narrow.
	var extras []string
	if s.Streaming {
		extras = append(extras, styleStatusMuted.Render(" streaming… "))
	}
	if !local {
		extras = append(extras, renderCost(s))
	}
	if s.TokPerSec > 0 && !local { // local shows speed on the GPU line
		extras = append(extras, styleStatus.Render(fmt.Sprintf(" %.0f tok/s ", s.TokPerSec)))
	}

	fits := func() int {
		return width - lipgloss.Width(left) - lipgloss.Width(ctx) - lipgloss.Width(strings.Join(extras, "")) - lipgloss.Width(mode)
	}
	gap := fits()
	if gap < 1 {
		// Too narrow: drop the context bar first, then the extras from the end.
		ctx = styleStatus.Render(" " + contextText(s.ContextUsed, s.ContextMax) + " ")
		gap = fits()
	}
	for gap < 1 && len(extras) > 0 {
		extras = extras[:len(extras)-1]
		gap = fits()
	}
	if gap < 0 {
		gap = 0
	}
	line := left + ctx + styleStatus.Render(strings.Repeat(" ", gap)) + strings.Join(extras, "") + mode
	return lipgloss.NewStyle().MaxWidth(width).Render(line)
}

// renderCost is the cloud side's cost block (PLAN.md 7.2):
// "req $0.012 · session $0.384/$2.00 · credit $18.62 · cache 72%".
func renderCost(s statusInfo) string {
	sep := styleStatusMuted.Render(" · ")
	var parts []string
	if s.Requests > 0 {
		parts = append(parts, styleStatusMuted.Render("req ")+styleStatus.Render(formatUSD(s.LastCost)))
	}
	session := formatUSD(s.SessionCost)
	style := styleStatus
	if s.Budget > 0 {
		session += "/" + formatUSD(s.Budget)
		if r := s.SessionCost / s.Budget; r >= 0.8 {
			style = lipgloss.NewStyle().Background(colBarBack).Foreground(levelColor(r))
		}
	}
	parts = append(parts, styleStatusMuted.Render("session ")+style.Render(session))
	if s.CreditKnown {
		parts = append(parts, styleStatusMuted.Render("credit ")+styleStatus.Render(formatUSD(s.Credit)))
	}
	if s.CacheFrac >= 0 && s.Requests > 0 {
		parts = append(parts, styleStatusMuted.Render("cache ")+styleStatus.Render(fmt.Sprintf("%d%%", int(s.CacheFrac*100+0.5))))
	}
	return styleStatus.Render(" ") + strings.Join(parts, sep) + styleStatus.Render(" ")
}

// renderGPULine is the local side's second line, e.g.
// "GPU RTX 4060 Ti ▕███░░░▏ 54% · VRAM 6.9/8.0 GB · 61°C · 120 W · model 100% GPU   38 tok/s".
func renderGPULine(s statusInfo, width int) string {
	bg := func(c lipgloss.AdaptiveColor) lipgloss.Style {
		return lipgloss.NewStyle().Background(colBarBack).Foreground(c)
	}
	sep := styleStatusMuted.Render(" · ")
	var parts []string
	if g := s.GPU; g != nil {
		parts = append(parts, styleStatusMuted.Render(" GPU ")+styleStatus.Render(g.ShortName()+" ")+
			bg(colAccent).Render("▕"+contextBar(g.Util, 100, 6)+"▏")+styleStatus.Render(fmt.Sprintf(" %d%%", g.Util)))
		mem := float64(g.MemUsedMB) / float64(g.MemTotalMB)
		parts = append(parts, styleStatusMuted.Render("VRAM ")+
			bg(levelColor(mem)).Render(fmt.Sprintf("%.1f/%.1f GB", float64(g.MemUsedMB)/1024, float64(g.MemTotalMB)/1024)))
		if g.TempC >= 0 {
			tc := colText
			switch {
			case g.TempC >= 85:
				tc = colDanger
			case g.TempC >= 75:
				tc = colWarn
			}
			parts = append(parts, bg(tc).Render(fmt.Sprintf("%.0f°C", g.TempC)))
		}
		if g.PowerW >= 0 {
			parts = append(parts, styleStatus.Render(fmt.Sprintf("%.0f W", g.PowerW)))
		}
	} else {
		note := s.GPUNote
		if note == "" {
			note = "n/a"
		}
		parts = append(parts, styleStatusMuted.Render(" GPU "+note))
	}
	switch {
	case s.GPUFrac >= 0 && s.GPUFrac < 0.995:
		gpu := int(s.GPUFrac*100 + 0.5)
		parts = append(parts, lipgloss.NewStyle().Background(colDanger).Foreground(lipgloss.Color("#FFFFFF")).Bold(true).
			Render(fmt.Sprintf(" model GPU %d%% / CPU %d%% ", gpu, 100-gpu)))
	case s.GPUFrac >= 0:
		label := "model 100% GPU"
		if s.ModelBytes > 0 {
			label = fmt.Sprintf("model %.1f GB · 100%% GPU", float64(s.ModelBytes)/1e9)
		}
		parts = append(parts, bg(colOK).Render(label))
	}
	left := strings.Join(parts, sep)

	right := ""
	if s.TokPerSec > 0 {
		right = styleStatus.Render(fmt.Sprintf(" %.0f tok/s ", s.TokPerSec))
	}
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 0 {
		gap = 0
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(left + styleStatus.Render(strings.Repeat(" ", gap)) + right)
}

// formatDuration renders a keep_alive countdown: "28m", "1h05m", "45s".
func formatDuration(d time.Duration) string {
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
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
