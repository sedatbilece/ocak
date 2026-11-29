package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func TestFormatTokens(t *testing.T) {
	cases := map[int]string{0: "0", 512: "512", 1000: "1K", 7234: "7.2K", 16384: "16.4K", 2_000_000: "2M"}
	for in, want := range cases {
		if got := formatTokens(in); got != want {
			t.Errorf("formatTokens(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestContextBarAndText(t *testing.T) {
	if got := contextBar(5, 10, 10); got != "█████░░░░░" {
		t.Errorf("bar = %q", got)
	}
	if got := contextBar(50, 10, 4); got != "████" {
		t.Errorf("overfull bar = %q", got)
	}
	if got := contextBar(3, 0, 4); got != "░░░░" {
		t.Errorf("unknown max bar = %q", got)
	}
	if got := contextText(7200, 16000); got != "7.2K/16K 45%" {
		t.Errorf("text = %q", got)
	}
	if got := contextText(7200, 0); got != "7.2K/?" {
		t.Errorf("unknown text = %q", got)
	}
}

func TestRenderStatusFitsWidth(t *testing.T) {
	s := statusInfo{
		Side: config.SideLocal, Mode: config.ModeBuild, Model: "huihui_ai/qwen3-abliterated:8b",
		State: provider.StateReady, ContextUsed: 7200, ContextMax: 16384, TokPerSec: 38,
	}
	for _, w := range []int{40, 80, 160} {
		if got := lipgloss.Width(renderStatus(s, w)); got > w {
			t.Errorf("width %d: rendered %d cells", w, got)
		}
	}
}

func TestParseCommand(t *testing.T) {
	c, ok := parseCommand("  /Side cloud ")
	if !ok || c.Name != "side" || len(c.Args) != 1 || c.Args[0] != "cloud" {
		t.Fatalf("got %+v %v", c, ok)
	}
	for _, s := range []string{"hello", "//not a command", "/", ""} {
		if _, ok := parseCommand(s); ok {
			t.Errorf("%q parsed as command", s)
		}
	}
}

// drive runs a tea.Cmd and feeds resulting messages back into the model
// until the stream finishes or the deadline passes.
func drive(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 && time.Now().Before(deadline) {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case streamEventMsg:
			next, nc := m.Update(msg)
			m = next.(Model)
			queue = append(queue, nc)
		default:
			// blink and spinner ticks are irrelevant here
		}
	}
	return m
}

func newTestModel() Model {
	m := New(Options{Config: config.Default(), Provider: &fake.Provider{ContextLength: 16384}, Version: "test"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return next.(Model)
}

func typeText(m Model, s string) Model {
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return next.(Model)
}

func TestSubmitStreamsFakeReply(t *testing.T) {
	m := typeText(newTestModel(), "merhaba")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if !m.streaming {
		t.Fatal("not streaming after enter")
	}
	m = drive(t, m, cmd)
	if m.streaming {
		t.Fatal("still streaming after stream drained")
	}
	if len(m.history) != 2 || m.history[1].Role != provider.RoleAssistant {
		t.Fatalf("history = %+v", m.history)
	}
	if !strings.Contains(m.history[1].Content, "merhaba") {
		t.Errorf("assistant reply = %q", m.history[1].Content)
	}
	if m.ctxUsed == 0 {
		t.Error("context usage not updated")
	}
}

func TestEscStopsStream(t *testing.T) {
	m := newTestModel()
	m.prov = &fake.Provider{Delay: 200 * time.Millisecond, ContextLength: 16384}
	m = typeText(m, "hi")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	// Receive the first streamed word, then stop.
	next, _ = m.Update(waitEvent(m.streamID, m.stream)())
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.streaming {
		t.Fatal("still streaming after esc")
	}
	if len(m.history) != 2 || m.history[1].Role != provider.RoleAssistant || m.history[1].Content == "" {
		t.Fatalf("partial reply not kept in history: %+v", m.history)
	}
}

func TestEscBeforeAnyTextStoresNoEmptyReply(t *testing.T) {
	m := newTestModel()
	m.prov = &fake.Provider{Delay: 200 * time.Millisecond, ContextLength: 16384}
	m = typeText(m, "hi")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = press(next.(Model), tea.KeyMsg{Type: tea.KeyEsc})
	if m.streaming || len(m.history) != 1 {
		t.Fatalf("streaming=%v history=%+v", m.streaming, m.history)
	}
}

// chatOnce sends one message and drains the fake reply.
func chatOnce(t *testing.T, m Model, text string) Model {
	t.Helper()
	m = typeText(m, text)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return drive(t, next.(Model), cmd)
}

func press(m Model, k tea.KeyMsg) Model {
	next, _ := m.Update(k)
	return next.(Model)
}

func runes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func TestSwitchToCloudWithoutHistoryNeedsNoConfirm(t *testing.T) {
	m := press(newTestModel(), tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.confirm != nil {
		t.Fatal("dialog opened with empty history")
	}
	if m.cfg.General.Side != config.SideCloud {
		t.Fatalf("side = %q", m.cfg.General.Side)
	}
}

func TestSwitchToCloudAsksAndSendsHistory(t *testing.T) {
	m := chatOnce(t, newTestModel(), "secret local stuff")
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.confirm == nil {
		t.Fatal("no confirmation dialog")
	}
	if m.cfg.General.Side != config.SideLocal {
		t.Fatal("switched before confirmation")
	}
	if !strings.Contains(m.View(), "Switch to CLOUD?") {
		t.Error("dialog not rendered")
	}
	// Other keys are swallowed while the dialog is open.
	m = press(m, runes("x"))
	if m.confirm == nil || m.ta.Value() != "" {
		t.Fatal("dialog leaked keys to the input")
	}
	m = press(m, runes("s"))
	if m.confirm != nil || m.cfg.General.Side != config.SideCloud {
		t.Fatalf("after s: confirm=%v side=%q", m.confirm, m.cfg.General.Side)
	}
	if len(m.history) != 2 {
		t.Errorf("history should be kept, got %d messages", len(m.history))
	}
}

func TestSwitchToCloudNewConversationSendsNothing(t *testing.T) {
	m := chatOnce(t, newTestModel(), "secret local stuff")
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	m = press(m, runes("n"))
	if m.cfg.General.Side != config.SideCloud {
		t.Fatalf("side = %q", m.cfg.General.Side)
	}
	if len(m.history) != 0 {
		t.Errorf("history must be empty, got %d messages", len(m.history))
	}
}

func TestSwitchToCloudCancel(t *testing.T) {
	m := chatOnce(t, newTestModel(), "hi")
	m = typeText(m, "/side cloud")
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.confirm == nil {
		t.Fatal("/side cloud did not ask")
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.confirm != nil || m.cfg.General.Side != config.SideLocal || len(m.history) != 2 {
		t.Fatalf("cancel changed state: confirm=%v side=%q history=%d", m.confirm, m.cfg.General.Side, len(m.history))
	}
}

func TestSwitchToLocalNeverAsks(t *testing.T) {
	m := newTestModel()
	m.cfg.General.Side = config.SideCloud
	m = chatOnce(t, m, "hi")
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.confirm != nil || m.cfg.General.Side != config.SideLocal {
		t.Fatalf("confirm=%v side=%q", m.confirm, m.cfg.General.Side)
	}
}

func TestSlashCommands(t *testing.T) {
	m := typeText(newTestModel(), "/side cloud")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.cfg.General.Side != config.SideCloud {
		t.Errorf("side = %q", m.cfg.General.Side)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(Model)
	if m.cfg.General.Mode != config.ModePlan {
		t.Errorf("tab: mode = %q, want plan", m.cfg.General.Mode)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = next.(Model)
	if m.cfg.General.Side != config.SideLocal {
		t.Errorf("shift+tab: side = %q, want local", m.cfg.General.Side)
	}
	m = typeText(m, "/clear")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if len(m.history) != 0 {
		t.Error("history not cleared")
	}
}

func TestFormatCtx(t *testing.T) {
	cases := map[int]string{16384: "16K", 40960: "40K", 512: "512", 16000: "16K", 12000: "12K"}
	for in, want := range cases {
		if got := formatCtx(in); got != want {
			t.Errorf("formatCtx(%d) = %q, want %q", in, got, want)
		}
	}
}
