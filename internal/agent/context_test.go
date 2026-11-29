package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

// convo builds a system prompt plus n turns; each turn is a user message,
// an assistant tool call (read of file<i>.go), a tool result of resultChars
// characters and an assistant answer.
func convo(n, resultChars int) []provider.Message {
	msgs := []provider.Message{{Role: provider.RoleSystem, Content: "system prompt"}}
	for i := 0; i < n; i++ {
		path := "file" + string(rune('a'+i%26)) + ".go"
		msgs = append(msgs,
			provider.Message{Role: provider.RoleUser, Content: "question " + string(rune('A'+i%26))},
			provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "c", Name: "read", Arguments: map[string]any{"path": path}}}},
			provider.Message{Role: provider.RoleTool, ToolName: "read", Content: "1\tline one\n" + strings.Repeat("x", resultChars)},
			provider.Message{Role: provider.RoleAssistant, Content: "answer " + string(rune('A'+i%26))},
		)
	}
	return msgs
}

func TestEstimateBreakdown(t *testing.T) {
	c := &ContextManager{NumCtx: 16384, NumPredict: 2048}
	req := provider.ChatRequest{
		Tools: []provider.ToolSpec{{Name: "read", Description: "Read a file"}},
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: strings.Repeat("s", 1000)},
			{Role: provider.RoleUser, Content: SummaryPrefix + "\nearlier", Synthetic: true},
			{Role: provider.RoleUser, Content: strings.Repeat("u", 100)},
			{Role: provider.RoleAssistant, Content: "ok", Thinking: strings.Repeat("t", 100000)},
			{Role: provider.RoleTool, Content: strings.Repeat("r", 500)},
			{Role: provider.RoleUser, Content: "[read result]\nabc", Synthetic: true},
		},
	}
	b := c.Estimate(req)
	if b.System != 354 || b.User != 39 || b.Tools == 0 || b.Summary == 0 {
		t.Errorf("breakdown = %+v", b)
	}
	if b.Assistant > 10 {
		t.Errorf("thinking was counted: assistant = %d", b.Assistant)
	}
	if b.ToolResults != 179+9 {
		t.Errorf("tool results = %d", b.ToolResults)
	}
	if b.Total != b.System+b.Tools+b.Summary+b.User+b.Assistant+b.ToolResults {
		t.Error("total does not add up")
	}
	if b.Threshold != 12288 || b.Budget != 16384-2048-512 {
		t.Errorf("threshold=%d budget=%d", b.Threshold, b.Budget)
	}
}

func TestPrepareUnderThresholdDoesNothing(t *testing.T) {
	c := &ContextManager{NumCtx: 16384, NumPredict: 2048}
	req := provider.ChatRequest{Messages: convo(3, 100)}
	if _, rep := c.Prepare(context.Background(), req); rep != nil {
		t.Fatalf("compacted a small conversation: %v", rep)
	}
}

func TestShrinkOldToolOutputsFirst(t *testing.T) {
	// 6 turns × ~3K-char results ≈ 6K tokens: over a 4K threshold. Shrinking
	// all but 3 results is enough, so no summary is needed (no provider set).
	c := &ContextManager{NumCtx: 8192, NumPredict: 1024, CompactAt: 0.5}
	req := provider.ChatRequest{Messages: convo(6, 3000)}
	out, rep := c.Prepare(context.Background(), req)
	if rep == nil || rep.ShrunkOutputs != 3 || rep.SummarizedMsgs != 0 || rep.DroppedMsgs != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if len(out.Messages) != len(req.Messages) {
		t.Fatal("messages were removed")
	}
	if !strings.Contains(out.Messages[3].Content, removedNote) || strings.Contains(out.Messages[23].Content, removedNote) {
		t.Error("wrong outputs shortened")
	}
	if !strings.HasPrefix(out.Messages[3].Content, "1\tline one") {
		t.Errorf("first line not kept: %q", out.Messages[3].Content)
	}
	if rep.After >= rep.Before || rep.After > c.Threshold() {
		t.Errorf("before=%d after=%d threshold=%d", rep.Before, rep.After, c.Threshold())
	}
	// The original request is not modified.
	if strings.Contains(req.Messages[3].Content, removedNote) {
		t.Error("input slice was modified")
	}
}

func TestSummarizeOldTurns(t *testing.T) {
	prov := &fake.Script{Steps: []fake.Step{{Text: "The user asked questions A to H about several files."}}}
	c := &ContextManager{Provider: prov, NumCtx: 16384, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8}
	msgs := convo(10, 3000)
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Model: "m", NumCtx: 8192, Messages: msgs})
	if rep == nil || rep.SummarizedMsgs != 6*4 {
		t.Fatalf("report = %+v", rep)
	}
	// system, summary, then the last 4 turns untouched.
	if len(out.Messages) != 2+4*4 {
		t.Fatalf("%d messages", len(out.Messages))
	}
	sum := out.Messages[1]
	if !sum.Synthetic || !strings.HasPrefix(sum.Content, SummaryPrefix+"\nThe user asked") ||
		!strings.Contains(sum.Content, "Files involved: filea.go, fileb.go") {
		t.Errorf("summary = %+v", sum)
	}
	if out.Messages[2].Content != "question G" {
		t.Errorf("first kept turn = %q", out.Messages[2].Content)
	}
	// The summarizer got a transcript, not the raw messages, with no tools.
	sreq := prov.Requests[0]
	if len(sreq.Tools) != 0 || !strings.Contains(sreq.Messages[1].Content, "User: question A") ||
		!strings.Contains(sreq.Messages[1].Content, `called read {"path":"filea.go"}`) || sreq.MaxTokens != summaryMaxTokens {
		t.Errorf("summary request = %+v", sreq)
	}
	if strings.Contains(sreq.Messages[1].Content, "question G") {
		t.Error("kept turns were sent to the summarizer")
	}
}

