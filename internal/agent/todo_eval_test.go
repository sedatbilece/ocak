package agent_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
	"github.com/sedatbilece/ocak/internal/tools"
	"github.com/sedatbilece/ocak/prompts"
)

// todoFiles are the handler files the long task changes.
var todoFiles = []string{"orders", "users", "stock", "billing", "search", "reports"}

// todoProject writes six handler files, each long enough that reading two
// or three of them fills a 6K context, so the task cannot finish without
// compaction.
func todoProject(t *testing.T, dir string) {
	t.Helper()
	for _, name := range todoFiles {
		var b strings.Builder
		title := strings.ToUpper(name[:1]) + name[1:]
		fmt.Fprintf(&b, "package handlers\n\nimport \"log\"\n\n// Handle%s serves /%s.\nfunc Handle%s(id int) int {\n", title, name, title)
		fmt.Fprintf(&b, "\tlog.Println(\"[old] %s start\")\n\tn := %sHelper1(id)\n\tlog.Println(\"[old] %s done\")\n\treturn n\n}\n\n", name, name, name)
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(&b, "// %sHelper%d adds %d to a (%s variant %d).\nfunc %sHelper%d(a int) int {\n\treturn a + %d\n}\n\n", name, i, i, name, i, name, i, i)
		}
		p := filepath.Join(dir, "handlers", name+".go")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(b.String()), 0o644)
	}
}

const todoTaskPrompt = "In every file in the handlers folder (orders, users, stock, billing, search, reports): " +
	"1) change the log prefix \"[old]\" to \"[shop]\" in both log lines, and " +
	"2) add the line \"// Owner: team-a\" directly above the package line. " +
	"Do all six files, then tell me you are done."

// TestEvalTodoLongTask checks the todo tool on a long task (ARAC-ADAYLARI.md
// A): the model should keep a step list, the list should survive
// compaction, and all six files should be changed. Skipped unless
// OCAK_OLLAMA_MODEL is set. OCAK_EVAL_RUNS repeats it.
//
//	OCAK_OLLAMA_MODEL=qwen35-coder:latest go test ./internal/agent -run TodoLong -v -timeout 60m
func TestEvalTodoLongTask(t *testing.T) {
	model := os.Getenv("OCAK_OLLAMA_MODEL")
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL to run the long todo task against a real Ollama server")
	}
	prov := ollama.New(envOr("OCAK_OLLAMA_HOST", "http://127.0.0.1:11434"), model)
	runs, _ := strconv.Atoi(envOr("OCAK_EVAL_RUNS", "1"))
	numCtx, _ := strconv.Atoi(envOr("OCAK_TODO_NUM_CTX", "6144"))
	passed := 0
	for run := 1; run <= max(runs, 1); run++ {
		if runTodoTask(t, prov, model, numCtx) {
			passed++
		}
	}
	t.Logf("long todo task: %d/%d passed", passed, max(runs, 1))
}

func runTodoTask(t *testing.T, prov *ollama.Provider, model string, numCtx int) bool {
	dir := t.TempDir()
	todoProject(t, dir)
	env := tools.NewEnv(dir, 2000)
	env.CheckEdits = config.Default().General.CheckAfterEdit
	cm := &agent.ContextManager{Provider: prov, NumCtx: numCtx, NumPredict: 1024, CompactAt: 0.75, Todos: env.TodoText}
	allow := config.Permissions{Bash: config.PermAllow, Write: config.PermAllow, Edit: config.PermAllow, OutsideWorkdir: config.PermDeny}
	ag := &agent.Agent{
		Provider: prov, Tools: tools.Select(evalTools(), false), Known: tools.All(),
		Env: env, Perm: permission.New(allow), Ctx: cm, MaxSteps: 60,
	}
	think := false
	req := provider.ChatRequest{
		Model: model, NumCtx: numCtx, MaxTokens: 1024, Think: &think, KeepAlive: "10m",
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: prompts.System("local", "build", dir)},
			{Role: provider.RoleUser, Content: todoTaskPrompt},
		},
	}

	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, "handlers", name+".go"))
		return string(data)
	}
	doneFiles := func() (n int) {
		for _, f := range todoFiles {
			s := read(f)
			if strings.Count(s, "[shop]") == 2 && !strings.Contains(s, "[old]") && strings.HasPrefix(s, "// Owner: team-a\npackage handlers") {
				n++
			}
		}
		return n
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	start := time.Now()
	var calls, notes []string
	todoCalls, compactions, listKept, doneAtFirstCompaction := 0, 0, 0, -1
	var reply strings.Builder
	for ev := range ag.Run(ctx, req) {
		switch ev.Kind {
		case agent.EventToolResult:
			c := ev.Describe
			if ev.Result.IsError {
				c = "✗" + c
			}
			if ev.Call.Name == "todo" && !ev.Result.IsError {
				todoCalls++
			}
			calls = append(calls, c)
		case agent.EventCompacted:
			compactions++
			if doneAtFirstCompaction < 0 {
				doneAtFirstCompaction = doneFiles()
			}
			// The list must be in the compacted history: as a todo result
			// kept in full, or attached to the summary.
			for _, m := range ev.History {
				if env.TodoText() != "" && strings.Contains(m.Content, env.TodoText()) {
					listKept++
					break
				}
			}
			notes = append(notes, fmt.Sprintf("after call %d: %s", len(calls), ev.Text))
		case agent.EventTextDelta:
			reply.WriteString(ev.Text)
		case agent.EventNote:
			notes = append(notes, ev.Text)
		case agent.EventError:
			notes = append(notes, "error: "+ev.Err.Error())
		}
	}

	done := doneFiles()
	ok := done == len(todoFiles)
	status := "PASS"
	if !ok {
		status = "FAIL"
	}
	t.Logf("%s %d/%d files in %s · %d calls · todo calls %d · compactions %d (list kept in %d) · files done at first compaction %d",
		status, done, len(todoFiles), time.Since(start).Round(time.Second), len(calls), todoCalls, compactions, listKept, doneAtFirstCompaction)
	t.Logf("    calls: %v", calls)
	for _, n := range notes {
		t.Logf("    note: %s", n)
	}
	if list := env.TodoText(); list != "" {
		t.Logf("    final todo list:\n%s", list)
	}
	t.Logf("    reply: %q", firstN(strings.TrimSpace(agent.StripToolMarkup(reply.String())), 200))
	if !ok {
		for _, f := range todoFiles {
			s := read(f)
			t.Logf("    %s: [shop]=%d [old]=%d owner=%v", f, strings.Count(s, "[shop]"), strings.Count(s, "[old]"),
				strings.HasPrefix(s, "// Owner: team-a"))
		}
	}
	return ok
}
