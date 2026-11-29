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
	if n := strings.Count(m.renderEntries(), "bypass mode: tools run without asking"); n != 1 {
		t.Errorf("bypass warning shown %d times", n)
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
