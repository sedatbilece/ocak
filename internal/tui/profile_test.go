package tui

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
)

func keyOf(t tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: t} }

// pickModel opens /model, moves the cursor by moves rows and presses Enter,
// running the follow-up commands so the settings panel can open.
func pickModel(t *testing.T, m Model, moves int) Model {
	t.Helper()
	m = typeText(m, "/model")
	next, cmd := m.Update(keyOf(tea.KeyEnter))
	m = runAll(t, next.(Model), cmd)
	for i := 0; i < moves; i++ {
		m = press(m, keyOf(tea.KeyDown))
	}
	next, cmd = m.Update(keyOf(tea.KeyEnter))
	return runAll(t, next.(Model), cmd)
}

func TestOptionsWith(t *testing.T) {
	got := optionsWith([]int{4096, 8192, 16384, 32768}, 12000, 20000)
	want := []int{4096, 8192, 12000, 16384, 20000}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestProfilePanelOpensAfterPickingNewModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	config.Save(path, cfg)
	m, _ := newLocalModel(t, cfg, path)

	m = pickModel(t, m, 1) // big:8b -> wraps to small:4b
	if m.profile == nil || m.profile.id != "small:4b" {
		t.Fatalf("panel = %+v", m.profile)
	}
	// 16K configured, small:4b max is 8K: the panel starts at the capped value.
	if m.profile.ctx() != 8192 || m.profile.pred() != 2048 {
		t.Errorf("start ctx=%d pred=%d", m.profile.ctx(), m.profile.pred())
	}
	if !strings.Contains(m.View(), "Settings for small:4b") {
		t.Error("panel not rendered")
	}
	// No option above the model's maximum.
	for _, o := range m.profile.ctxOpts {
		if o > 8192 {
			t.Errorf("option %d above model max", o)
		}
	}

	// Enter without changes writes no profile.
	m = press(m, keyOf(tea.KeyEnter))
	if m.profile != nil {
		t.Fatal("panel still open")
	}
	saved, _, _ := config.Load(path)
	if _, ok := saved.Models["small:4b"]; ok {
		t.Errorf("profile written without changes: %+v", saved.Models)
	}
	if saved.Local.Model != "small:4b" {
		t.Errorf("model not saved: %q", saved.Local.Model)
	}
}

func TestProfilePanelSavesChangedValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	config.Save(path, cfg)
	m, p := newLocalModel(t, cfg, path)

	m = pickModel(t, m, 0) // re-pick the current model: opens its settings
	if m.profile == nil || m.profile.id != "big:8b" || m.profile.ctx() != 16384 {
		t.Fatalf("panel = %+v", m.profile)
	}
	m = press(m, keyOf(tea.KeyRight)) // ctx 16K -> 20K (the next step)
	m = press(m, keyOf(tea.KeyDown))
	m = press(m, keyOf(tea.KeyLeft)) // output 2K -> 1K
	m = press(m, keyOf(tea.KeyDown))
	m = press(m, keyOf(tea.KeySpace)) // thinking off -> on
	m = press(m, keyOf(tea.KeyEnter))

	want := config.ModelProfile{NumCtx: 20480, NumPredict: 1024}
	saved, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := saved.Models["big:8b"]
	if got.NumCtx != want.NumCtx || got.NumPredict != want.NumPredict || got.Think == nil || !*got.Think {
		t.Fatalf("saved profile = %+v", got)
	}
	if got.Temperature != nil {
		t.Errorf("unchanged temperature written: %v", *got.Temperature)
	}

	// The next request uses the new values.
	m = typeText(m, "hi")
	next, cmd := m.Update(keyOf(tea.KeyEnter))
	runAll(t, next.(Model), cmd)
	r := p.lastReq
	if r.NumCtx != 20480 || r.MaxTokens != 1024 || r.Think == nil || !*r.Think {
		t.Errorf("request ctx=%d max=%d think=%v", r.NumCtx, r.MaxTokens, r.Think)
	}
}

func TestProfilePanelEscKeepsSettings(t *testing.T) {
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	m, _ := newLocalModel(t, cfg, "")
	m = pickModel(t, m, 0)
	m = press(m, keyOf(tea.KeyRight))
	m = press(m, keyOf(tea.KeyEsc))
	if m.profile != nil || len(m.cfg.Models) != 0 {
		t.Fatalf("esc: panel=%v models=%+v", m.profile, m.cfg.Models)
	}
}

func TestOutputLimitStaysBelowContext(t *testing.T) {
	cfg := config.Default()
	cfg.Local.NumCtx = 4096
	cfg.Local.NumPredict = 2048
	p := newProfilePanel(cfg, provider.ModelInfo{ID: "x", ContextLength: 8192})
	p.field = fieldPredict
	for i := 0; i < 5; i++ {
		p.change(1)
	}
	if p.pred() >= p.ctx() {
		t.Fatalf("pred %d >= ctx %d", p.pred(), p.ctx())
	}
	// Thinking cannot be turned on for a model without it.
	p.field = fieldThink
	p.change(1)
	if p.think {
		t.Error("thinking enabled on a model without support")
	}
}

func TestProfileContextStepsIncludeIntermediateSizes(t *testing.T) {
	opts := optionsWith(ctxPresets, 49152, 262144)
	var ks []string
	for _, o := range opts {
		ks = append(ks, formatCtx(o))
	}
	got := strings.Join(ks, " ")
	if !strings.Contains(got, "16K 20K 24K 32K 40K 48K 56K 64K") {
		t.Errorf("steps = %s", got)
	}
	// A model with a 40K maximum offers it as the last step.
	opts = optionsWith(ctxPresets, 16384, 40000)
	if last := opts[len(opts)-1]; last != 40000 {
		t.Errorf("last step = %d, want the model maximum", last)
	}
}
