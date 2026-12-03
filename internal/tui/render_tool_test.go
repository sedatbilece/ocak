package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/tools"
)

// toolEvents plays a tool's start, live output and result into the model.
func toolEvents(m Model, name, desc string, live []string, res tools.Result) Model {
	call := &provider.ToolCall{Name: name}
	m.streaming = true
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventToolStart, Call: call, Describe: desc}})
	for _, l := range live {
		m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventToolOutput, Text: l}})
	}
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventToolResult, Call: call, Describe: desc, Result: &res}})
	m.streaming = false
	return m
}

// hasLine reports a rendered line that is exactly want (padding aside).
func hasLine(out, want string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) == want {
			return true
		}
	}
	return false
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

func TestBashShowsTailAndExpands(t *testing.T) {
	m := newTestModel()
	m = toolEvents(m, "bash", "bash go test ./...", nil,
		tools.Result{Output: "exit code 0\n" + numbered(10), Summary: "exit 0 · 1s"})
	out := m.renderEntries()
	if !strings.Contains(out, "line 10") || !strings.Contains(out, "line 7") || hasLine(out, "line 6") {
		t.Errorf("collapsed bash should show the last 4 lines:\n%s", out)
	}
	if !strings.Contains(out, "+6 lines (ctrl+o to expand)") || strings.Contains(out, "exit code 0") {
		t.Errorf("collapsed bash hint/header:\n%s", out)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlO})
	if !m.expanded || !hasLine(m.renderEntries(), "line 1") {
		t.Errorf("ctrl+o should show the full output:\n%s", m.renderEntries())
	}
	if !strings.Contains(m.hintView(), "ctrl+o collapse") {
		t.Errorf("hint = %q", m.hintView())
	}
}

func TestLiveOutputWhileRunning(t *testing.T) {
	m := newTestModel()
	m.streaming = true
	call := &provider.ToolCall{Name: "bash"}
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventToolStart, Call: call, Describe: "bash build"}})
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventToolOutput, Text: numbered(8)}})
	out := m.renderEntries()
	if !strings.Contains(out, "line 8") || !strings.Contains(out, "line 4") || hasLine(out, "line 3") {
		t.Errorf("running tool should show the last 5 lines:\n%s", out)
	}
	if !strings.Contains(out, "running… 0s") {
		t.Errorf("no elapsed time:\n%s", out)
	}
}

func TestToolErrorShowsWholeMessage(t *testing.T) {
	m := newTestModel()
	msg := "edit 5 of 5: old text not found in calc.py. Read the file and copy the lines to change exactly, with their indentation, then call multiedit again."
	m = toolEvents(m, "multiedit", "multiedit calc.py (5 edits)", nil,
		tools.Result{Output: "Error: " + msg, IsError: true, Summary: msg[:100] + "…"})
	if out := m.renderEntries(); !strings.Contains(strings.Join(strings.Fields(out), " "), "then call multiedit again.") {
		t.Errorf("error message cut:\n%s", out)
	}
}

func TestDiffExpands(t *testing.T) {
	m := newTestModel()
	var diff strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&diff, "+ added %d\n", i)
	}
	m = toolEvents(m, "write", "write a.txt", nil, tools.Result{Output: "ok", Summary: "+30", Diff: diff.String()})
	if out := m.renderEntries(); strings.Contains(out, "added 29") || !strings.Contains(out, "more lines") {
		t.Errorf("collapsed diff should be cut:\n%s", out)
	}
	m.expanded = true
	if out := m.renderEntries(); !strings.Contains(out, "added 29") {
		t.Errorf("expanded diff should be whole:\n%s", out)
	}
}

func TestThinkingCollapsed(t *testing.T) {
	m := newTestModel()
	m.streaming = true
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventThinkingDelta, Text: "first I read "}})
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventThinkingDelta, Text: "the file"}})
	m, _ = m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventTextDelta, Text: "Done."}})
	m.streaming = false
	out := m.renderEntries()
	if !strings.Contains(out, "thinking · 5 words") || strings.Contains(out, "first I read") || !strings.Contains(out, "Done.") {
		t.Errorf("collapsed thinking:\n%s", out)
	}
	m.expanded = true
	if out := m.renderEntries(); !strings.Contains(out, "first I read the file") {
		t.Errorf("expanded thinking:\n%s", out)
	}
}

func TestWheelScrollsAndHintSaysWhere(t *testing.T) {
	m := newTestModel()
	for i := 0; i < 60; i++ {
		m.addEntry(entryNote, fmt.Sprintf("note %d", i))
	}
	if !m.vp.AtBottom() {
		t.Fatal("not at the bottom")
	}
	next, _ := m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	m = next.(Model)
	if m.vp.AtBottom() || m.linesBelow() != 3 {
		t.Fatalf("wheel did not scroll: below=%d", m.linesBelow())
	}
	if h := m.hintView(); !strings.Contains(h, "3 lines below") {
		t.Errorf("hint = %q", h)
	}
	m.addEntry(entryNote, "a new note") // a forced refresh still goes to the bottom
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlHome})
	if !m.vp.AtTop() {
		t.Error("ctrl+home did not go to the top")
	}
	m.refresh(false) // new content keeps the scroll position
	if m.vp.AtBottom() {
		t.Error("refresh jumped to the bottom while scrolled up")
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlEnd})
	if !m.vp.AtBottom() || strings.Contains(m.hintView(), "lines below") {
		t.Error("ctrl+end did not go to the bottom")
	}
}

func TestTranscriptHasConversation(t *testing.T) {
	m := newTestModel()
	m = toolEvents(m, "bash", "bash echo hi", nil, tools.Result{Output: "exit code 0\nhi", Summary: "exit 0"})
	if tr := m.Transcript(); !strings.Contains(tr, "bash echo hi") || !strings.Contains(tr, "hi") {
		t.Errorf("transcript:\n%s", tr)
	}
}
