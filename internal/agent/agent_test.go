package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
	"github.com/sedatbilece/ocak/internal/tools"
)

func call(name string, args map[string]any) provider.ToolCall {
	return provider.ToolCall{Name: name, Arguments: args}
}

type setup struct {
	ag   *Agent
	prov *fake.Script
	dir  string
}

func newSetup(t *testing.T, steps ...fake.Step) *setup {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello world\n"), 0o644)
	prov := &fake.Script{Steps: steps}
	return &setup{
		dir:  dir,
		prov: prov,
		ag: &Agent{
			Provider: prov,
			Tools:    tools.Select([]string{"read", "write", "edit", "bash", "grep", "glob"}, false),
			Known:    tools.All(),
			Env:      tools.NewEnv(dir, 2000),
			Perm:     permission.New(config.Default().Permissions),
		},
	}
}

// runTurn runs one turn, answering permission questions with answers in order.
func runTurn(t *testing.T, s *setup, answers ...Answer) []Event {
	t.Helper()
	req := provider.ChatRequest{Model: "script", Messages: []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"}, {Role: provider.RoleUser, Content: "go"},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var evs []Event
	for ev := range s.ag.Run(ctx, req) {
		evs = append(evs, ev)
		if ev.Kind == EventPermission {
			if len(answers) == 0 {
				t.Fatalf("unexpected permission question: %s", ev.Permission.Describe)
			}
			ev.Permission.Reply <- answers[0]
			answers = answers[1:]
		}
	}
	if ctx.Err() != nil {
		t.Fatal("turn timed out")
	}
	return evs
}

func messages(evs []Event) []provider.Message {
	var out []provider.Message
	for _, ev := range evs {
		if ev.Kind == EventMessage {
			out = append(out, *ev.Message)
		}
	}
	return out
}

func count(evs []Event, k EventKind) int {
	n := 0
	for _, ev := range evs {
		if ev.Kind == k {
			n++
		}
	}
	return n
}

func TestReadThenAnswer(t *testing.T) {
	s := newSetup(t,
		fake.Step{Calls: []provider.ToolCall{call("read", map[string]any{"path": "a.txt"})}},
		fake.Step{Text: "The file says hello world."},
	)
	evs := runTurn(t, s)
	msgs := messages(evs)
	if len(msgs) != 3 {
		t.Fatalf("messages = %+v", msgs)
	}
	if len(msgs[0].ToolCalls) != 1 || msgs[1].Role != provider.RoleTool || msgs[1].ToolName != "read" ||
		!strings.Contains(msgs[1].Content, "1\thello world") || msgs[2].Content != "The file says hello world." {
		t.Fatalf("messages = %+v", msgs)
	}
	if msgs[1].ToolCallID != msgs[0].ToolCalls[0].ID {
		t.Error("tool result not linked to its call")
	}
	// The second request carries the tool result and the tool specs.
	r := s.prov.Requests[1]
	if len(r.Tools) != 6 || r.Messages[len(r.Messages)-1].Role != provider.RoleTool {
		t.Errorf("second request: %d tools, last message %+v", len(r.Tools), r.Messages[len(r.Messages)-1])
	}
	if count(evs, EventPermission) != 0 {
		t.Error("read asked for permission")
	}
}

func TestEditAsksAndApplies(t *testing.T) {
	edit := call("edit", map[string]any{"path": "a.txt", "old": "world", "new": "ocak"})
	s := newSetup(t, fake.Step{Calls: []provider.ToolCall{edit}}, fake.Step{Text: "Done."})
	evs := runTurn(t, s, AnswerYes)
	var ask *PermissionRequest
	for _, ev := range evs {
		if ev.Kind == EventPermission {
			ask = ev.Permission
		}
	}
	if ask == nil || !strings.Contains(ask.Preview, "- hello world") || !strings.Contains(ask.Preview, "+ hello ocak") {
		t.Fatalf("permission request = %+v", ask)
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, "a.txt"))
	if string(data) != "hello ocak\n" {
		t.Errorf("file = %q", data)
	}
}

