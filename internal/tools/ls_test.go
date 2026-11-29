package tools

import (
	"fmt"
	"strings"
	"testing"
)

func lsOut(t *testing.T, env *Env, args map[string]any) Result {
	t.Helper()
	r := run(t, env, "ls", args)
	if r.IsError {
		t.Fatalf("ls %v: %s", args, r.Output)
	}
	return r
}

func TestLsTreeDepthAndSkips(t *testing.T) {
	env := newEnv(t)
	for _, f := range []string{"main.go", "a/b/c/deep.go", "a/x.go", "node_modules/pkg/i.js", "bin/ocak.exe"} {
		writeFile(t, env, f, "x")
	}
	r := lsOut(t, env, map[string]any{"depth": 2})
	want := "./\na/\n  b/ (1 folder)\n  x.go\nmain.go\n[2 ignored or build folders/files skipped]"
	if r.Output != want {
		t.Errorf("tree:\n%s\nwant:\n%s", r.Output, want)
	}
	if r.Summary != "2 folders, 2 files" {
		t.Errorf("summary = %q", r.Summary)
	}
	if r := lsOut(t, env, map[string]any{"path": "a", "depth": "5"}); !strings.Contains(r.Output, "a/\nb/\n  c/\n    deep.go\nx.go") {
		t.Errorf("subfolder:\n%s", r.Output)
	}
	if r := run(t, env, "ls", map[string]any{"path": "main.go"}); !r.IsError || !strings.Contains(r.Output, "use read") {
		t.Errorf("file: %q", r.Output)
	}
}

func TestLsGitignore(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, ".gitignore", "# comment\n*.log\n!keep.log\ncache/\n/only-root.txt\ndocs/gen/**\n")
	writeFile(t, env, "sub/.gitignore", "local.txt\n")
	for _, f := range []string{"a.log", "keep.log", "cache/x", "only-root.txt", "sub/only-root.txt",
		"sub/local.txt", "sub/ok.txt", "docs/gen/api.md", "docs/guide.md", "cachefile"} {
		writeFile(t, env, f, "x")
	}
	out := lsOut(t, env, map[string]any{"depth": 4}).Output
	for _, gone := range []string{"a.log", "cache/", "\nonly-root.txt", "local.txt", "api.md"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q should be ignored:\n%s", gone, out)
		}
	}
	for _, kept := range []string{"keep.log", "  only-root.txt", "ok.txt", "guide.md", "cachefile", ".gitignore"} {
		if !strings.Contains(out, kept) {
			t.Errorf("%q missing:\n%s", kept, out)
		}
	}
	// Listing a subfolder still applies the root .gitignore.
	if out := lsOut(t, env, map[string]any{"path": "docs"}).Output; strings.Contains(out, "api.md") || !strings.Contains(out, "guide.md") {
		t.Errorf("docs:\n%s", out)
	}
}

func TestLsCaps(t *testing.T) {
	env := newEnv(t)
	for i := 0; i < lsMaxPerDir+5; i++ {
		writeFile(t, env, fmt.Sprintf("many/f%03d.txt", i), "x")
	}
	for i := 0; i < lsMaxEntries; i++ {
		writeFile(t, env, fmt.Sprintf("wide/d%03d/x.txt", i), "x")
	}
	r := lsOut(t, env, map[string]any{"depth": 3})
	if !strings.Contains(r.Output, "  … 5 more files") {
		t.Errorf("no per-folder cap:\n%s", r.Output[:300])
	}
	if !strings.Contains(r.Output, "more entries not shown") {
		t.Error("no line cap note")
	}
	if n := strings.Count(r.Output, "\n"); n > lsMaxEntries+2 {
		t.Errorf("%d lines", n)
	}
}
