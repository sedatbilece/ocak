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

// sessionProject writes a small Go project whose files are big enough that a
// few reads fill an 8K context.
func sessionProject(t *testing.T, dir string) {
	t.Helper()
	var store strings.Builder
	store.WriteString("package app\n\n// MaxItems is the store capacity.\nconst MaxItems = 100\n\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&store, "// Get%d returns item %d.\nfunc Get%d(s []int) int {\n\tif len(s) > MaxItems {\n\t\treturn -1\n\t}\n\treturn s[%d]\n}\n\n", i, i, i, i%5)
	}
	var util strings.Builder
	util.WriteString("package app\n\nimport \"strings\"\n\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&util, "// Clean%d trims and lowercases s (variant %d).\nfunc Clean%d(s string) string {\n\treturn strings.ToLower(strings.TrimSpace(s))\n}\n\n", i, i, i)
	}
	files := map[string]string{
		"main.go":   "package app\n\nimport \"fmt\"\n\n// Run prints the store capacity.\nfunc Run() {\n\tfmt.Println(\"capacity\", MaxItems)\n}\n",
		"store.go":  store.String(),
		"util.go":   util.String(),
		"notes.txt": "notes\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// sessionTurns is a 32-turn conversation mixing facts to remember, file reads,
// edits and plain questions. The last turns check what survived compaction.
func sessionTurns() []string {
	turns := []string{
		"Hi! My name is Deniz and this project's codename is FALCON. Please remember both. Reply in one sentence.",
		"List the files in this project.",
		"Read main.go and tell me in one sentence what it does.",
		"Read store.go. How many Get functions does it define?",
		"Rename the constant MaxItems to MaxEntries everywhere in the project (store.go and main.go).",
		"Read util.go. What do the Clean functions do? One sentence.",
	}
	for i := 1; len(turns) < 28; i++ {
		switch i % 4 {
		case 1:
			turns = append(turns, fmt.Sprintf("Append the line \"entry %d\" to notes.txt.", i))
		case 2:
			turns = append(turns, fmt.Sprintf("What is %d * %d? Answer with the number only.", 11+i, 7+i))
		case 3:
			turns = append(turns, fmt.Sprintf("Read store.go around Get%d and tell me which index it returns.", 1+i%25))
		case 0:
			turns = append(turns, fmt.Sprintf("Use grep to find Clean%d in util.go and quote its comment.", 1+i%25))
		}
	}
	return append(turns,
		"What is my name? One word.",
		"What is this project's codename? One word.",
		"Which constant did we rename earlier in this conversation, and to what?",
		"How many lines starting with \"entry\" are in notes.txt now? Check the file.",
	)
}

// TestSessionStaysInContext is the stage 3 acceptance check: a 30+ turn
// session runs without the prompt ever being cut, with compaction keeping
// it inside a small window. Skipped unless OCAK_OLLAMA_MODEL is set.
//
//	OCAK_OLLAMA_MODEL=qwen35-coder:latest go test ./internal/agent -run Session -v -timeout 60m
func TestSessionStaysInContext(t *testing.T) {
	model := os.Getenv("OCAK_OLLAMA_MODEL")
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL to run the long-session test against a real Ollama server")
	}
	numCtx, _ := strconv.Atoi(envOr("OCAK_SESSION_NUM_CTX", "8192"))
	prov := ollama.New(envOr("OCAK_OLLAMA_HOST", "http://127.0.0.1:11434"), model)
	info, err := prov.ModelDetails(context.Background(), model)
	if err != nil {
		t.Fatal(err)
	}
	mode := envOr("OCAK_EVAL_TOOL_MODE", config.ToolModeAuto)
	text := mode == config.ToolModeText || (mode == config.ToolModeAuto && !info.SupportsTools)

	dir := t.TempDir()
	sessionProject(t, dir)
	allow := config.Permissions{Bash: config.PermAllow, Write: config.PermAllow, Edit: config.PermAllow, OutsideWorkdir: config.PermDeny}
	cm := &agent.ContextManager{Provider: prov, NumCtx: numCtx, NumPredict: 1024, CompactAt: 0.75}
	env := tools.NewEnv(dir, 2000)
	env.CheckEdits = config.Default().General.CheckAfterEdit
	cm.Todos = env.TodoText
	perm := permission.New(allow)
	think := false

	var history []provider.Message
	var replies []string
	compactions, warnings, errors, maxPrompt := 0, 0, 0, 0
	start := time.Now()
	for i, userText := range sessionTurns() {
		ag := &agent.Agent{
			Provider: prov, Tools: tools.Select(evalTools(), false),
			Known: tools.All(), Env: env, Perm: perm, TextTools: text, Ctx: cm,
		}
		sys := prompts.System("local", "build", dir)
		if text {
			sys += agent.TextToolPrompt(ag.Tools)
		}
		history = append(history, provider.Message{Role: provider.RoleUser, Content: userText})
		req := provider.ChatRequest{
			Model: model, NumCtx: numCtx, MaxTokens: 1024, Think: &think, KeepAlive: "10m",
			Messages: append([]provider.Message{{Role: provider.RoleSystem, Content: sys}}, history...),
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		var reply strings.Builder
		var calls []string
		turnPrompt := 0
		for ev := range ag.Run(ctx, req) {
			switch ev.Kind {
			case agent.EventMessage:
				history = append(history, *ev.Message)
			case agent.EventCompacted:
				history = ev.History
				compactions++
				t.Logf("        %s", ev.Text)
				if len(history) > 0 && strings.HasPrefix(history[0].Content, agent.SummaryPrefix) && os.Getenv("OCAK_EVAL_VERBOSE") != "" {
					t.Logf("        SUMMARY: %q", history[0].Content)
				}
			case agent.EventWarning:
				warnings++
				t.Logf("        WARNING: %s", ev.Text)
			case agent.EventError:
				errors++
				t.Logf("        ERROR: %v", ev.Err)
			case agent.EventUsage:
				if ev.Usage.PromptTokens > turnPrompt {
					turnPrompt = ev.Usage.PromptTokens
				}
			case agent.EventTextDelta:
				reply.WriteString(ev.Text)
			case agent.EventToolResult:
				calls = append(calls, ev.Describe)
			}
		}
		cancel()
		if turnPrompt > maxPrompt {
			maxPrompt = turnPrompt
		}
		r := strings.TrimSpace(agent.StripToolMarkup(reply.String()))
		replies = append(replies, r)
		t.Logf("%2d prompt=%-5d msgs=%-3d %-60.60q calls=%v", i+1, turnPrompt, len(history), r, calls)
	}

	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return string(data)
	}
	n := len(replies)
	recall := map[string]bool{
		"name (Deniz)":      strings.Contains(strings.ToLower(replies[n-4]), "deniz"),
		"codename (FALCON)": strings.Contains(strings.ToUpper(replies[n-3]), "FALCON"),
		"rename":            strings.Contains(replies[n-2], "MaxEntries"),
	}
	entries := strings.Count(read("notes.txt"), "entry ")
	renamed := strings.Contains(read("store.go"), "MaxEntries") && !strings.Contains(read("store.go")+read("main.go"), "MaxItems")

	t.Logf("%d turns in %s · max prompt %d / num_ctx %d · compactions %d · warnings %d · errors %d",
		n, time.Since(start).Round(time.Second), maxPrompt, numCtx, compactions, warnings, errors)
	t.Logf("recall: %v · rename done: %v · notes.txt entries: %d · last reply: %q", recall, renamed, entries, replies[n-1])
	if !renamed {
		for _, f := range []string{"store.go", "main.go"} {
			for i, l := range strings.Split(read(f), "\n") {
				if strings.Contains(l, "MaxItems") {
					t.Logf("    left in %s:%d: %s", f, i+1, strings.TrimSpace(l))
				}
			}
		}
	}

	if warnings > 0 || errors > 0 {
		t.Errorf("the session hit %d truncation warnings and %d errors", warnings, errors)
	}
	if maxPrompt > cm.Budget() {
		t.Errorf("a prompt of %d tokens exceeded the budget %d", maxPrompt, cm.Budget())
	}
	if compactions == 0 {
		t.Errorf("no compaction happened; the test did not exercise context management")
	}
	empty := 0
	for _, r := range replies {
		if r == "" {
			empty++
		}
	}
	if empty > 2 {
		t.Errorf("%d turns ended without a reply", empty)
	}
	if !recall["name (Deniz)"] && !recall["codename (FALCON)"] {
		t.Errorf("facts from the first turn were lost in compaction: %v", recall)
	}
}
