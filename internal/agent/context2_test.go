package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func TestBigTurnsAreSummarizedNotDropped(t *testing.T) {
	// Each turn's answer is ~3K characters: the last 4 turns do not fit next
	// to a summary, so fewer turns are kept and the rest is summarized.
	prov := &fake.Script{Steps: []fake.Step{{Text: "summary"}}}
	c := &ContextManager{Provider: prov, NumCtx: 4096, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8}
	msgs := convo(6, 100)
	for i := range msgs {
		if msgs[i].Role == provider.RoleAssistant && msgs[i].Content != "" {
			msgs[i].Content = strings.Repeat("long answer ", 250)
		}
	}
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: msgs})
	if rep == nil || rep.SummarizedMsgs == 0 || rep.DroppedMsgs != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.After > c.Budget() {
		t.Errorf("after=%d budget=%d", rep.After, c.Budget())
	}
	if out.Messages[0].Role != provider.RoleSystem || !isSummary(out.Messages[1]) {
		t.Error("system prompt or summary missing")
	}
	if out.Messages[len(out.Messages)-4].Content != "question F" {
		t.Errorf("current turn lost: %q", out.Messages[len(out.Messages)-4].Content)
	}
}

func TestEarlierSummaryIsMergedAndKeptOnFailure(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "s"},
		{Role: provider.RoleUser, Content: SummaryPrefix + "\nThe user is Deniz; codename FALCON.", Synthetic: true},
	}
	msgs = append(msgs, convo(8, 2500)[1:]...)

	// Success: the earlier summary goes into the transcript to be merged.
	prov := &fake.Script{Steps: []fake.Step{{Text: "merged"}}}
	c := &ContextManager{Provider: prov, NumCtx: 8192, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8}
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: msgs})
	if rep == nil || rep.SummarizedMsgs == 0 || !strings.Contains(prov.Requests[0].Messages[1].Content, "Earlier summary:\nThe user is Deniz") {
		t.Fatalf("report = %+v", rep)
	}
	if !strings.Contains(prov.Requests[0].Messages[0].Content, "carry over every fact") {
		t.Error("summary prompt does not ask to keep earlier facts")
	}
	if n := countSummaries(out.Messages); n != 1 {
		t.Errorf("%d summaries after merging", n)
	}

	// Failure: the old turns go, but the earlier summary stays.
	prov = &fake.Script{Steps: []fake.Step{{Text: ""}}}
	c = &ContextManager{Provider: prov, NumCtx: 8192, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8}
	out, rep = c.Prepare(context.Background(), provider.ChatRequest{Messages: msgs})
	if rep == nil || rep.SummaryErr == nil || !strings.Contains(out.Messages[1].Content, "Deniz") {
		t.Fatalf("report = %+v; second message %q", rep, out.Messages[1].Content)
	}
}

func countSummaries(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		if isSummary(m) {
			n++
		}
	}
	return n
}

func TestOneHugeMessageIsShortened(t *testing.T) {
	// A single turn whose user message alone is over the budget.
	c := &ContextManager{NumCtx: 4096, NumPredict: 1024, CompactAt: 0.75}
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "s"},
		{Role: provider.RoleUser, Content: "BEGIN " + strings.Repeat("data ", 3000) + " END"},
	}
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: msgs})
	if rep == nil || rep.TrimmedMsgs == 0 || rep.After > c.Budget() {
		t.Fatalf("report = %+v", rep)
	}
	u := out.Messages[1].Content
	if !strings.HasPrefix(u, "BEGIN") || !strings.HasSuffix(u, "END") || !strings.Contains(u, "characters cut to fit the context") {
		t.Errorf("shortened message: %.80q … %.40q", u, u[len(u)-40:])
	}
	if strings.Contains(msgs[1].Content, "cut to fit") {
		t.Error("input was modified")
	}
}

func TestNothingToDoReportsNothing(t *testing.T) {
	// Over the threshold but no tool outputs, one turn, under the budget.
	c := &ContextManager{NumCtx: 4096, NumPredict: 512, CompactAt: 0.3}
	msgs := []provider.Message{{Role: provider.RoleSystem, Content: "s"}, {Role: provider.RoleUser, Content: strings.Repeat("a", 5000)}}
	if _, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: msgs}); rep != nil {
		t.Errorf("empty report: %v", rep)
	}
}

func TestEstimateAnchorsOnLastActual(t *testing.T) {
	c := &ContextManager{NumCtx: 16384, NumPredict: 1024}
	first := provider.ChatRequest{Messages: []provider.Message{
		{Role: provider.RoleSystem, Content: strings.Repeat("s", 4000)},
		{Role: provider.RoleUser, Content: "read it"},
	}}
	c.Observe(first, 2000) // code tokenizes heavily: far more than estimated
	next := first
	next.Messages = append(append([]provider.Message(nil), first.Messages...),
		provider.Message{Role: provider.RoleAssistant, Content: "ok"})
	b := c.Estimate(next)
	if !b.Anchored || b.Total < 2000 || b.Total > 2020 {
		t.Errorf("anchored total = %d (anchored %v)", b.Total, b.Anchored)
	}
	// A different history is estimated from characters again.
	other := provider.ChatRequest{Messages: []provider.Message{{Role: provider.RoleSystem, Content: "x"}}}
	if c.Estimate(other).Anchored {
		t.Error("anchored on an unrelated request")
	}
	// Underestimation is corrected at once: the factor jumped up.
	if f := c.getFactor(); f < 0.45 {
		t.Errorf("factor after a large underestimate = %.2f", f)
	}
}
