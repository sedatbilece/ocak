package prompts

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The local budget is 2,000 tokens for system prompt + tools. Tools arrive in
// stage 2; the bare prompt must leave most of that budget free. chars/3 is a
// deliberately pessimistic token estimate.
func TestLocalPromptBudget(t *testing.T) {
	for _, mode := range []string{"build", "plan"} {
		p := System("local", mode, `C:\Users\someone\projects\example`)
		if strings.Contains(p, "{{") {
			t.Errorf("%s: unreplaced placeholder in %q", mode, p)
		}
		if est := utf8.RuneCountInString(p) / 3; est > 500 {
			t.Errorf("%s prompt ~%d tokens, want <= 500", mode, est)
		}
	}
}

func TestCloudPrompts(t *testing.T) {
	build := System("cloud", "build", `C:\work`)
	plan := System("cloud", "plan", `C:\work`)
	bypass := System("cloud", "bypass", `C:\work`)
	for name, p := range map[string]string{"build": build, "plan": plan} {
		if strings.Contains(p, "{{") || !strings.Contains(p, `C:\work`) {
			t.Errorf("cloud %s: placeholders not replaced", name)
		}
	}
	if build == System("local", "build", `C:\work`) || !strings.Contains(plan, "PLAN mode") || bypass != build {
		t.Error("cloud prompts not selected by side and mode")
	}
}
