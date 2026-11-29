package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func newScriptModel(t *testing.T, steps ...fake.Step) (Model, *fake.Script, string) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello world\n"), 0o644)
	s := &fake.Script{Steps: steps}
	cfg := config.Default()
	cfg.Local.ToolMode = config.ToolModeNative // these tests check native tool messages
	m := New(Options{Config: cfg, Provider: s, Version: "test", Workdir: dir})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	return next.(Model), s, dir
}

func send(t *testing.T, m Model, text string) Model {
	t.Helper()
	m = typeText(m, text)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return runAll(t, next.(Model), cmd)
}

func answer(t *testing.T, m Model, k tea.KeyMsg) Model {
	t.Helper()
	next, cmd := m.Update(k)
	return runAll(t, next.(Model), cmd)
}

func editStep() fake.Step {
	return fake.Step{Calls: []provider.ToolCall{{Name: "edit", Arguments: map[string]any{
		"path": "a.txt", "old": "world", "new": "ocak"}}}}
}

func TestToolCallShowsDialogAndRuns(t *testing.T) {
	m, _, dir := newScriptModel(t,
		fake.Step{Calls: []provider.ToolCall{{Name: "read", Arguments: map[string]any{"path": "a.txt"}}}},
		editStep(),
		fake.Step{Text: "Changed world to ocak."},
	)
	m = send(t, m, "change it")
	if m.ask == nil || m.ask.Tool != "edit" {
		t.Fatalf("no permission dialog; ask=%+v", m.ask)
	}
	v := m.View()
	if !strings.Contains(v, "Allow edit?") || !strings.Contains(v, "+ hello ocak") {
		t.Errorf("dialog not rendered:\n%s", v)
	}
	m = press(m, runes("x")) // other keys do nothing
	if m.ask == nil || m.ta.Value() != "" {
		t.Fatal("dialog leaked keys")
	}
	m = answer(t, m, runes("y"))
	if m.ask != nil || m.streaming {
		t.Fatalf("ask=%v streaming=%v", m.ask, m.streaming)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(data) != "hello ocak\n" {
		t.Errorf("file = %q", data)
	}
	out := m.renderEntries()
	for _, want := range []string{"⏺ read a.txt", "⎿ lines 1-1 of 1", "⏺ edit a.txt", "⎿ +1 -1", "Changed world to ocak."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// user, assistant(read), tool, assistant(edit), tool, assistant(text)
	if len(m.history) != 6 {
		t.Errorf("history has %d messages", len(m.history))
	}
}

func TestEscInDialogStopsTurn(t *testing.T) {
	m, s, dir := newScriptModel(t, editStep(), fake.Step{Text: "never"})
	m = send(t, m, "change it")
	m = answer(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.streaming || s.Calls() != 1 {
		t.Fatalf("streaming=%v requests=%d", m.streaming, s.Calls())
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(data) != "hello world\n" {
		t.Errorf("file changed: %q", data)
	}
	last := m.history[len(m.history)-1]
	if last.Role != provider.RoleTool || !strings.Contains(last.Content, "denied") {
		t.Errorf("last message = %+v", last)
	}
}

func TestCtrlCStopWithOpenDialogClosesToolCalls(t *testing.T) {
	m, _, _ := newScriptModel(t, editStep())
	m = send(t, m, "change it")
	m.stopStream("stopped") // what Esc/Ctrl+C do while a dialog is open
	if m.ask != nil || m.streaming {
		t.Fatal("still waiting")
	}
	// Every tool call has a result, so the next request is valid.
	last := m.history[len(m.history)-1]
	if last.Role != provider.RoleTool || !strings.Contains(last.Content, "cancelled") {
		t.Errorf("history = %+v", m.history)
	}
}

func TestAlwaysSkipsLaterDialogs(t *testing.T) {
	m, _, _ := newScriptModel(t, editStep(),
		fake.Step{Calls: []provider.ToolCall{{Name: "edit", Arguments: map[string]any{"path": "a.txt", "old": "ocak", "new": "ocak!"}}}},
		fake.Step{Text: "ok"})
	m = send(t, m, "go")
	m = answer(t, m, runes("a"))
	if m.ask != nil || m.streaming {
		t.Fatalf("second edit asked again (ask=%v)", m.ask)
	}
	if !strings.Contains(m.renderEntries(), "edit allowed for the rest of this session") {
		t.Error("no note about always")
	}
}

func TestPlanModeTurnOffersReadOnlyTools(t *testing.T) {
	m, s, _ := newScriptModel(t, fake.Step{Text: "plan"})
	m = press(m, tea.KeyMsg{Type: tea.KeyTab}) // build -> plan
	m = send(t, m, "plan it")
	if n := len(s.Requests[0].Tools); n != 6 { // read, ls, symbols, grep, glob, todo
		t.Errorf("plan mode sent %d tools", n)
	}
	if !strings.Contains(s.Requests[0].Messages[0].Content, "PLAN mode") {
		t.Error("plan prompt not used")
	}
}

func TestTextToolModeFromProfile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello world\n"), 0o644)
	s := &fake.Script{Steps: []fake.Step{
		{Text: `<tool_call>{"name": "read", "arguments": {"path": "a.txt"}}</tool_call>`},
		{Text: "It says hello world."},
	}}
	cfg := config.Default()
	cfg.Local.Model = "script"
	cfg.Models["script"] = config.ModelProfile{ToolMode: config.ToolModeText} // global stays auto
	m := New(Options{Config: cfg, Provider: s, Version: "test", Workdir: dir})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = send(t, next.(Model), "what is in a.txt?")

	first := s.Requests[0]
	if first.Tools != nil {
		t.Error("tools sent natively in text mode")
	}
	if sys := first.Messages[0].Content; !strings.Contains(sys, "<tool_call>") || !strings.Contains(sys, "- read(") {
		t.Errorf("tool list missing from system prompt:\n%s", sys)
	}
	if len(m.history) != 4 || m.history[2].Role != provider.RoleUser || !strings.HasPrefix(m.history[2].Content, "[read result]") {
		t.Fatalf("history = %+v", m.history)
	}
	// The tool call markup is not shown as reply text.
	if out := m.renderEntries(); !strings.Contains(out, "⏺ read a.txt") || !strings.Contains(out, "It says hello world.") ||
		strings.Contains(out, "tool_call") {
		t.Errorf("render:\n%s", out)
	}
	// History keeps the markup: the model sees its own calls in its format.
	if !strings.Contains(m.history[1].Content, "<tool_call>") {
		t.Errorf("assistant history = %q", m.history[1].Content)
	}
}
