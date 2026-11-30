package tools

import (
	"runtime"
	"strings"
	"testing"
)

func TestPSChainRewrite(t *testing.T) {
	cases := map[string]string{
		"mkdir out && go version > out/version.txt": "mkdir out; if ($?) { go version > out/version.txt }",
		"a && b && c":                      "a; if ($?) { b; if ($?) { c } }",
		"go build || echo failed":          "go build; if (-not $?) { echo failed }",
		"cd sub && go test ./...":          "cd sub; if ($?) { go test ./... }",
		`echo "a && b"`:                    `echo "a && b"`,
		"echo 'x || y' && echo z":          "echo 'x || y'; if ($?) { echo z }",
		"if ($a -and $b) { x && y }":       "if ($a -and $b) { x && y }", // inside braces: left alone
		"a && b || c":                      "a && b || c",                // mixed: left alone
		"git log | Select-Object -First 3": "git log | Select-Object -First 3",
		"go test 2>&1":                     "go test 2>&1",
		"a &&":                             "a &&",
		"a && b; c":                        "a; if ($?) { b }; c",
		"a && b\nc || d":                   "a; if ($?) { b }\nc; if (-not $?) { d }",
		"echo `\"x`\" && echo y":           "echo `\"x`\"; if ($?) { echo y }",
	}
	for in, want := range cases {
		if got := psChain(in); got != want {
			t.Errorf("psChain(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}

func TestBashRunsChainsOnWindowsPowerShell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows PowerShell only")
	}
	env := newEnv(t)
	for cmd, want := range map[string]string{
		"echo one && echo two":                                       "one\ntwo",
		"cmd /c exit 1 && echo nope":                                 "exit code 1",
		"cmd /c exit 1 || echo fallback":                             "fallback",
		"mkdir out && go version > out/v.txt; Get-Content out/v.txt": "go version",
		"cmd /c exit 1 && echo nope; echo after":                     "after",
	} {
		res := run(t, env, "bash", map[string]any{"command": cmd})
		if !strings.Contains(res.Output, want) || strings.Contains(res.Output, "nope") || strings.Contains(res.Output, "not a valid statement separator") {
			t.Errorf("%q:\n%s", cmd, res.Output)
		}
	}
}