func TestDenyAlwaysAndStop(t *testing.T) {
	edit := func(n string) provider.ToolCall {
		return call("edit", map[string]any{"path": "a.txt", "old": "hello", "new": n})
	}
	// No: the model gets an error result and the turn continues.
	s := newSetup(t, fake.Step{Calls: []provider.ToolCall{edit("x")}}, fake.Step{Text: "OK, I won't."})
	msgs := messages(runTurn(t, s, AnswerNo))
	if !strings.Contains(msgs[1].Content, "the user denied") || msgs[2].Content != "OK, I won't." {
		t.Fatalf("deny: %+v", msgs)
	}

	// Always: the second edit runs without asking.
	s = newSetup(t,
		fake.Step{Calls: []provider.ToolCall{edit("hi")}},
		fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "a.txt", "old": "hi", "new": "hey"})}},
	)
	evs := runTurn(t, s, AnswerAlways)
	if count(evs, EventPermission) != 1 {
		t.Errorf("asked %d times", count(evs, EventPermission))
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, "a.txt"))
	if string(data) != "hey world\n" {
		t.Errorf("file = %q", data)
	}

	// Stop: both calls get a result, then the turn ends without another request.
	s = newSetup(t, fake.Step{Calls: []provider.ToolCall{edit("x"), call("read", map[string]any{"path": "a.txt"})}})
	msgs = messages(runTurn(t, s, AnswerStop))
	if len(msgs) != 3 || !strings.Contains(msgs[2].Content, "not run") || s.prov.Calls() != 1 {
		t.Fatalf("stop: %d requests, messages %+v", s.prov.Calls(), msgs)
	}
}

func TestPlanModeRefusesWrites(t *testing.T) {
	s := newSetup(t,
		fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "a.txt", "old": "a", "new": "b"})}},
		fake.Step{Text: "Here is the plan."},
	)
	s.ag.Tools = tools.Select([]string{"read", "write", "edit", "bash", "grep", "glob"}, true)
	s.ag.PlanMode = true
	msgs := messages(runTurn(t, s))
	if !strings.Contains(msgs[1].Content, "not available in plan mode") {
		t.Fatalf("plan: %+v", msgs[1])
	}
	if n := len(s.prov.Requests[0].Tools); n != 3 {
		t.Errorf("plan mode offered %d tools", n)
	}
}

func TestRepeatedCallStops(t *testing.T) {
	r := call("read", map[string]any{"path": "a.txt"})
	s := newSetup(t,
		fake.Step{Calls: []provider.ToolCall{r}},
		fake.Step{Calls: []provider.ToolCall{r}},
		fake.Step{Calls: []provider.ToolCall{r}},
		fake.Step{Text: "never reached"},
	)
	evs := runTurn(t, s)
	if s.prov.Calls() != 3 || count(evs, EventNote) != 1 {
		t.Fatalf("requests=%d notes=%d", s.prov.Calls(), count(evs, EventNote))
	}
	// The stopped call's line comes before the note explaining the stop.
	last := -1
	for i, e := range evs {
		if e.Kind == EventToolResult {
			last = i
		}
	}
	if last < 0 || last+1 >= len(evs) || evs[last+1].Kind != EventNote {
		t.Fatalf("the note does not follow the last tool result")
	}
}

func TestStepLimit(t *testing.T) {
	var steps []fake.Step
	for i := 0; i < 10; i++ {
		steps = append(steps, fake.Step{Calls: []provider.ToolCall{call("glob", map[string]any{"pattern": strings.Repeat("*", i+1)})}})
	}
	s := newSetup(t, steps...)
	s.ag.MaxSteps = 4
	evs := runTurn(t, s)
	if s.prov.Calls() != 4 || count(evs, EventNote) != 1 {
		t.Fatalf("requests=%d notes=%d", s.prov.Calls(), count(evs, EventNote))
	}
}

func TestUnknownToolAndBashDeny(t *testing.T) {
	s := newSetup(t,
		fake.Step{Calls: []provider.ToolCall{call("teleport", map[string]any{"to": "x"})}},
		fake.Step{Calls: []provider.ToolCall{call("bash", map[string]any{"command": "rm -rf /"})}},
	)
	s.ag.Perm = permission.New(config.Permissions{Bash: config.PermAsk, BashDeny: []string{"rm -rf /"}})
	msgs := messages(runTurn(t, s))
	if !strings.Contains(msgs[1].Content, `unknown tool "teleport"`) || !strings.Contains(msgs[3].Content, "blocked pattern") {
		t.Fatalf("messages: %q / %q", msgs[1].Content, msgs[3].Content)
	}
}

