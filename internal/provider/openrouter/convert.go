package openrouter

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// toWireMessages converts the provider-neutral history to OpenAI chat
// messages. The OpenAI format is strict where Ollama is not:
//
//   - every tool call needs an id, unique in the request, and every tool
//     message must name the id it answers. Ollama numbers calls from call_1
//     in each reply, so ids repeat across turns; they are renumbered here;
//   - an assistant message with tool calls must be followed by one tool
//     message per call. Missing answers (a cancelled turn) get an error
//     result; tool messages that answer nothing become a user note.
//
// Thinking is never re-sent.
func toWireMessages(msgs []provider.Message) []wireMessage {
	out := make([]wireMessage, 0, len(msgs))
	next := 0
	// open holds the calls of the last assistant message not yet answered,
	// in order: original id -> new id.
	type pending struct{ orig, id, name string }
	var open []pending

	closeOpen := func() {
		for _, p := range open {
			out = append(out, wireMessage{Role: "tool", ToolCallID: p.id, Content: str("Error: no result (the call was not run).")})
		}
		open = nil
	}

	for _, m := range msgs {
		switch m.Role {
		case provider.RoleTool:
			idx := -1
			for i, p := range open {
				if m.ToolCallID != "" && p.orig == m.ToolCallID {
					idx = i
					break
				}
			}
			if idx < 0 && len(open) > 0 {
				idx = 0 // no usable id: answer the oldest open call
			}
			if idx < 0 {
				name := m.ToolName
				if name == "" {
					name = "tool"
				}
				out = append(out, wireMessage{Role: "user", Content: str(fmt.Sprintf("[%s result]\n%s", name, m.Content))})
				continue
			}
			out = append(out, wireMessage{Role: "tool", ToolCallID: open[idx].id, Content: str(m.Content)})
			open = append(open[:idx], open[idx+1:]...)
		case provider.RoleAssistant:
			closeOpen()
			w := wireMessage{Role: "assistant"}
			if m.Content != "" || len(m.ToolCalls) == 0 {
				w.Content = str(m.Content)
			}
			for _, tc := range m.ToolCalls {
				next++
				id := fmt.Sprintf("call_%d", next)
				args := tc.Arguments
				if args == nil {
					args = map[string]any{}
				}
				data, _ := json.Marshal(args)
				w.ToolCalls = append(w.ToolCalls, wireToolCall{ID: id, Type: "function",
					Function: wireFunction{Name: tc.Name, Arguments: string(data)}})
				open = append(open, pending{orig: tc.ID, id: id, name: tc.Name})
			}
			out = append(out, w)
		default:
			closeOpen()
			out = append(out, wireMessage{Role: string(m.Role), Content: str(m.Content)})
		}
	}
	closeOpen()
	return out
}

func str(s string) *string { return &s }

// parseArguments decodes streamed tool arguments. Models sometimes put raw
// tabs or newlines inside JSON strings; those are escaped and parsing is
// retried. An empty string means no arguments.
func parseArguments(s string) map[string]any {
	s = strings.TrimSpace(s)
	if s == "" {
		return map[string]any{}
	}
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) == nil {
		return m
	}
	if json.Unmarshal([]byte(escapeControls(s)), &m) == nil {
		return m
	}
	return map[string]any{}
}

func escapeControls(s string) string {
	var b strings.Builder
	inString, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			escaped = false
		case inString && r == '\\':
			escaped = true
		case r == '"':
			inString = !inString
		case inString && r < 0x20:
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// needsCacheControl reports models whose providers cache only at explicit
// breakpoints (PLAN.md C4). OpenAI, DeepSeek and others cache prompt
// prefixes on their own.
func needsCacheControl(model string) bool {
	return strings.HasPrefix(model, "anthropic/") || strings.HasPrefix(model, "google/gemini")
}

// addCacheBreakpoints marks two prompt-cache breakpoints: the system prompt
// (with the tool definitions before it, it never changes in a session) and
// the last user or tool message, so each step of an agent turn reads the
// whole conversation so far from the cache.
func addCacheBreakpoints(msgs []wireMessage) {
	mark := func(i int) {
		s, ok := msgs[i].Content.(*string)
		if !ok || s == nil || *s == "" {
			return
		}
		msgs[i].Content = []contentPart{{Type: "text", Text: *s, CacheControl: &cacheControl{Type: "ephemeral"}}}
	}
	if len(msgs) > 0 && msgs[0].Role == "system" {
		mark(0)
	}
	for i := len(msgs) - 1; i > 0; i-- {
		if msgs[i].Role == "user" || msgs[i].Role == "tool" {
			mark(i)
			break
		}
	}
}
