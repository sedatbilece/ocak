package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
)

func TestEveryThemeHasAPalette(t *testing.T) {
	for _, n := range config.Themes {
		if _, ok := themes[n]; !ok {
			t.Errorf("theme %q has no palette", n)
		}
	}
	if len(themes) != len(config.Themes) {
		t.Errorf("%d palettes, %d theme names", len(themes), len(config.Themes))
	}
}

func TestPreferencesPreviewDiscardAndSave(t *testing.T) {
	m, path := newSettingsModel(t)
	defer applyUI(config.Default().UI)
	m = send(t, m, "/preferences")
	if m.settings == nil || config.Tabs[m.settings.tab] != "Appearance" {
		t.Fatal("/preferences did not open on Appearance")
	}
	if v := m.View(); !strings.Contains(v, "Theme") || !strings.Contains(v, "CLOUD") {
		t.Errorf("appearance tab without theme row or sample:\n%s", v)
	}

	// The theme previews at once and goes back when discarded.
	m = press(m, keyOf(tea.KeyRight))
	if m.settings.draft.UI.Theme != "ember" || colAccent != themes["ember"].accent {
		t.Fatalf("theme %q, accent %v: no preview", m.settings.draft.UI.Theme, colAccent)
	}
	m = pressAll(m, keyOf(tea.KeyEsc), keyOf(tea.KeyEsc))
	if m.settings != nil || colAccent != themes["ocak"].accent {
		t.Fatalf("discard did not restore the palette (accent %v)", colAccent)
	}

	// Theme, input height and an accent override, saved.
	m = send(t, m, "/prefs")
	m = pressAll(m, keyOf(tea.KeyRight), keyOf(tea.KeyRight))                                        // ocean
	m = pressAll(m, keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeyRight)) // input height 3 -> 4
	for m.settings.current().field.Key != "ui.colors.accent" {
		m = press(m, keyOf(tea.KeyDown))
	}
	m = pressAll(m, keyOf(tea.KeyEnter), runes("#123456"), keyOf(tea.KeyEnter))
	if colAccent.Dark != "#123456" {
		t.Fatalf("accent override not previewed: %v", colAccent)
	}
	next, cmd := m.Update(keyOf(tea.KeyCtrlS))
	m = runAll(t, next.(Model), cmd)
	saved := loadCfg(t, path)
	if saved.UI.Theme != "ocean" || saved.UI.InputLines != 4 || saved.UI.Colors.Accent != "#123456" {
		t.Fatalf("saved ui = %+v", saved.UI)
	}
	if m.inputLines() != 4 || m.ta.Height() != 4 || colLocal != themes["ocean"].local {
		t.Errorf("not applied: input %d/%d", m.inputLines(), m.ta.Height())
	}

	// Delete clears an override back to the theme's color.
	m = send(t, m, "/preferences")
	for m.settings.current().field.Key != "ui.colors.accent" {
		m = press(m, keyOf(tea.KeyDown))
	}
	m = press(m, keyOf(tea.KeyDelete))
	if m.settings.draft.UI.Colors.Accent != "" || colAccent != themes["ocean"].accent {
		t.Errorf("delete did not clear the override: %q", m.settings.draft.UI.Colors.Accent)
	}
}

func TestPreferencesRejectsBadColors(t *testing.T) {
	m, _ := newSettingsModel(t)
	defer applyUI(config.Default().UI)
	m = send(t, m, "/set ui.colors.ok green")
	if !strings.Contains(m.entries[len(m.entries)-1].text, "#RRGGBB") {
		t.Errorf("bad color accepted: %s", m.entries[len(m.entries)-1].text)
	}
	m = send(t, m, "/set ui.background #ffeedd")
	if m.cfg.UI.Background != "#ffeedd" || paintBg == nil {
		t.Errorf("background %q painted %v", m.cfg.UI.Background, paintBg)
	}
	m = send(t, m, "/set ui.background nope")
	if m.cfg.UI.Background != "#ffeedd" {
		t.Errorf("bad background accepted: %q", m.cfg.UI.Background)
	}
}

func TestPaintLinesFillsWidthAndSurvivesResets(t *testing.T) {
	on := "\x1b[48;2;1;2;3m"
	out := paintLines("ab\x1b[0mc\n", 6, on)
	lines := strings.Split(out, "\n")
	if lines[0] != on+"ab\x1b[0m"+on+"c   \x1b[0m" {
		t.Errorf("line 0 = %q", lines[0])
	}
	if lines[1] != on+"      \x1b[0m" {
		t.Errorf("empty line = %q", lines[1])
	}
}

func TestScrollRowsKeepsCursorVisible(t *testing.T) {
	var lines []string
	lines = append(lines, "title", "")
	for i := 0; i < 20; i++ {
		lines = append(lines, string(rune('a'+i)))
	}
	out := scrollRows(lines, 2, 2+15, 10)
	if len(out) != 10 || !strings.Contains(strings.Join(out, "\n"), "p") {
		t.Errorf("rows = %q", out)
	}
	if !strings.Contains(out[2], "more") || !strings.Contains(out[9], "more") {
		t.Errorf("no scroll markers: %q", out)
	}
}
