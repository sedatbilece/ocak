package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
)

func TestProfilePanelToolMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	config.Save(path, cfg)
	m, _ := newLocalModel(t, cfg, path)

	m = pickModel(t, m, 0)
	if m.profile == nil || m.profile.toolMode() != config.ToolModeAuto {
		t.Fatalf("panel = %+v", m.profile)
	}
	if !strings.Contains(m.View(), "Tool calls") {
		t.Error("tool mode row not rendered")
	}
	for i := 0; i < 3; i++ {
		m = press(m, keyOf(tea.KeyDown))
	}
	m = press(m, keyOf(tea.KeyRight)) // auto -> native
	m = press(m, keyOf(tea.KeyRight)) // native -> text
	m = press(m, keyOf(tea.KeyEnter))

	saved, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Models["big:8b"]; got.ToolMode != config.ToolModeText || got.NumCtx != 0 {
		t.Fatalf("saved profile = %+v", got)
	}
	if !m.useTextTools() {
		t.Error("text mode not used after saving")
	}
}
