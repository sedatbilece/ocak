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

var ctrlC = tea.KeyMsg{Type: tea.KeyCtrlC}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestCtrlCQuitsOnlyOnSecondPress(t *testing.T) {
	m := typeText(newTestModel(), "half a message")
	next, cmd := m.Update(ctrlC)
	m = next.(Model)
	if quits(cmd) || m.ta.Value() != "" {
		t.Fatalf("first ctrl+c should clear the input; value=%q quit=%v", m.ta.Value(), quits(cmd))
	}
	next, cmd = m.Update(ctrlC)
	m = next.(Model)
	if quits(cmd) || !strings.Contains(m.hintView(), "press ctrl+c again to quit") {
		t.Fatalf("ctrl+c on an empty input should warn first; hint=%q", m.hintView())
	}
	// Any other key disarms it.
	m = press(m, runes("x"))
	m = press(m, ctrlC) // clears "x"
	if _, cmd = m.Update(ctrlC); quits(cmd) {
		t.Fatal("quit without a second press in a row")
	}
	next, _ = m.Update(ctrlC)
	if _, cmd = next.(Model).Update(ctrlC); !quits(cmd) {
		t.Fatal("second ctrl+c in a row did not quit")
	}
}

func TestCtrlCInPermissionDialogStopsTurn(t *testing.T) {
	m, _, dir := newScriptModel(t, editStep(), fake.Step{Text: "Changed."})
	m = send(t, m, "change it")
	if m.ask == nil {
		t.Fatal("no permission dialog")
	}
	next, cmd := m.Update(ctrlC)
	m = runAll(t, next.(Model), cmd)
	if quits(cmd) || m.ask != nil || m.streaming {
		t.Fatalf("ctrl+c should answer like esc; quit=%v ask=%v streaming=%v", quits(cmd), m.ask, m.streaming)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "hello world\n" {
		t.Errorf("file changed: %q", data)
	}
}

func TestEditShowsDiffInChat(t *testing.T) {
	m, _, _ := newScriptModel(t, editStep(), fake.Step{Text: "Changed."})
	m.cfg.General.Mode = config.ModeBypass // no dialog: the diff must still show
	m = send(t, m, "change it")
	out := ansiRe.ReplaceAllString(m.renderEntries(), "")
	for _, want := range []string{"@@ line 1 @@", "- hello world", "+ hello ocak"} {
		if !strings.Contains(out, want) {
			t.Errorf("chat misses %q:\n%s", want, out)
		}
	}
	// The model gets the result text only, not the diff.
	for _, h := range m.history {
		if strings.Contains(h.Content, "+ hello ocak") {
			t.Error("diff was sent to the model")
		}
	}
}

func TestRenderDiffCutsLongDiffs(t *testing.T) {
	var lines []string
	for i := 0; i < 50; i++ {
		lines = append(lines, "+ line")
	}
	out := ansiRe.ReplaceAllString(renderDiff(strings.Join(lines, "\n"), 80, chatDiffLines), "")
	if n := strings.Count(out, "+ line"); n != chatDiffLines || !strings.Contains(out, "… 30 more lines") {
		t.Errorf("%d lines shown:\n%s", n, out)
	}
}
