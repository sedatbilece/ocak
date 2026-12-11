package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
)

func labels(rows []suggestion) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Label
	}
	return out
}

func TestSlashSuggestions(t *testing.T) {
	if got := slashSuggestions("/"); len(got) != len(commandSpecs) {
		t.Errorf("/ lists %d rows, want all %d", len(got), len(commandSpecs))
	}
	if got := labels(slashSuggestions("/mo")); strings.Join(got, ",") != "model,mode" {
		t.Errorf("/mo = %v", got)
	}
	if got := labels(slashSuggestions("/set")); got[0] != "set" {
		t.Errorf("/set = %v, exact name must come first", got)
	}
	if got := labels(slashSuggestions("/exi")); len(got) != 1 || got[0] != "quit" {
		t.Errorf("alias /exi = %v", got)
	}
	if got := labels(slashSuggestions("/mode b")); strings.Join(got, ",") != "build,bypass" {
		t.Errorf("/mode b = %v", got)
	}
	if got := slashSuggestions("/get local.num"); len(got) == 0 || got[0].Label != "local.num_ctx" || !got[0].Run {
		t.Errorf("/get local.num = %+v", got)
	}
	if got := slashSuggestions("/set local.num"); len(got) == 0 || got[0].Run || !strings.HasSuffix(got[0].Insert, " ") {
		t.Errorf("/set key should complete and wait for a value: %+v", got)
	}
	for _, in := range []string{"hello", "//x", "/set local.num_ctx 24", "/model qwen", "/zzz", "/clear\nx"} {
		if got := slashSuggestions(in); len(got) != 0 {
			t.Errorf("%q: unexpected menu %v", in, labels(got))
		}
	}
}

func TestSlashMenuOpensAndRuns(t *testing.T) {
	m := typeText(newTestModel(), "/")
	view := m.View()
	if !strings.Contains(view, "→ preferences") || !strings.Contains(view, "(1/") {
		t.Fatalf("menu not shown:\n%s", view)
	}
	if h := lipgloss.Height(view); h > m.height {
		t.Errorf("view is %d lines, window %d", h, m.height)
	}
	m = typeText(m, "cl")
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.ta.Value() != "" || !strings.Contains(m.entries[len(m.entries)-1].text, "conversation cleared") {
		t.Fatalf("enter did not run /clear: input %q, entries %+v", m.ta.Value(), m.entries)
	}
}

func TestSlashMenuArrowsTabAndEsc(t *testing.T) {
	m := typeText(newTestModel(), "/si")
	mode := m.cfg.General.Mode
	m = press(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.ta.Value() != "/side " || m.cfg.General.Mode != mode {
		t.Fatalf("tab should complete, got input %q mode %s", m.ta.Value(), m.cfg.General.Mode)
	}
	if got := labels(m.slashMenu()); strings.Join(got, ",") != "local,cloud" {
		t.Fatalf("side choices = %v", got)
	}

	m = typeText(newTestModel(), "/mode ")
	m = press(m, tea.KeyMsg{Type: tea.KeyDown}) // build → plan
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.cfg.General.Mode != config.ModePlan {
		t.Fatalf("mode = %s, want plan", m.cfg.General.Mode)
	}

	m = typeText(newTestModel(), "/")
	m = press(m, tea.KeyMsg{Type: tea.KeyUp}) // wraps to the last row
	if rows := m.slashMenu(); rows[m.slashSel].Label != "quit" {
		t.Errorf("up from the top selects %q", rows[m.slashSel].Label)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if len(m.slashMenu()) != 0 {
		t.Fatal("esc did not close the menu")
	}
	m = typeText(m, "h")
	if got := labels(m.slashMenu()); len(got) == 0 || got[0] != "help" {
		t.Fatalf("menu did not reopen after typing: %v", got)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	h := helpText()
	for _, s := range commandSpecs {
		if !strings.Contains(h, s.synopsis()) {
			t.Errorf("/help misses %s", s.synopsis())
		}
	}
	m := typeText(newTestModel(), "/help set")
	m.slashDismissed = m.ta.Value()
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.entries[len(m.entries)-1].text; !strings.Contains(got, "/set <key> <value>") {
		t.Errorf("/help set = %q", got)
	}
}

// Every name and alias in the menu must be a command runCommand knows.
func TestCommandSpecsAreHandled(t *testing.T) {
	for _, s := range commandSpecs {
		for _, name := range append([]string{s.Name}, s.Aliases...) {
			m := newTestModel()
			next, _ := m.runCommand(command{Name: name})
			for _, e := range next.entries {
				if strings.Contains(e.text, "unknown command") {
					t.Errorf("/%s is in the menu but not handled", name)
				}
			}
		}
	}
}
