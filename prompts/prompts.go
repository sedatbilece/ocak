// Package prompts holds the system prompts, embedded into the binary.
// Local prompts must stay small: the system prompt plus tool definitions
// has a budget of 2,000 tokens (PLAN.md L2).
package prompts

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed local_build.md
var localBuild string

//go:embed local_plan.md
var localPlan string

//go:embed cloud_build.md
var cloudBuild string

//go:embed cloud_plan.md
var cloudPlan string

// System returns the system prompt for a side ("local"/"cloud") and mode
// ("build"/"plan"; bypass uses the build prompt). The cloud prompts are
// longer: cloud models have no 2,000-token budget.
func System(side, mode, workdir string) string {
	text := localBuild
	switch {
	case side == "cloud" && mode == "plan":
		text = cloudPlan
	case side == "cloud":
		text = cloudBuild
	case mode == "plan":
		text = localPlan
	}
	return Render(text, workdir)
}

// Render fills a prompt template's placeholders. Everything it inserts stays
// the same for a whole session (the date changes at most once a day), so the
// prompt keeps the model's KV cache valid; state that changes (git status,
// todo list) goes into messages instead.
//
//	{{workdir}} {{os}} {{shell}}        working directory, GOOS, "PowerShell" or "sh"
//	{{os_name}} {{shell_name}}          "Windows", "Windows PowerShell 5.1" …
//	{{shell_note}}                      one line on the shell's syntax, or ""
//	{{date}}                            today, YYYY-MM-DD
//	{{git}}                             "yes" when workdir is inside a git repository
func Render(text, workdir string) string {
	shell, shellName, shellNote := "sh", "sh", ""
	if runtime.GOOS == "windows" {
		shell, shellName = "PowerShell", "Windows PowerShell 5.1"
		shellNote = "It runs Windows PowerShell 5.1: chain commands with ';' (there is no '&&')."
	}
	osName := map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}[runtime.GOOS]
	if osName == "" {
		osName = runtime.GOOS
	}
	git := "no"
	if inGitRepo(workdir) {
		git = "yes"
	}
	r := strings.NewReplacer("{{workdir}}", workdir, "{{os}}", runtime.GOOS, "{{shell}}", shell,
		"{{os_name}}", osName, "{{shell_name}}", shellName, "{{shell_note}}", shellNote,
		"{{date}}", time.Now().Format("2006-01-02"), "{{git}}", git)
	return strings.TrimSpace(r.Replace(text))
}

// inGitRepo reports whether dir or one of its parents holds a .git entry.
func inGitRepo(dir string) bool {
	if dir == "" {
		return false
	}
	for d := filepath.Clean(dir); ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}
