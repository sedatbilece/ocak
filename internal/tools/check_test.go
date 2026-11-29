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
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not on PATH")
	}
	env := checkEnv(t)
	r := run(t, env, "write", map[string]any{"path": "x.go", "content": "package x\nfunc F( {\n"})
	if !strings.Contains(r.Output, "gofmt found problems") || !strings.Contains(r.Output, "x.go:2:") {
		t.Errorf("output:\n%s", r.Output)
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
	if _, err := exec.LookPath("python"); err == nil {
		r := run(t, env, "write", map[string]any{"path": "a.py", "content": "def f(:\n    pass\n"})
		// The Windows Store python stub exits with an error and no file: accept a skip.
		if strings.Contains(r.Output, "python syntax check") && !strings.Contains(r.Output, "a.py") {
			t.Errorf("python: %q", r.Output)
		}
	}
	if _, err := exec.LookPath("node"); err == nil {
		r := run(t, env, "write", map[string]any{"path": "a.js", "content": "function f( {\n"})
		if !strings.Contains(r.Output, "node --check found problems") {
			t.Errorf("node: %q", r.Output)
		}
	}
}
