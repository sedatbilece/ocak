package tui

import (
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func TestTokensBeforeAndAfterARequest(t *testing.T) {
	m, _, _ := newScriptModel(t, fake.Step{Text: "hello"})
	m = send(t, m, "/tokens")
	out := m.renderEntries()
	for _, want := range []string{"Next request (estimate", "system prompt", "tool definitions", "tool definition: bash", "compaction at"} {
		if !strings.Contains(out, want) {
			t.Errorf("before: missing %q in:\n%s", want, out)
		}
	}

	m = send(t, m, "hi there")
	m = send(t, m, "/tokens")
	out = m.renderEntries()
	if !strings.Contains(out, "Last request") || !strings.Contains(out, "actual 100 (prompt_eval_count)") ||
		!strings.Contains(out, "Largest items") {
		t.Errorf("after:\n%s", out)
	}
}

func TestCompactionEventReplacesHistory(t *testing.T) {
	m, _, _ := newScriptModel(t)
	m.streaming = true
	m.history = []provider.Message{{Role: provider.RoleUser, Content: "a"}, {Role: provider.RoleAssistant, Content: "b"}}
	short := []provider.Message{{Role: provider.RoleUser, Content: agent.SummaryPrefix + "\nsum", Synthetic: true}}
	m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventCompacted, Text: "context compacted: ~9K → ~2K tokens", History: short}})
	if len(m.history) != 1 || !m.history[0].Synthetic {
		t.Fatalf("history = %+v", m.history)
	}
	m.handleStream(streamEventMsg{id: m.streamID, ok: true, ev: agent.Event{Kind: agent.EventWarning, Text: "the prompt was cut"}})
	out := m.renderEntries()
	if !strings.Contains(out, "── context compacted") || !strings.Contains(out, "⚠ the prompt was cut") {
		t.Errorf("render:\n%s", out)
	}
}

func TestLocalTurnUsesContextManager(t *testing.T) {
	m, _, _ := newScriptModel(t, fake.Step{Text: "ok"})
	ag := m.newAgent()
	if ag.Ctx == nil || ag.Ctx.NumCtx != 16384 || ag.Ctx.NumPredict != 2048 {
		t.Fatalf("ctx manager = %+v", ag.Ctx)
	}
	m.cfg.General.Side = "cloud"
	if m.newAgent().Ctx != nil {
		t.Error("cloud side got the local context manager")
	}
}
