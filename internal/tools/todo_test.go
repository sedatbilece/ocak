package tools

import (
	"strings"
	"testing"
)

func TestParseTodos(t *testing.T) {
	got := ParseTodos("[x] read config\n- [>] add field\n\n1. [ ] write tests\n* plain step\n[X] upper\n[] empty box")
	want := []TodoItem{
		{"read config", TodoDone}, {"add field", TodoActive}, {"write tests", TodoPending},
		{"plain step", TodoPending}, {"upper", TodoDone}, {"empty box", TodoPending},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// Small models sometimes double-escape newlines.
	if n := len(ParseTodos(`[ ] a\n[ ] b`)); n != 2 {
		t.Errorf("escaped newlines: %d items", n)
	}
}

func TestTodoToolKeepsListInEnv(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, "todo", map[string]any{"list": "[x] one\n[>] two\n[ ] three"})
	if r.IsError || !strings.Contains(r.Output, "(1/3 done)") || !strings.Contains(r.Output, "Next: two") {
		t.Fatalf("result = %+v", r)
	}
	if env.TodoText() != "[x] one\n[>] two\n[ ] three" || r.Summary != env.TodoText() {
		t.Errorf("env list = %q, summary = %q", env.TodoText(), r.Summary)
	}
	if d := All()["todo"].Describe(map[string]any{"list": "[x] one\n[ ] two"}); d != "todo (1/2 done)" {
		t.Errorf("describe = %q", d)
	}

	r = run(t, env, "todo", map[string]any{"list": "[x] one\n[x] two"})
	if !strings.Contains(r.Output, "All steps are done.") {
		t.Errorf("all done: %q", r.Output)
	}
	run(t, env, "todo", map[string]any{"list": ""})
	if env.TodoText() != "" {
		t.Errorf("not cleared: %q", env.TodoText())
	}

	r = run(t, env, "todo", map[string]any{"list": strings.Repeat("[ ] step\n", maxTodos+1)})
	if !r.IsError || env.TodoText() != "" {
		t.Errorf("too long: %+v", r)
	}
}

func TestTodoIsReadOnly(t *testing.T) {
	if got := Select([]string{"read", "todo", "edit"}, true); len(got) != 2 || got[1].Name() != "todo" {
		t.Errorf("plan mode tools = %v", got)
	}
}
