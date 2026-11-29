package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// The todo tool lets the model keep its own step list for multi-step work
// (ARAC-ADAYLARI.md A). The list lives in Env, not only in the history, so the
// context manager can carry it over compaction verbatim.

// TodoStatus is the state of one step.
type TodoStatus int

const (
	TodoPending TodoStatus = iota
	TodoActive
	TodoDone
)

// TodoItem is one step of the list.
type TodoItem struct {
	Text   string
	Status TodoStatus
}

// maxTodos keeps a runaway list from eating the context.
const maxTodos = 30

// todoLineRe matches "[ ] step", "- [x] step", "1. [>] step" and similar.
var todoLineRe = regexp.MustCompile(`^(?:[-*+]\s*|\d+[.)]\s*)?\[([ xX>~*\-]?)\]\s*(.*)$`)

// ParseTodos reads a list in the tool's format. Lines without a box are
// pending steps; blank lines and a leading bullet or number are ignored.
func ParseTodos(s string) []TodoItem {
	var out []TodoItem
	for _, line := range strings.Split(strings.ReplaceAll(s, `\n`, "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		it := TodoItem{Text: line}
		if m := todoLineRe.FindStringSubmatch(line); m != nil {
			it.Text = strings.TrimSpace(m[2])
			switch m[1] {
			case "x", "X":
				it.Status = TodoDone
			case ">", "~", "*", "-":
				it.Status = TodoActive
			}
		} else {
			it.Text = strings.TrimSpace(strings.TrimLeft(line, "-*+ "))
		}
		if it.Text != "" {
			out = append(out, it)
		}
	}
	return out
}

// RenderTodos writes the list in the format the model sends.
func RenderTodos(items []TodoItem) string {
	var b strings.Builder
	for _, it := range items {
		mark := " "
		switch it.Status {
		case TodoActive:
			mark = ">"
		case TodoDone:
			mark = "x"
		}
		fmt.Fprintf(&b, "[%s] %s\n", mark, it.Text)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func todoCounts(items []TodoItem) (done int) {
	for _, it := range items {
		if it.Status == TodoDone {
			done++
		}
	}
	return done
}

// Todos returns a copy of the current list.
func (e *Env) Todos() []TodoItem {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]TodoItem(nil), e.todos...)
}

// SetTodos replaces the list (nil clears it).
func (e *Env) SetTodos(items []TodoItem) {
	e.mu.Lock()
	e.todos = append([]TodoItem(nil), items...)
	e.mu.Unlock()
}

// TodoText returns the current list rendered, or "" when there is none.
func (e *Env) TodoText() string {
	return RenderTodos(e.Todos())
}

type todoTool struct{}

func (todoTool) Name() string   { return "todo" }
func (todoTool) ReadOnly() bool { return true } // changes no files; allowed in plan mode

func (todoTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name: "todo",
		Description: "Step list for tasks with 3+ steps. Send the whole list each time, one per line: " +
			"[ ] to do, [>] doing, [x] done. Update it after each step.",
		Parameters: schema([]string{"list"}, map[string][2]string{
			"list": {"string", "The full list; empty clears it"},
		}),
	}
}

func (todoTool) Describe(args map[string]any) string {
	items := ParseTodos(str(args, "list"))
	if len(items) == 0 {
		return "todo (clear)"
	}
	return fmt.Sprintf("todo (%d/%d done)", todoCounts(items), len(items))
}

func (todoTool) Run(_ context.Context, env *Env, args map[string]any) Result {
	items := ParseTodos(str(args, "list"))
	if len(items) > maxTodos {
		return errorf("the list has %d steps; keep it to %d or fewer by merging small steps", len(items), maxTodos)
	}
	env.SetTodos(items)
	if len(items) == 0 {
		return Result{Output: "Todo list cleared.", Summary: "list cleared"}
	}
	list := RenderTodos(items)
	done := todoCounts(items)
	next := ""
	for _, it := range items {
		if it.Status != TodoDone {
			next = it.Text
			break
		}
	}
	out := list + fmt.Sprintf("\n(%d/%d done)", done, len(items))
	if next != "" {
		out += "\nNext: " + next
	} else {
		out += "\nAll steps are done."
	}
	return Result{Output: out, Summary: list}
}
