package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/tools"
)

// Small models sometimes write tool calls as text instead of using native
// tool calling, and models without tool support can only do that. The
// fallback parser (PLAN.md L6) recognises, in order:
//
//  1. <tool_call>{"name": ..., "arguments": {...}}</tool_call>   (any name)
//  2. a ```json fenced block holding such an object               (known names only)
//  3. a reply that is nothing but such an object                  (known names only)

var (
	tagRe   = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*</tool_call>`)
	fenceRe = regexp.MustCompile("(?s)```(?:json|tool_call)?\\s*\\n(.*?)\\n\\s*```")
)

type textCall struct {
	Name       string          `json:"name"`
	Arguments  json.RawMessage `json:"arguments"`
	Parameters json.RawMessage `json:"parameters"`
}

// ParseToolCalls extracts tool calls written as text. known holds the
// enabled tool names.
func ParseToolCalls(text string, known map[string]bool) []provider.ToolCall {
	var calls []provider.ToolCall
	add := func(raw string, anyName bool) {
		c, ok := decodeCall(raw)
		if !ok || (!anyName && !known[c.Name]) {
			return
		}
		c.ID = fmt.Sprintf("text_%d", len(calls)+1)
		calls = append(calls, c)
	}
	for _, m := range tagRe.FindAllStringSubmatch(text, -1) {
		add(m[1], true)
	}
	if len(calls) > 0 {
		return calls
	}
	// XML-style calls without the <tool_call> wrapper.
	for _, m := range xmlFuncRe.FindAllString(text, -1) {
		add(m, true)
	}
	if len(calls) > 0 {
		return calls
	}
	for _, m := range fenceRe.FindAllStringSubmatch(text, -1) {
		add(m[1], false)
	}
	if len(calls) > 0 {
		return calls
	}
	if s := strings.TrimSpace(text); strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
		add(s, false)
	}
	return calls
}

// Qwen3-Coder / Qwen3.5 write calls in an XML-like format:
//
//	<function=edit>
//	<parameter=path>
//	main.go
//	</parameter>
//	</function>
var (
	xmlFuncRe  = regexp.MustCompile(`(?s)<function=([\w.-]+)>(.*?)</function>`)
	xmlParamRe = regexp.MustCompile(`(?s)<parameter=([\w.-]+)>(.*?)</parameter>`)
)

// decodeXMLCall parses one <function=...> block. Values are strings with one
// leading and trailing newline removed; tools convert numbers and booleans.
func decodeXMLCall(raw string) (provider.ToolCall, bool) {
	m := xmlFuncRe.FindStringSubmatch(raw)
	if m == nil {
		return provider.ToolCall{}, false
	}
	args := map[string]any{}
	for _, p := range xmlParamRe.FindAllStringSubmatch(m[2], -1) {
		v := strings.TrimPrefix(p[2], "\n")
		v = strings.TrimSuffix(v, "\n")
		args[p[1]] = v
	}
	return provider.ToolCall{Name: m[1], Arguments: args}, true
}

func decodeCall(raw string) (provider.ToolCall, bool) {
	if strings.HasPrefix(strings.TrimSpace(raw), "<function=") {
		return decodeXMLCall(raw)
	}
	var tc textCall
	if err := json.Unmarshal([]byte(escapeControlChars(strings.TrimSpace(raw))), &tc); err != nil || tc.Name == "" {
		return provider.ToolCall{}, false
	}
	argsRaw := tc.Arguments
	if len(argsRaw) == 0 {
		argsRaw = tc.Parameters
	}
	args := map[string]any{}
	if len(argsRaw) > 0 {
		if err := json.Unmarshal(argsRaw, &args); err != nil {
			// Arguments given as a JSON string: "{\"path\": \"a.go\"}".
			var s string
			if json.Unmarshal(argsRaw, &s) != nil || json.Unmarshal([]byte(s), &args) != nil {
				return provider.ToolCall{}, false
			}
		}
	}
	return provider.ToolCall{Name: tc.Name, Arguments: args}, true
}

// StripToolMarkup removes <tool_call> blocks from reply text for display,
// including an unfinished block at the end while the reply is streaming.
func StripToolMarkup(text string) string {
	text = tagRe.ReplaceAllString(text, "")
	text = xmlFuncRe.ReplaceAllString(text, "")
	for _, open := range []string{"<tool_call>", "<function="} {
		if i := strings.LastIndex(text, open); i >= 0 {
			text = text[:i]
		}
	}
	// A tag split across stream chunks: "<tool" or "<tool_ca" at the very end.
	if i := strings.LastIndexByte(text, '<'); i >= 0 && strings.HasPrefix("<tool_call>", text[i:]) {
		text = text[:i]
	}
	return text
}

// TextToolPrompt describes the tools for models without native tool calling.
// It is appended to the system prompt.
func TextToolPrompt(ts []tools.Tool) string {
	if len(ts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nTools: to use one, reply with only\n<tool_call>{\"name\": \"read\", \"arguments\": {\"path\": \"main.go\"}}</tool_call>\n")
	b.WriteString("then wait for the result. Available tools:\n")
	for _, t := range ts {
		s := t.Spec()
		props, _ := s.Parameters["properties"].(map[string]any)
		req := map[string]bool{}
		if r, ok := s.Parameters["required"].([]string); ok {
			for _, n := range r {
				req[n] = true
			}
		}
		var params []string
		for n := range props {
			if req[n] {
				params = append(params, n)
			} else {
				params = append(params, n+"?")
			}
		}
		sort.Slice(params, func(i, j int) bool {
			// required parameters first, then alphabetical
			ri, rj := !strings.HasSuffix(params[i], "?"), !strings.HasSuffix(params[j], "?")
			if ri != rj {
				return ri
			}
			return params[i] < params[j]
		})
		fmt.Fprintf(&b, "- %s(%s): %s\n", s.Name, strings.Join(params, ", "), s.Description)
	}
	return strings.TrimRight(b.String(), "\n")
}

// escapeControlChars escapes raw control characters (tab, newline) inside JSON
// strings. Models copy tab-indented code from read output into tool call
// arguments verbatim, which is invalid JSON; Ollama drops such calls.
func escapeControlChars(s string) string {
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
			switch r {
			case '\t':
				b.WriteString(`\t`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			default:
				fmt.Fprintf(&b, `\u%04x`, r)
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
