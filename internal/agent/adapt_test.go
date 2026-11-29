package agent

import (
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
)

func TestAdaptHistoryTurnsUnavailableToolsIntoNotes(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "check the docs"},
		{Role: provider.RoleAssistant, Content: "Looking.", ToolCalls: []provider.ToolCall{
			{ID: "c1", Name: "webfetch", Arguments: map[string]any{"url": "https://example.com"}},
			{ID: "c2", Name: "read", Arguments: map[string]any{"path": "a.go"}}}},
		{Role: provider.RoleTool, ToolCallID: "c1", ToolName: "webfetch", Content: "page text"},
		{Role: provider.RoleTool, ToolCallID: "c2", ToolName: "read", Content: "1\tpackage a"},
	}
	out := AdaptHistory(msgs, map[string]bool{"read": true})
	if len(out) != 4 {
		t.Fatalf("%d messages", len(out))
	}
	a := out[1]
	if len(a.ToolCalls) != 1 || a.ToolCalls[0].Name != "read" ||
		!strings.Contains(a.Content, `[called webfetch {"url":"https://example.com"}; that tool is not available now]`) {
		t.Errorf("assistant = %+v", a)
	}
	if r := out[2]; r.Role != provider.RoleUser || !r.Synthetic || !strings.Contains(r.Content, "page text") {
		t.Errorf("webfetch result = %+v", r)
	}
	if out[3].Role != provider.RoleTool {
		t.Errorf("read result changed: %+v", out[3])
	}
	if len(msgs[1].ToolCalls) != 2 {
		t.Error("input was modified")
	}
}
