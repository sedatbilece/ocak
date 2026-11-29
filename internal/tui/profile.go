package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
)

// The profile panel is the second step of /model: after a model is chosen it
// shows that model's request settings, starting from the values in use. Enter
// with nothing changed writes nothing; changed values go to [models."<id>"].
// Full profile editing comes with /settings (stage 5); VRAM estimates for
// each num_ctx come in stage 4.

const (
	fieldCtx = iota
	fieldPredict
	fieldThink
	fieldToolMode
	fieldCount
)

var (
	ctxPresets     = []int{4096, 8192, 16384, 32768, 65536, 131072}
	predictPresets = []int{512, 1024, 2048, 4096, 8192}
	toolModes      = []string{config.ToolModeAuto, config.ToolModeNative, config.ToolModeText}
)

type profilePanel struct {
	id       string
	info     provider.ModelInfo
	field    int
	ctxOpts  []int
	ctxIdx   int
	predOpts []int
	predIdx  int
	think    bool
	canThink bool
	modeIdx  int // index into toolModes

	// Values in use when the panel opened.
	origCtx, origPred int
	origThink         bool
	origMode          int
}

func (p *profilePanel) toolMode() string { return toolModes[p.modeIdx] }

// optionsWith returns presets up to max (0 = no limit), plus max itself and
// cur, sorted and without duplicates.
func optionsWith(presets []int, cur, max int) []int {
	seen := map[int]bool{}
	var out []int
	add := func(v int) {
		if v > 0 && (max <= 0 || v <= max) && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, p := range presets {
		add(p)
	}
	add(max)
	add(cur)
	sort.Ints(out)
	return out
}

func indexOf(opts []int, v int) int {
	for i, o := range opts {
		if o == v {
			return i
		}
	}
	return 0
}

func newProfilePanel(cfg config.Config, info provider.ModelInfo) *profilePanel {
	c := cfg
	c.Local.Model = info.ID
	lp := c.LocalRequestParams()
	ctx := lp.NumCtx
	if info.ContextLength > 0 && ctx > info.ContextLength {
		ctx = info.ContextLength
	}
	p := &profilePanel{
		id: info.ID, info: info,
		ctxOpts:  optionsWith(ctxPresets, ctx, info.ContextLength),
		predOpts: optionsWith(predictPresets, lp.NumPredict, 0),
		think:    lp.Think && info.SupportsThink,
		canThink: info.SupportsThink,
	}
	p.ctxIdx = indexOf(p.ctxOpts, ctx)
	p.predIdx = indexOf(p.predOpts, lp.NumPredict)
	p.fitPredict()
	for i, mode := range toolModes {
		if mode == lp.ToolMode {
			p.modeIdx = i
		}
	}
	p.origCtx, p.origPred, p.origThink, p.origMode = p.ctx(), p.pred(), p.think, p.modeIdx
	return p
}

func (p *profilePanel) ctx() int  { return p.ctxOpts[p.ctxIdx] }
func (p *profilePanel) pred() int { return p.predOpts[p.predIdx] }

// fitPredict keeps num_predict below num_ctx (config validation requires it).
func (p *profilePanel) fitPredict() {
	for p.predIdx > 0 && p.pred() >= p.ctx() {
		p.predIdx--
	}
}

func (p *profilePanel) changed() bool {
	return p.ctx() != p.origCtx || p.pred() != p.origPred || p.think != p.origThink || p.modeIdx != p.origMode
}

// change moves the focused field's value left (-1) or right (+1).
func (p *profilePanel) change(d int) {
	switch p.field {
	case fieldCtx:
		if i := p.ctxIdx + d; i >= 0 && i < len(p.ctxOpts) {
			p.ctxIdx = i
			p.fitPredict()
		}
	case fieldPredict:
		if i := p.predIdx + d; i >= 0 && i < len(p.predOpts) && p.predOpts[i] < p.ctx() {
			p.predIdx = i
		}
	case fieldThink:
		if p.canThink {
			p.think = !p.think
		}
	case fieldToolMode:
		if i := p.modeIdx + d; i >= 0 && i < len(toolModes) {
			p.modeIdx = i
		}
	}
}

func (m *Model) openProfile(info provider.ModelInfo) {
	m.profile = newProfilePanel(m.cfg, info)
	m.ta.Blur()
}

func (m *Model) closeProfile() {
	m.profile = nil
	m.ta.Focus()
}

func (m *Model) handleProfileKey(k tea.KeyMsg) (Model, tea.Cmd) {
	p := m.profile
	switch k.Type {
	case tea.KeyUp, tea.KeyShiftTab:
		p.field = (p.field + fieldCount - 1) % fieldCount
	case tea.KeyDown, tea.KeyTab:
		p.field = (p.field + 1) % fieldCount
	case tea.KeyLeft:
		p.change(-1)
	case tea.KeyRight:
		p.change(1)
	case tea.KeySpace:
		if p.field == fieldThink {
			p.change(1)
		}
	case tea.KeyEsc:
		m.closeProfile()
		m.addEntry(entryNote, "settings for "+p.id+" unchanged")
	case tea.KeyCtrlC:
		return *m, tea.Quit
	case tea.KeyEnter:
		m.closeProfile()
		m.applyProfile(p)
	}
	return *m, nil
}

// applyProfile stores the changed values in the model's profile, in memory
// and in the config file.
func (m *Model) applyProfile(p *profilePanel) {
	summary := fmt.Sprintf("%s: ctx %s · output %s · thinking %s · tools %s",
		p.id, formatCtx(p.ctx()), formatCtx(p.pred()), onOff(p.think), p.toolMode())
	if !p.changed() {
		m.addEntry(entryNote, summary)
		return
	}
	update := func(prof config.ModelProfile) config.ModelProfile {
		if p.ctx() != p.origCtx {
			prof.NumCtx = p.ctx()
		}
		if p.pred() != p.origPred {
			prof.NumPredict = p.pred()
		}
		if p.think != p.origThink {
			t := p.think
			prof.Think = &t
		}
		if p.modeIdx != p.origMode {
			prof.ToolMode = p.toolMode()
		}
		return prof
	}
	if m.cfg.Models == nil {
		m.cfg.Models = map[string]config.ModelProfile{}
	}
	m.cfg.Models[p.id] = update(m.cfg.Models[p.id])

	msg := summary
	if err := saveModelProfile(m.opts.ConfigPath, p.id, update); err != nil {
		m.addEntry(entryError, msg+" — used for this session, but not saved: "+err.Error())
		return
	}
	if m.opts.ConfigPath != "" {
		msg += " (saved to config)"
	}
	if p.ctx() != p.origCtx && m.provStatus.State == provider.StateReady {
		msg += "\nOllama will reload the model with the new context on the next message."
	}
	m.addEntry(entryNote, msg)
}

// saveModelProfile updates one [models."<id>"] entry in the config file,
// leaving every other setting as it is on disk.
func saveModelProfile(path, id string, update func(config.ModelProfile) config.ModelProfile) error {
	if path == "" {
		return nil
	}
	cfg, _, err := config.Load(path)
	if err != nil {
		return err
	}
	if cfg.Models == nil {
		cfg.Models = map[string]config.ModelProfile{}
	}
	cfg.Models[id] = update(cfg.Models[id])
	return config.Save(path, cfg)
}

// vramNote describes the estimated memory for a context size and how it
// compares with the free VRAM (PLAN.md L5): green fits, yellow is tight
// (over 90%), red spills to the CPU.
func (m Model) vramNote(mi provider.ModelInfo, ctx int) (string, lipgloss.Style) {
	est, measured := m.vram.Estimate(mi, ctx)
	if est <= 0 {
		return "num_ctx · more context uses more VRAM", styleHint
	}
	approx := "≈"
	if !measured {
		approx = "~" // formula only: this model has not been loaded yet
	}
	note := fmt.Sprintf("%s%.1f GB", approx, float64(est)/1e9)
	avail, ok := m.vramAvailable()
	if !ok {
		return note + " (GPU size unknown)", styleHint
	}
	note += fmt.Sprintf(" of %.1f GB free VRAM", float64(avail)/1e9)
	switch r := float64(est) / float64(avail); {
	case r > 1:
		return note + " · spills to CPU (slow)", lipgloss.NewStyle().Foreground(colDanger)
	case r > 0.9:
		return note + " · tight", lipgloss.NewStyle().Foreground(colWarn)
	}
	return note, lipgloss.NewStyle().Foreground(colOK)
}

// toolModeNote explains the selected tool-call mode for this model.
func toolModeNote(mode string, supportsTools bool) string {
	switch mode {
	case config.ToolModeNative:
		return "Ollama parses the calls"
	case config.ToolModeText:
		return "ocak parses the calls (for models that break native calls)"
	}
	if supportsTools {
		return "native for this model"
	}
	return "text for this model (no native tool support)"
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (m Model) profileView(width int) string {
	p := m.profile
	title := lipgloss.NewStyle().Foreground(colAccent).Bold(true).Render("Settings for " + p.id)
	maxCtx := "unknown"
	if p.info.ContextLength > 0 {
		maxCtx = formatCtx(p.info.ContextLength)
	}
	sub := styleHint.Render("  model max context " + maxCtx)

	think := onOff(p.think)
	thinkNote := "think"
	if !p.canThink {
		think, thinkNote = "off", "not supported by this model"
	}
	ctxNote, ctxStyle := m.vramNote(p.info, p.ctx())
	rows := []struct {
		label, value, note string
		style              lipgloss.Style
	}{
		{"Context", formatCtx(p.ctx()), ctxNote, ctxStyle},
		{"Output limit", formatCtx(p.pred()), "num_predict · max tokens per reply", styleHint},
		{"Thinking", think, thinkNote, styleHint},
		{"Tool calls", p.toolMode(), toolModeNote(p.toolMode(), p.info.SupportsTools), styleHint},
	}
	var lines []string
	for i, r := range rows {
		val := fmt.Sprintf("‹ %-5s ›", r.value)
		line := fmt.Sprintf("%-13s %s  %s", r.label, val, r.style.Render(r.note))
		if i == p.field {
			line = stylePickerCursor.Render("› ") + stylePickerCursor.Render(fmt.Sprintf("%-13s %s", r.label, val)) +
				"  " + r.style.Render(r.note)
		} else {
			line = "  " + line
		}
		lines = append(lines, line)
	}
	keys := styleHint.Render("↑/↓ field · ←/→ change · enter save · esc keep current")
	box := styleInputBox.BorderForeground(colAccent).Width(width - 2)
	return box.Render(title + sub + "\n" + strings.Join(lines, "\n") + "\n" + keys)
}
