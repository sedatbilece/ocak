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

	var tasks []evalTask
	for _, task := range evalTasks {
		if only == "" || task.name == only {
			tasks = append(tasks, task)
		}
	}

	wins := map[string]int{}
	total := 0
	for run := 1; run <= runs; run++ {
		passed := 0
		for _, task := range tasks {
			if runTask(t, prov, model, side, task, text) {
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
	if side == "cloud" {
		t.Logf("cloud cost of this eval: $%.4f", evalCost)
	}
	if only == "" && avg < 8 {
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
	allow := config.Permissions{Bash: config.PermAllow, Write: config.PermAllow, Edit: config.PermAllow, OutsideWorkdir: config.PermDeny}
	names, limit := evalTools(), 2000
	if side == "cloud" {
		names, limit = config.Default().Cloud.Tools, 10000
	}
	env := tools.NewEnv(dir, limit)
	env.CheckEdits = config.Default().General.CheckAfterEdit
	ag := &agent.Agent{
		Provider:  prov,
		Tools:     tools.Select(names, false),
		Known:     tools.All(),
		Env:       env,
		Perm:      permission.New(allow),
		TextTools: text,
	}
	sys := prompts.System(side, "build", dir)
	if text {
		sys += agent.TextToolPrompt(ag.Tools)
	}
	think := false
	numCtx, _ := strconv.Atoi(envOr("OCAK_EVAL_NUM_CTX", "16384"))
	req := provider.ChatRequest{
		Model: model, NumCtx: numCtx, MaxTokens: 2048, Think: &think, KeepAlive: "10m",
		Messages: []provider.Message{{Role: provider.RoleSystem, Content: sys}, {Role: provider.RoleUser, Content: task.prompt}},
	}
	if side == "cloud" {
		req.NumCtx, req.Think, req.KeepAlive = 0, nil, ""
		req.MaxTokens, req.Reasoning = 4096, config.Default().Cloud.Reasoning
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	start := time.Now()
	var calls, notes []string
	var ctxUsed int
	var reply strings.Builder
	for ev := range ag.Run(ctx, req) {
		switch ev.Kind {
		case agent.EventToolResult:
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
			evalCost += ev.Usage.CostUSD
		case agent.EventTextDelta:
			reply.WriteString(ev.Text)
		case agent.EventNote:
			notes = append(notes, ev.Text)
		case agent.EventError:
			notes = append(notes, "error: "+ev.Err.Error())
		}
	}

	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		return string(data)
	}
	ok := task.check(read)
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
