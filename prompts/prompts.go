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
	shell := "sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	r := strings.NewReplacer("{{workdir}}", workdir, "{{os}}", runtime.GOOS, "{{shell}}", shell)
	return strings.TrimSpace(r.Replace(text))
}
