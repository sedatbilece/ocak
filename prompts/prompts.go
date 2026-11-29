// Package prompts holds the system prompts, embedded into the binary.
// Local prompts must stay small: the system prompt plus tool definitions
// has a budget of 2,000 tokens (PLAN.md L2).
package prompts

import (
	_ "embed"
	"runtime"
	"strings"
)

//go:embed local_build.md
var localBuild string

//go:embed local_plan.md
var localPlan string

// System returns the system prompt for a side ("local"/"cloud") and mode
// ("build"/"plan"). Cloud prompts arrive in stage 6; until then cloud uses
// the local text.
func System(side, mode, workdir string) string {
	text := localBuild
	if mode == "plan" {
		text = localPlan
	}
	shell := "sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	r := strings.NewReplacer("{{workdir}}", workdir, "{{os}}", runtime.GOOS, "{{shell}}", shell)
	return strings.TrimSpace(r.Replace(text))
}
