package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

const todoList = "[x] read config\n[>] add field\n[ ] write tests"

// withTodo puts a todo call and its result into the first turn of msgs.
func withTodo(msgs []provider.Message) []provider.Message {
	out := append([]provider.Message(nil), msgs[:2]...)
	out = append(out,
		provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "t", Name: "todo", Arguments: map[string]any{"list": todoList}}}},
		provider.Message{Role: provider.RoleTool, ToolName: "todo", Content: todoList + "\n(1/3 done)\nNext: add field"},
	)
	return append(out, msgs[2:]...)
}

func TestTodoListSurvivesSummary(t *testing.T) {
	prov := &fake.Script{Steps: []fake.Step{{Text: "The user asked about files."}, {Text: "Second summary."}}}
	c := &ContextManager{Provider: prov, NumCtx: 16384, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8,
		Todos: func() string { return todoList }}
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: withTodo(convo(10, 3000))})
	if rep == nil || rep.SummarizedMsgs == 0 {
		t.Fatalf("report = %+v", rep)
	}
	sum := out.Messages[1].Content
	if !strings.HasPrefix(sum, SummaryPrefix+"\nThe user asked") || !strings.HasSuffix(sum, todoHeader+"\n"+todoList) {
		t.Fatalf("summary = %q", sum)
	}

	// The next compaction does not summarize the list again and keeps one copy.
	msgs := append(out.Messages, convo(6, 3000)[1:]...)
	out, _ = c.Prepare(context.Background(), provider.ChatRequest{Messages: msgs})
	sum = out.Messages[1].Content
	if strings.Count(sum, todoHeader) != 1 || !strings.HasSuffix(sum, todoList) {
		t.Errorf("second summary = %q", sum)
	}
	if strings.Contains(prov.Requests[1].Messages[1].Content, "[>] add field") {
		t.Error("the list was sent to the summarizer")
	}
}

func TestTodoListAttachedWhenSummaryFails(t *testing.T) {
	prov := &fake.Script{Steps: []fake.Step{{Text: " "}}}
	c := &ContextManager{Provider: prov, NumCtx: 16384, NumPredict: 1024, CompactAt: 0.5, KeepResults: 8,
		Todos: func() string { return todoList }}
	out, rep := c.Prepare(context.Background(), provider.ChatRequest{Messages: withTodo(convo(10, 3000))})
	if rep == nil || rep.SummaryErr == nil {
		t.Fatalf("report = %+v", rep)
	}
	if m := out.Messages[1]; !isSummary(m) || !strings.Contains(m.Content, todoList) {
		t.Errorf("message 1 = %+v", m)
	}
}

func TestNewestTodoResultIsNotShrunk(t *testing.T) {
	msgs := withTodo(convo(6, 3000))
	out, n := shrinkToolOutputs(msgs, 1)
	if n != 5 { // 6 reads; the newest one stays, the todo result is skipped
		t.Errorf("shrunk %d", n)
	}
	if out[3].Content != msgs[3].Content {
		t.Errorf("todo result shrunk: %q", out[3].Content)
	}
	// Kept in full, so nothing needs attaching.
	if got := attachTodos(out, todoList); len(got) != len(out) {
		t.Error("list attached although the todo result is still there")
	}
}
