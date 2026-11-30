package agent_test

import (
	"context"
	"encoding/json"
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
	"github.com/sedatbilece/ocak/internal/provider/openrouter"
	"github.com/sedatbilece/ocak/internal/secret"
	"github.com/sedatbilece/ocak/internal/tools"
	"github.com/sedatbilece/ocak/prompts"
)

// TestEvalEditTasks is the stage 2 acceptance check: an 8B model completes at
// least 8 of 10 simple editing tasks (on average over the runs). It runs
// against a real Ollama server and is skipped unless OCAK_OLLAMA_MODEL is set.
//
//	OCAK_OLLAMA_MODEL   model name (required)
//	OCAK_OLLAMA_HOST    server, default http://127.0.0.1:11434
//	OCAK_EVAL_TOOL_MODE auto (default), native or text
//	OCAK_EVAL_RUNS      repetitions, default 1 (results vary run to run)
//	OCAK_EVAL_ONLY      run only the task with this name
//	OCAK_EVAL_NUM_CTX   num_ctx to send, default 16384
//	OCAK_EVAL_VERBOSE   log the arguments of failed tool calls
//	OCAK_EVAL_TOOLS     tool set, default the local default (config.Default)
//	OCAK_EVAL_CLOUD_MODEL run against OpenRouter with this model instead (costs credit)
//	OCAK_EVAL_PROFILE   "local": with OCAK_EVAL_CLOUD_MODEL, run as ocak's local side
//	                    (local prompt and tools, 2,000-token tool output, no reasoning,
//	                    context management at OCAK_EVAL_NUM_CTX) — e.g. qwen/qwen3.5-9b
//	                    as a stand-in for the local qwen35-coder
//	OCAK_EVAL_PROMPT    system prompt template file instead of the built-in one
//	                    (placeholders as in prompts.Render)
//	OCAK_EVAL_SET       base (default: the stage 2 tasks), hard (evalHardTasks), all, or cloud (all + evalCloudTasks)
//
//	OCAK_OLLAMA_MODEL=huihui_ai/qwen3-abliterated:8b go test ./internal/agent -run Eval -v -timeout 60m
func TestEvalEditTasks(t *testing.T) {
	model := os.Getenv("OCAK_OLLAMA_MODEL")
	side := "local"
	if m := os.Getenv("OCAK_EVAL_CLOUD_MODEL"); m != "" {
		model, side = m, "cloud"
	}
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL (or OCAK_EVAL_CLOUD_MODEL for OpenRouter) to run the editing eval")
	}
	host := envOr("OCAK_OLLAMA_HOST", "http://127.0.0.1:11434")
	mode := envOr("OCAK_EVAL_TOOL_MODE", config.ToolModeAuto)
	runs, _ := strconv.Atoi(envOr("OCAK_EVAL_RUNS", "1"))
	if runs < 1 {
		runs = 1
	}
	only := os.Getenv("OCAK_EVAL_ONLY")

	var prov provider.Provider = ollama.New(host, model)
	if side == "cloud" {
		prov = cloudProvider(t, model)
		mode = config.ToolModeNative
	}
	info, err := prov.ModelDetails(context.Background(), model)
	if err != nil {
		t.Fatal(err)
	}
	text := mode == config.ToolModeText || (mode == config.ToolModeAuto && !info.SupportsTools)
	t.Logf("model %s · tools supported: %v · mode %s → text tool calls: %v · %d run(s)", model, info.SupportsTools, mode, text, runs)

	set := envOr("OCAK_EVAL_SET", "base")
	pool := evalTasks
	switch set {
	case "hard":
		pool = evalHardTasks
	case "all":
		pool = append(append([]evalTask{}, evalTasks...), evalHardTasks...)
	case "cloud":
		pool = append(append(append([]evalTask{}, evalTasks...), evalHardTasks...), evalCloudTasks...)
	}
	var tasks []evalTask
	for _, task := range pool {
		if only == "" || task.name == only {
			tasks = append(tasks, task)
		}
	}
	t.Logf("set %s · profile %s · prompt %s · num_ctx %s", set, evalProfile(side), envOr("OCAK_EVAL_PROMPT", "built-in"),
		envOr("OCAK_EVAL_NUM_CTX", "16384"))
	evalStats = nil

	wins := map[string]int{}
	total := 0
	for run := 1; run <= runs; run++ {
		passed := 0
		for _, task := range tasks {
			ok := runTask(t, prov, model, side, task, text)
			if n := len(evalStats); !ok && n > 0 && evalStats[n-1].stalled {
				// The provider never answered: not the model's or the prompt's
				// doing, so the run is repeated once instead of counted.
				t.Logf("    %s: no answer before the timeout; running it again", task.name)
				evalStats = evalStats[:n-1]
				ok = runTask(t, prov, model, side, task, text)
			}
			if ok {
				passed++
				wins[task.name]++
			}
		}
		total += passed
		t.Logf("run %d: passed %d/%d", run, passed, len(tasks))
	}

	var b strings.Builder
	for _, task := range tasks {
		fmt.Fprintf(&b, "\n  %-18s %d/%d", task.name, wins[task.name], runs)
	}
	avg := float64(total) / float64(runs)
	t.Logf("per task:%s\naverage %.1f/%d", b.String(), avg, len(tasks))
	t.Log(statsSummary(evalStats))
	if side == "cloud" {
		t.Logf("cloud cost of this eval: $%.4f", evalCost)
	}
	if only == "" && set == "base" && avg < 8 {
		t.Errorf("average %.1f/%d tasks, stage 2 needs >= 8", avg, len(tasks))
	}
}

