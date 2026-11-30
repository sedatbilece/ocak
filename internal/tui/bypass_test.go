package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func TestTabCyclesThroughBypass(t *testing.T) {
	m := newTestModel()
	want := []config.Mode{config.ModePlan, config.ModeBypass, config.ModeBuild}
	for _, mode := range want {
		m = press(m, tea.KeyMsg{Type: tea.KeyTab})
		if m.cfg.General.Mode != mode {
			t.Fatalf("mode = %s, want %s", m.cfg.General.Mode, mode)
		}
	}
	// A second and third round through bypass adds no more notes.
	for i := 0; i < 6; i++ {
		m = press(m, tea.KeyMsg{Type: tea.KeyTab})
	}
	if n := strings.Count(m.renderEntries(), "bypass mode: tools run without asking"); n != 1 {
		t.Errorf("bypass warning shown %d times", n)
	}
	if h := m.hintView(); !strings.Contains(h, "tab mode (build)") {
		t.Errorf("hint does not show the mode: %q", h)
	}
}

// TestStatusKeepsModeWhenNarrow: on the cloud side the cost block made the
// line too wide and the mode was dropped with it (seen at ~90 columns).
func TestStatusKeepsModeWhenNarrow(t *testing.T) {
	s := statusInfo{Side: config.SideCloud, Model: "openai/gpt-6-luna", State: "ready", Mode: config.ModePlan,
		ContextUsed: 1600, ContextMax: 1_050_000, Requests: 3, LastCost: 0.0012, SessionCost: 0.0043, Budget: 2,
		CreditKnown: true, Credit: 18.62, TokPerSec: 80, CacheFrac: -1}
	for _, w := range []int{70, 90, 120, 200} {
		out := ansiRe.ReplaceAllString(renderStatus(s, w), "")
		if !strings.Contains(out, " plan ") {
			t.Errorf("width %d: mode missing in %q", w, out)
		}
	}
	s.Mode = config.ModeBypass
	if out := ansiRe.ReplaceAllString(renderStatus(s, 70), ""); !strings.Contains(out, "BYPASS") {
		t.Errorf("BYPASS missing in %q", out)
	}
	if out := ansiRe.ReplaceAllString(renderStatus(s, 200), ""); !strings.Contains(out, "credit $18.62") {
		t.Errorf("wide line lost the cost block: %q", out)
	}
}

func TestBypassTurnHasNoDialog(t *testing.T) {
	m, _, dir := newScriptModel(t, editStep(), fake.Step{Text: "Changed."})
	m = send(t, m, "/mode bypass")
	if m.cfg.General.Mode != config.ModeBypass {
		t.Fatalf("mode = %s", m.cfg.General.Mode)
	}
	if !strings.Contains(renderStatus(m.statusInfo(), 140), "BYPASS") {
		t.Error("status bar does not show BYPASS")
	}
	m = send(t, m, "change it")
	if m.ask != nil || m.streaming {
		t.Fatalf("ask=%v streaming=%v", m.ask, m.streaming)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(data) != "hello ocak\n" {
		t.Errorf("file = %q", data)
	}
	m = send(t, m, "/mode nonsense")
	if !strings.Contains(m.renderEntries(), "usage: /mode build|plan|bypass") {
		t.Error("bad /mode not explained")
	}
}

func TestBypassAsStartupDefault(t *testing.T) {
	m, path := newSettingsModel(t)
	m = send(t, m, "/set general.mode bypass")
	if c := loadCfg(t, path); c.General.Mode != config.ModeBypass {
		t.Errorf("saved mode = %s", c.General.Mode)
	}
	if m.cfg.General.Mode != config.ModeBuild {
		t.Error("the default changed the running mode")
	}
}