func TestTextToolMode(t *testing.T) {
	s := newSetup(t,
		fake.Step{Text: "Let me look.\n<tool_call>{\"name\": \"read\", \"arguments\": {\"path\": \"a.txt\"}}</tool_call>"},
		fake.Step{Text: "It says hello world."},
	)
	s.ag.TextTools = true
	msgs := messages(runTurn(t, s))
	if len(msgs) != 3 || msgs[1].Role != provider.RoleUser || !strings.HasPrefix(msgs[1].Content, "[read result]\n1\thello world") {
		t.Fatalf("messages = %+v", msgs)
	}
	if s.prov.Requests[0].Tools != nil {
		t.Error("tools sent natively in text mode")
	}
}

func TestParseToolCalls(t *testing.T) {
	known := map[string]bool{"read": true, "edit": true}
	cases := []struct {
		text string
		want []string // name:path
	}{
		{`<tool_call>{"name":"read","arguments":{"path":"a.go"}}</tool_call>`, []string{"read:a.go"}},
		{"<tool_call>\n{\"name\": \"read\", \"arguments\": \"{\\\"path\\\": \\\"b.go\\\"}\"}\n</tool_call>", []string{"read:b.go"}},
		{"```json\n{\"name\": \"edit\", \"parameters\": {\"path\": \"c.go\"}}\n```", []string{"edit:c.go"}},
		{`{"name": "read", "arguments": {"path": "d.go"}}`, []string{"read:d.go"}},
		// A raw tab copied from read output (invalid JSON, seen from qwen3 8B).
		{"<tool_call>{\"name\": \"edit\", \"arguments\": {\"path\":\"m.go\", \"old\":\"\treturn 1\", \"new\":\"\treturn 2\"}}</tool_call>", []string{"edit:m.go"}},
		{"```json\n{\"name\": \"other\", \"arguments\": {}}\n```", nil},          // unknown name in a code block
		{"Use `read` to see the file: {\"name\": \"read\"} is an example.", nil}, // prose, not a call
		{`<tool_call>{"name":"read","arguments":{"path":"a"}}</tool_call><tool_call>{"name":"edit","arguments":{"path":"b"}}</tool_call>`, []string{"read:a", "edit:b"}},
	}
	for _, c := range cases {
		got := ParseToolCalls(c.text, known)
		var names []string
		for _, g := range got {
			names = append(names, g.Name+":"+argPath(g.Arguments))
			if g.ID == "" {
				t.Errorf("%q: call without ID", c.text)
			}
		}
		if strings.Join(names, ",") != strings.Join(c.want, ",") {
			t.Errorf("%q: got %v, want %v", c.text, names, c.want)
		}
	}
}

func argPath(args map[string]any) string {
	p, _ := args["path"].(string)
	return p
}

func TestTextToolPrompt(t *testing.T) {
	p := TextToolPrompt(tools.Select([]string{"read", "edit"}, false))
	if !strings.Contains(p, "<tool_call>") || !strings.Contains(p, "- read(path, limit?, offset?)") ||
		!strings.Contains(p, "- edit(new, old, path, all?)") {
		t.Errorf("prompt:\n%s", p)
	}
}

func TestCancelMidTurn(t *testing.T) {
	s := newSetup(t, fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "a.txt", "old": "hello", "new": "x"})}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := s.ag.Run(ctx, provider.ChatRequest{Messages: []provider.Message{{Role: provider.RoleUser, Content: "go"}}})
	for ev := range ch {
		if ev.Kind == EventPermission {
			cancel() // the user pressed Esc with the dialog open
		}
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, "a.txt"))
	if string(data) != "hello world\n" {
		t.Errorf("file changed after cancel: %q", data)
	}
}

func TestEmptyReplyIsRetried(t *testing.T) {
	s := newSetup(t,
		fake.Step{Text: ""}, // Ollama dropped an unparsable tool call
		fake.Step{Calls: []provider.ToolCall{call("read", map[string]any{"path": "a.txt"})}},
		fake.Step{Text: "done reading"},
	)
	evs := runTurn(t, s)
	if s.prov.Calls() != 3 || count(evs, EventNote) != 1 {
		t.Fatalf("requests=%d notes=%d", s.prov.Calls(), count(evs, EventNote))
	}
	second := s.prov.Requests[1].Messages
	if last := second[len(second)-1]; last.Role != provider.RoleUser || !strings.Contains(last.Content, `\t`) {
		t.Errorf("nudge = %+v", last)
	}

	// Without tools an empty reply just ends the turn.
	s = newSetup(t, fake.Step{Text: ""})
	s.ag.Tools = nil
	runTurn(t, s)
	if s.prov.Calls() != 1 {
		t.Errorf("retried without tools: %d requests", s.prov.Calls())
	}
}
