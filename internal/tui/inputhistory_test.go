package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/tools"
)

var (
	keyUp   = tea.KeyMsg{Type: tea.KeyUp}
	keyDown = tea.KeyMsg{Type: tea.KeyDown}
)

func TestInputHistoryRecall(t *testing.T) {
	m := newTestModel()
	m = chatOnce(t, m, "first")
	m = chatOnce(t, m, "/tokens")
	m = chatOnce(t, m, "second")
	m = chatOnce(t, m, "second") // a repeat is stored once

	m = typeText(m, "draft")
	for i, want := range []string{"second", "/tokens", "first", "first"} {
		m = press(m, keyUp)
		if got := m.ta.Value(); got != want {
			t.Fatalf("up #%d = %q, want %q", i+1, got, want)
		}
	}
	for i, want := range []string{"/tokens", "second", "draft"} {
		m = press(m, keyDown)
		if got := m.ta.Value(); got != want {
			t.Fatalf("down #%d = %q, want %q", i+1, got, want)
		}
	}
	m = press(m, keyDown) // past the draft: nothing changes
	if m.ta.Value() != "draft" {
		t.Fatalf("down past the draft = %q", m.ta.Value())
	}
}

func TestInputHistoryRecalledCommandKeepsMenuClosed(t *testing.T) {
	m := chatOnce(t, newTestModel(), "/tokens")
	m = press(m, keyUp)
	if m.ta.Value() != "/tokens" || len(m.slashMenu()) != 0 {
		t.Fatalf("value=%q menu=%d", m.ta.Value(), len(m.slashMenu()))
	}
	m = press(m, keyDown)
	if m.ta.Value() != "" {
		t.Fatalf("down should restore the empty draft, got %q", m.ta.Value())
	}
}

func TestInputHistoryMultilineMovesCursorFirst(t *testing.T) {
	m := chatOnce(t, newTestModel(), "old")
	m.ta.SetValue("line one\nline two") // cursor on the second line
	m = press(m, keyUp)
	if m.ta.Value() != "line one\nline two" || m.ta.Line() != 0 {
		t.Fatalf("up on the last line should move the cursor: value=%q line=%d", m.ta.Value(), m.ta.Line())
	}
	m = press(m, keyUp)
	if m.ta.Value() != "old" {
		t.Fatalf("up on the first line should recall, got %q", m.ta.Value())
	}
}

func TestInputHistorySkipsKeyArguments(t *testing.T) {
	m := newTestModel()
	m.inputs.add("hello")
	m = typeText(m, "/key sk-or-secret")
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	for _, s := range m.inputs.items {
		if strings.Contains(s, "secret") {
			t.Fatalf("history holds %q", s)
		}
	}
}

func TestTodoShownOnceInChat(t *testing.T) {
	m := newTestModel()
	m = toolEvents(m, "todo", "todo (0/2 done)", nil, tools.Result{Output: "x", Summary: "[ ] alpha\n[ ] beta"})
	m = toolEvents(m, "todo", "todo (1/2 done)", nil, tools.Result{Output: "x", Summary: "[x] alpha\n[>] beta"})
	out := m.renderEntries()
	if strings.Contains(out, "[ ] alpha") || !strings.Contains(out, "[x] alpha") {
		t.Errorf("only the newest list should be shown:\n%s", out)
	}
	if !strings.Contains(out, "todo (0/2 done)") {
		t.Errorf("the earlier call keeps its line:\n%s", out)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlO})
	if !strings.Contains(m.renderEntries(), "[ ] alpha") {
		t.Errorf("ctrl+o should show earlier lists too:\n%s", m.renderEntries())
	}
}
