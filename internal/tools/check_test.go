package tools

import (
	"os/exec"
	"strings"
	"testing"
)

func checkEnv(t *testing.T) *Env {
	env := newEnv(t)
	env.CheckEdits = true
	return env
}

func TestCheckGoAfterEdit(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	env := checkEnv(t)
	writeFile(t, env, "go.mod", "module example.com/m\n\ngo 1.21\n")
	writeFile(t, env, "pkg/a.go", "package pkg\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n")
	writeFile(t, env, "pkg/b.go", "package pkg\n\nfunc Twice(x int) int { return Add(x, x) }\n")

	// A clean edit says so.
	r := run(t, env, "edit", map[string]any{"path": "pkg/a.go", "old": "return a + b", "new": "return b + a"})
	if r.IsError || !strings.Contains(r.Output, "go vet: no problems.") {
		t.Fatalf("clean edit: %+v", r)
	}

	// Renaming Add breaks the other file of the package: reported now.
	r = run(t, env, "edit", map[string]any{"path": "pkg/a.go", "old": "func Add(", "new": "func Sum("})
	if r.IsError {
		t.Fatalf("the edit itself must succeed: %+v", r)
	}
	if !strings.Contains(r.Output, "go vet found problems") || !strings.Contains(r.Output, "pkg/b.go:3:") ||
		!strings.Contains(r.Output, "undefined: Add") {
		t.Errorf("output:\n%s", r.Output)
	}
	if !strings.Contains(r.Summary, "go vet:") {
		t.Errorf("summary = %q", r.Summary)
	}
}

func TestCheckGoWithoutModule(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	env := checkEnv(t)
	// Syntax error: reported.
	r := run(t, env, "write", map[string]any{"path": "x/x.go", "content": "package x\nfunc F( {\n"})
	if !strings.Contains(r.Output, "found problems") || !strings.Contains(r.Output, "x/x.go:2:") {
		t.Errorf("syntax error:\n%s", r.Output)
	}

	// A half-done rename across files, no go.mod: the type error is reported
	// (the case the 32-turn session test hit).
	writeFile(t, env, "app/main.go", "package app\n\nfunc Run() int { return MaxItems }\n")
	writeFile(t, env, "app/store.go", "package app\n\nconst MaxItems = 100\n")
	writeFile(t, env, "app/store_test.go", "package app\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n")
	r = run(t, env, "edit", map[string]any{"path": "app/store.go", "old": "MaxItems", "new": "MaxEntries"})
	if !strings.Contains(r.Output, "go vet found problems") || !strings.Contains(r.Output, "app/main.go:3:") ||
		!strings.Contains(r.Output, "undefined: MaxItems") {
		t.Errorf("rename without module:\n%s", r.Output)
	}

	// Imports that need a module: fall back to the syntax check, no false error.
	writeFile(t, env, "ext/a.go", "package ext\n\nimport \"github.com/example/missing\"\n\nvar _ = missing.X\n")
	r = run(t, env, "edit", map[string]any{"path": "ext/a.go", "old": "var _ = missing.X", "new": "var _ = missing.Y"})
	if strings.Contains(r.Output, "found problems") || !strings.Contains(r.Output, "gofmt: no problems.") {
		t.Errorf("third-party import:\n%s", r.Output)
	}
}

func TestCheckJSONAndOff(t *testing.T) {
	env := checkEnv(t)
	r := run(t, env, "write", map[string]any{"path": "c.json", "content": "{\n  \"a\": 1,\n  \"b\": \n}\n"})
	if !strings.Contains(r.Output, "JSON check found problems") || !strings.Contains(r.Output, "c.json:4:") {
		t.Errorf("bad JSON:\n%s", r.Output)
	}
	r = run(t, env, "multiedit", map[string]any{"path": "c.json", "edits": edits("\"b\": \n", "\"b\": 2\n")})
	if !strings.Contains(r.Output, "JSON check: no problems.") {
		t.Errorf("fixed JSON:\n%s", r.Output)
	}

	// Turned off, or a file type without a check: the result is unchanged.
	env.CheckEdits = false
	r = run(t, env, "edit", map[string]any{"path": "c.json", "old": "2", "new": "3"})
	if r.Output != "edited c.json (+1 -1 lines)" {
		t.Errorf("check off: %q", r.Output)
	}
	env.CheckEdits = true
	r = run(t, env, "write", map[string]any{"path": "notes.md", "content": "# hi\n"})
	if r.Output != "created notes.md (1 line)" {
		t.Errorf("markdown: %q", r.Output)
	}
}

func TestCheckPythonAndNode(t *testing.T) {
	env := checkEnv(t)
	// A real python, not the Windows Store stub (which only prints a hint).
	if exec.Command("python", "-c", "import sys").Run() == nil {
		r := run(t, env, "write", map[string]any{"path": "a.py", "content": "def f(:\n    pass\n"})
		if !strings.Contains(r.Output, "python syntax check found problems") ||
			!strings.Contains(r.Output, `File "a.py", line 1`) || !strings.Contains(r.Output, "SyntaxError") {
			t.Errorf("python, broken file: %q", r.Output)
		}
		r = run(t, env, "write", map[string]any{"path": "b.py", "content": "def f():\n    pass\n"})
		if !strings.HasSuffix(r.Output, "python syntax check: no problems.") {
			t.Errorf("python, clean file: %q", r.Output)
		}
	} else {
		t.Log("no working python; python check not tested")
	}
	if _, err := exec.LookPath("node"); err == nil {
		r := run(t, env, "write", map[string]any{"path": "a.js", "content": "function f( {\n"})
		if !strings.Contains(r.Output, "node --check found problems") {
			t.Errorf("node: %q", r.Output)
		}
	}
}