func TestSummaryChainsAndTurnsIgnoreSynthetic(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "s"},
		{Role: provider.RoleUser, Content: SummaryPrefix + "\nolder stuff", Synthetic: true},
		{Role: provider.RoleUser, Content: "real question"},
		{Role: provider.RoleUser, Content: "[read result]\nx", Synthetic: true},
		{Role: provider.RoleUser, Content: emptyReplyNudge, Synthetic: true},
		{Role: provider.RoleUser, Content: "second question"},
	}
	if got := turnStarts(msgs); len(got) != 2 || got[0] != 2 || got[1] != 5 {
		t.Errorf("turn starts = %v", got)
	}
	tr := renderTranscript(msgs[1:], 10000)
	if !strings.Contains(tr, "Earlier summary:\nolder stuff") || strings.Contains(tr, "Your last reply") {
		t.Errorf("transcript:\n%s", tr)
	}
}

func TestSummaryFailureDropsOldTurns(t *testing.T) {
	prov := &fake.Script{Steps: []fake.Step{{Text: "   "}}} // empty summary
	c := &ContextManager{Provider: prov, NumCtx: 16384, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8}
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: convo(10, 3000)})
	if rep == nil || rep.SummaryErr == nil || rep.DroppedMsgs != 24 || len(out.Messages) != 1+16 {
		t.Fatalf("report = %+v, %d messages", rep, len(out.Messages))
	}
	if !strings.Contains(rep.String(), "summary failed") {
		t.Errorf("report text = %s", rep)
	}
}

func TestObserveCalibratesAndDetectsTruncation(t *testing.T) {
	c := &ContextManager{NumCtx: 8192, NumPredict: 1024}
	req := provider.ChatRequest{Messages: []provider.Message{{Role: provider.RoleSystem, Content: strings.Repeat("a", 10000)}}}
	est := c.Estimate(req).Total // ~3000 at 0.30
	if c.Observe(req, 2500) {
		t.Fatal("reported truncation")
	}
	if f := c.getFactor(); f >= initialFactor || f < 0.25 {
		t.Errorf("factor after observing fewer tokens = %v", f)
	}
	if last := c.Last(); last.Actual != 2500 || last.Total != est {
		t.Errorf("last = %+v", last)
	}
	// Within 15%: no change.
	f := c.getFactor()
	c.Observe(req, int(float64(c.Estimate(req).Total)*1.05))
	if c.getFactor() != f {
		t.Error("factor changed on a small difference")
	}

	// A prompt estimated far above num_ctx that came back at num_ctx was cut.
	big := provider.ChatRequest{Messages: []provider.Message{{Role: provider.RoleSystem, Content: strings.Repeat("a", 60000)}}}
	f = c.getFactor()
	if !c.Observe(big, 8192) {
		t.Error("truncation not detected")
	}
	if c.getFactor() != f {
		t.Error("calibrated on a truncated prompt")
	}
}

func TestAgentCompactsBeforeRequest(t *testing.T) {
	s := newSetup(t,
		fake.Step{Text: "summary of the early turns"}, // the summarizer call
		fake.Step{Text: "final answer"},
	)
	s.ag.Ctx = &ContextManager{Provider: s.prov, NumCtx: 8192, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8}
	msgs := append(convo(10, 1500), provider.Message{Role: provider.RoleUser, Content: "go"})
	var evs []Event
	for ev := range s.ag.Run(context.Background(), provider.ChatRequest{Messages: msgs}) {
		evs = append(evs, ev)
	}
	var comp *Event
	for i := range evs {
		if evs[i].Kind == EventCompacted {
			comp = &evs[i]
		}
	}
	if comp == nil || !strings.Contains(comp.Text, "messages summarized") {
		t.Fatalf("no compaction event: %+v", evs)
	}
	if comp.History[0].Role == provider.RoleSystem || !strings.HasPrefix(comp.History[0].Content, SummaryPrefix) {
		t.Errorf("history should start with the summary: %+v", comp.History[0])
	}
	// The model request after compaction carries the short history.
	sent := s.prov.Requests[1]
	if len(sent.Messages) != 2+4*4-3 || sent.Messages[len(sent.Messages)-1].Content != "go" {
		t.Errorf("sent %d messages", len(sent.Messages))
	}
}
