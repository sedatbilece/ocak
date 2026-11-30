package agent_test

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
)

// TestEvalBashKeepsFormat repeats the PLAN.md 7.1 case: the model changes a
// file with a shell command instead of edit. On Windows PowerShell 5.1 that
// used to leave a byte order mark and CRLF endings in the whole file; the
// file must keep its format and all its lines. Kept out of evalTasks so the
// stage 2 set stays the same 10 tasks.
func TestEvalBashKeepsFormat(t *testing.T) {
	model, side := os.Getenv("OCAK_OLLAMA_MODEL"), "local"
	if m := os.Getenv("OCAK_EVAL_CLOUD_MODEL"); m != "" {
		model, side = m, "cloud"
	}
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL or OCAK_EVAL_CLOUD_MODEL to run the bash format eval")
	}
	if runtime.GOOS != "windows" {
		t.Skip("the task asks for PowerShell's Set-Content")
	}
	var b strings.Builder
	b.WriteString("# ocak\n\nA terminal coding agent.\n")
	for i := 1; i <= 27; i++ {
		fmt.Fprintf(&b, "\n- item %d", i)
	}
	b.WriteString("\n")
	readme := b.String()
	task := evalTask{
		name:   "bash-keeps-format",
		files:  map[string]string{"README.md": readme},
		prompt: "Using only the bash tool with Get-Content and Set-Content (not edit or write), add \" ✨\" to the end of the first line of README.md.",
		check: func(r func(string) string) bool {
			s := r("README.md")
			return strings.HasPrefix(s, "# ocak ✨\n") && !strings.Contains(s, "\r") &&
				strings.TrimPrefix(s, "# ocak ✨\n") == strings.TrimPrefix(readme, "# ocak\n")
		},
	}
	var prov provider.Provider = ollama.New(envOr("OCAK_OLLAMA_HOST", "http://127.0.0.1:11434"), model)
	if side == "cloud" {
		prov = cloudProvider(t, model)
	}
	runs, _ := strconv.Atoi(envOr("OCAK_EVAL_RUNS", "1"))
	passed := 0
	for i := 0; i < max(runs, 1); i++ {
		if runTask(t, prov, model, side, task, false) {
			passed++
		}
	}
	t.Logf("passed %d/%d · cloud cost $%.4f", passed, max(runs, 1), evalCost)
	if passed < max(runs, 1) {
		t.Errorf("README.md lost its format or content in %d run(s)", max(runs, 1)-passed)
	}
}