// runTask runs one task in a fresh directory and reports whether its check passed.
func runTask(t *testing.T, prov provider.Provider, model, side string, task evalTask, text bool) bool {
	t.Helper()
	dir := t.TempDir()
	for name, content := range task.files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	if task.setup != nil {
		task.setup(t, dir)
	}
	allow := config.Permissions{Bash: config.PermAllow, Write: config.PermAllow, Edit: config.PermAllow, OutsideWorkdir: config.PermDeny}
	profile := evalProfile(side)
	names, limit := evalTools(), 2000
	if profile == "cloud" {
		names, limit = config.Default().Cloud.Tools, 10000
	}
	names = append(append([]string(nil), names...), task.tools...)
	env := tools.NewEnv(dir, limit)
	env.CheckEdits = config.Default().General.CheckAfterEdit
	numCtx, _ := strconv.Atoi(envOr("OCAK_EVAL_NUM_CTX", "16384"))
	ag := &agent.Agent{
		Provider:  prov,
		Tools:     tools.Select(names, false),
		Known:     tools.All(),
		Env:       env,
		Perm:      permission.New(allow),
		TextTools: text,
	}
	if profile == "local" && side == "cloud" {
		// The cloud provider has no num_ctx: ocak's own context management
		// keeps the conversation inside the local window instead.
		ag.Ctx = &agent.ContextManager{Provider: prov, NumCtx: numCtx, NumPredict: 2048, CompactAt: 0.75, Todos: env.TodoText}
	}
	sys := evalSystemPrompt(t, profile, dir)
	if text {
		sys += agent.TextToolPrompt(ag.Tools)
	}
	think := false
	req := provider.ChatRequest{
		Model: model, NumCtx: numCtx, MaxTokens: 2048, Think: &think, KeepAlive: "10m",
		Messages: []provider.Message{{Role: provider.RoleSystem, Content: sys}, {Role: provider.RoleUser, Content: task.prompt}},
	}
	if side == "cloud" {
		req.Think, req.KeepAlive = nil, ""
		req.Reasoning = "off" // the local side sends think=false
		if profile == "cloud" {
			req.NumCtx, req.MaxTokens, req.Reasoning = 0, 4096, config.Default().Cloud.Reasoning
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	start := time.Now()
	var calls, notes []string
	var ctxUsed int
	var reply strings.Builder
	st := taskStat{name: task.name}
	var bashRuns []bashRun
	for ev := range ag.Run(ctx, req) {
		switch ev.Kind {
		case agent.EventToolResult:
			st.calls++
			if ev.Result.IsError {
				st.failed++
			}
			if ev.Call != nil && ev.Call.Name == "bash" {
				out := ev.Result.Output
				br := bashRun{command: fmt.Sprint(ev.Call.Arguments["command"]), ok: strings.HasPrefix(out, "exit code 0"), output: out}
				bashRuns = append(bashRuns, br)
				if invalidShell(out) {
					st.badShell++
				}
			}
			c := ev.Describe
			if ev.Result.IsError {
				c = "✗" + c + " (" + firstN(ev.Result.Summary, 60) + ")"
				if os.Getenv("OCAK_EVAL_VERBOSE") != "" {
					args, _ := json.Marshal(ev.Call.Arguments)
					notes = append(notes, "failed call args: "+string(args))
				}
			}
			calls = append(calls, c)
		case agent.EventUsage:
			ctxUsed = ev.Usage.PromptTokens + ev.Usage.CompletionTokens
			if st.firstPrompt == 0 {
				st.firstPrompt = ev.Usage.PromptTokens
			}
			st.tokens += ev.Usage.PromptTokens + ev.Usage.CompletionTokens
			evalCost += ev.Usage.CostUSD
		case agent.EventTextDelta:
			reply.WriteString(ev.Text)
		case agent.EventNote:
			notes = append(notes, ev.Text)
		case agent.EventError:
			notes = append(notes, "error: "+ev.Err.Error())
		}
	}

	if keep := os.Getenv("OCAK_EVAL_KEEP"); keep != "" {
		keepTaskDir(t, keep, task, dir)
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		return string(data)
	}
	var ok bool
	if task.verify != nil {
		ok = task.verify(evalRun{read: read, dir: dir, reply: reply.String(), bash: bashRuns})
	} else {
		ok = task.check(read)
	}
	st.pass, st.secs = ok, time.Since(start).Seconds()
	st.stalled = ctx.Err() != nil && st.calls == 0 && reply.Len() == 0
	evalStats = append(evalStats, st)
	status := "PASS"
	if !ok {
		status = "FAIL"
	}
	t.Logf("%s %-18s %5.1fs ctx=%-5d calls=%v", status, task.name, time.Since(start).Seconds(), ctxUsed, calls)
	for _, n := range notes {
		t.Logf("    note: %s", n)
	}
	if !ok {
		t.Logf("    reply: %q", firstN(reply.String(), 300))
		for name := range task.files {
			t.Logf("    %s: %q", name, firstN(read(name), 300))
		}
	}
	return ok
}

// evalTools is the tool set under test: OCAK_EVAL_TOOLS (comma-separated,
// e.g. the stage 2 set read,write,edit,bash,grep,glob) or the default local set.
func evalTools() []string {
	if v := os.Getenv("OCAK_EVAL_TOOLS"); v != "" {
		return strings.Split(v, ",")
	}
	return config.Default().Local.Tools
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// evalCost sums the cloud cost of an eval run (USD).
var evalCost float64

// cloudProvider is the OpenRouter provider for a cloud eval. The key comes
// from OPENROUTER_API_KEY or the file saved with /key; it is never printed.
func cloudProvider(t *testing.T, model string) provider.Provider {
	t.Helper()
	key := os.Getenv(openrouter.KeyEnv)
	if key == "" {
		if path, err := config.DefaultPath(); err == nil {
			key, _ = secret.Load(secret.Path(path))
		}
	}
	if key == "" {
		t.Fatal("no OpenRouter key: set OPENROUTER_API_KEY or save one with /key")
	}
	return openrouter.New(openrouter.Options{Key: key, Model: model, CacheDir: openrouter.DefaultCacheDir()})
}

// evalProfile is the ocak side whose prompt, tools and limits an eval run
// uses: the provider's side, or "local" with OCAK_EVAL_PROFILE=local.
func evalProfile(side string) string {
	if side == "cloud" && os.Getenv("OCAK_EVAL_PROFILE") == "local" {
		return "local"
	}
	return side
}

// evalSystemPrompt is the built-in build prompt, or OCAK_EVAL_PROMPT's file.
func evalSystemPrompt(t *testing.T, profile, dir string) string {
	t.Helper()
	path := os.Getenv("OCAK_EVAL_PROMPT")
	if path == "" {
		return prompts.System(profile, "build", dir)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return prompts.Render(string(b), dir)
}

// taskStat is one task run's numbers, summed up by statsSummary.
type taskStat struct {
	name                    string
	pass, stalled           bool
	calls, failed, badShell int
	firstPrompt, tokens     int
	secs                    float64
}

var evalStats []taskStat

func statsSummary(stats []taskStat) string {
	if len(stats) == 0 {
		return ""
	}
	var pass, calls, failed, bad, first, tokens int
	var secs float64
	for _, s := range stats {
		if s.pass {
			pass++
		}
		calls += s.calls
		failed += s.failed
		bad += s.badShell
		first += s.firstPrompt
		tokens += s.tokens
		secs += s.secs
	}
	n := float64(len(stats))
	return fmt.Sprintf("STATS runs=%d pass=%d (%.0f%%) calls/task=%.1f failed=%d bad_shell=%d first_prompt=%.0f tokens/task=%.0f secs/task=%.1f",
		len(stats), pass, 100*float64(pass)/n, float64(calls)/n, failed, bad, float64(first)/n, float64(tokens)/n, secs/n)
}

// bashRun is one bash call a task made.
type bashRun struct {
	command, output string
	ok              bool // exit code 0
}

// evalRun is what a task's verify sees after the agent finished.
type evalRun struct {
	read  func(string) string
	dir   string
	reply string
	bash  []bashRun
}

// invalidShell reports a command the shell could not even parse or find:
// the kind of error a prompt can prevent (e.g. && in Windows PowerShell 5.1).
func invalidShell(out string) bool {
	for _, s := range []string{"is not a valid statement separator", "ParserError", "is not recognized as the name of a cmdlet",
		"command not found", "Missing expression after", "Unexpected token"} {
		if strings.Contains(out, s) {
			return true
		}
	}
	return false
}

// longEvalProvider picks the provider of the long local-side tests (session,
// long todo task): Ollama with OCAK_OLLAMA_MODEL, or OpenRouter with
// OCAK_EVAL_CLOUD_MODEL as a stand-in for the local model (the run still uses
// the local prompt, tools and context window).
func longEvalProvider(t *testing.T) (provider.Provider, string, string) {
	t.Helper()
	if m := os.Getenv("OCAK_EVAL_CLOUD_MODEL"); m != "" {
		return cloudProvider(t, m), m, "cloud"
	}
	model := os.Getenv("OCAK_OLLAMA_MODEL")
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL (Ollama) or OCAK_EVAL_CLOUD_MODEL (OpenRouter) to run this test")
	}
	return ollama.New(envOr("OCAK_OLLAMA_HOST", "http://127.0.0.1:11434"), model), model, "local"
}

// cloudLocal adapts a local-side request for the cloud provider: no Ollama
// options, reasoning off like think=false.
func cloudLocal(req *provider.ChatRequest, side string) {
	if side == "cloud" {
		req.Think, req.KeepAlive, req.Reasoning = nil, "", "off"
	}
}

// keepTaskDir saves a task's starting files (before/) and its directory after
// the run (after/) under OCAK_EVAL_KEEP/<task>-<n>, to look at the results.
func keepTaskDir(t *testing.T, root string, task evalTask, dir string) {
	t.Helper()
	n := 1
	for ; ; n++ {
		if _, err := os.Stat(filepath.Join(root, fmt.Sprintf("%s-%d", task.name, n))); os.IsNotExist(err) {
			break
		}
	}
	base := filepath.Join(root, fmt.Sprintf("%s-%d", task.name, n))
	for name, content := range task.files {
		p := filepath.Join(base, "before", filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := filepath.Join(base, "after", rel)
		os.MkdirAll(filepath.Dir(out), 0o755)
		return os.WriteFile(out, data, 0o644)
	})
	if err != nil {
		t.Logf("keep %s: %v", base, err)
	}
}
