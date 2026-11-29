package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func newEnv(t *testing.T) *Env {
	t.Helper()
	return NewEnv(t.TempDir(), 2000)
}

func writeFile(t *testing.T, env *Env, rel, content string) string {
	t.Helper()
	p := filepath.Join(env.Workdir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func run(t *testing.T, env *Env, name string, args map[string]any) Result {
	t.Helper()
	return All()[name].Run(context.Background(), env, args)
}

func TestLocalToolDescriptionsBudget(t *testing.T) {
	// PLAN.md section 9: all local tool definitions together <= 600 tokens
	// (ARAC-ADAYLARI.md: new tools must fit too).
	// chars/3.5 is a pessimistic token estimate for JSON-heavy text.
	total := 0
	for _, tl := range Select([]string{"read", "write", "edit", "bash", "grep", "glob", "ls", "symbols", "todo", "multiedit"}, false) {
		s := tl.Spec()
		n := utf8.RuneCountInString(s.Name + s.Description)
		for k, v := range s.Parameters["properties"].(map[string]any) {
			n += len(k) + len(v.(map[string]any)["description"].(string)) + 20
		}
		total += n
	}
	t.Logf("tool definitions ~%d tokens", int(float64(total)/3.5))
	if est := int(float64(total) / 3.5); est > 600 {
		t.Errorf("tool definitions ~%d tokens, want <= 600", est)
	}
}

func TestSelect(t *testing.T) {
	got := Select([]string{"bash", "read", "nosuchtool", "read", "edit"}, false)
	var names []string
	for _, tl := range got {
		names = append(names, tl.Name())
	}
	if strings.Join(names, ",") != "read,edit,bash" {
		t.Errorf("select = %v", names)
	}
	for _, tl := range Select([]string{"read", "write", "edit", "bash", "grep", "glob"}, true) {
		if !tl.ReadOnly() {
			t.Errorf("plan mode got %s", tl.Name())
		}
	}
}

func TestReadNumbersAndPages(t *testing.T) {
	env := newEnv(t)
	var b strings.Builder
	for i := 1; i <= 250; i++ {
		b.WriteString("line\r\n")
	}
	writeFile(t, env, "a.txt", b.String())

	r := run(t, env, "read", map[string]any{"path": "a.txt"})
	if r.IsError || !strings.HasPrefix(r.Output, "1\tline\n") || strings.Contains(r.Output, "\r") {
		t.Fatalf("output start = %q", r.Output[:20])
	}
	if !strings.Contains(r.Output, "[lines 1-200 of 250; use offset=201") {
		t.Errorf("no paging note: %q", r.Output[len(r.Output)-80:])
	}
	r = run(t, env, "read", map[string]any{"path": "a.txt", "offset": "241", "limit": 5.0})
	if !strings.HasPrefix(r.Output, "241\tline") || !strings.Contains(r.Output, "of 250") {
		t.Errorf("offset read = %q", r.Output)
	}
	r = run(t, env, "read", map[string]any{"path": "missing.go"})
	if !r.IsError || !strings.Contains(r.Output, "glob") {
		t.Errorf("missing = %+v", r)
	}
}

func TestReadDirectoryAndBinary(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, "sub/x.go", "package x")
	writeFile(t, env, "bin.dat", "a\x00b")
	r := run(t, env, "read", map[string]any{"path": "."})
	if r.Output != "bin.dat\nsub/" {
		t.Errorf("dir = %q", r.Output)
	}
	if r = run(t, env, "read", map[string]any{"path": "bin.dat"}); !r.IsError {
		t.Error("binary file was shown")
	}
}

func TestWriteRequiresReadForExistingFiles(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, "write", map[string]any{"path": "new/dir/f.txt", "content": "hello\n"})
	if r.IsError {
		t.Fatal(r.Output)
	}
	p := writeFile(t, env, "old.txt", "original\r\nsecond\r\n")
	r = run(t, env, "write", map[string]any{"path": "old.txt", "content": "x"})
	if !r.IsError || !strings.Contains(r.Output, "Read it first") {
		t.Fatalf("overwrite without read = %+v", r)
	}
	run(t, env, "read", map[string]any{"path": "old.txt"})
	r = run(t, env, "write", map[string]any{"path": "old.txt", "content": "new\nlines\n"})
	if r.IsError {
		t.Fatal(r.Output)
	}
	data, _ := os.ReadFile(p)
	if string(data) != "new\r\nlines\r\n" {
		t.Errorf("CRLF not kept: %q", data)
	}
}

func TestEdit(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "m.go", "func a() {\r\n\treturn 1\r\n}\r\n\r\nfunc b() {\r\n\treturn 1\r\n}\r\n")

	r := run(t, env, "edit", map[string]any{"path": "m.go", "old": "\treturn 1", "new": "\treturn 2"})
	if !r.IsError || !strings.Contains(r.Output, "appears 2 times") {
		t.Fatalf("ambiguous = %+v", r)
	}
	r = run(t, env, "edit", map[string]any{"path": "m.go", "old": "return 1", "new": "return 9", "all": true})
	if r.IsError {
		t.Fatal(r.Output)
	}
	r = run(t, env, "edit", map[string]any{"path": "m.go", "old": "func b() {\n\treturn 9", "new": "func b() {\n\treturn 3"})
	if r.IsError || r.Summary != "+1 -1" {
		t.Fatalf("edit = %+v", r)
	}
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), "func b() {\r\n\treturn 3\r\n") {
		t.Errorf("file = %q", data)
	}
	// Wrong indentation still matches the one line it fits, keeping the file's tab.
	r = run(t, env, "edit", map[string]any{"path": "m.go", "old": "  return 3", "new": "  return 4"})
	if r.IsError {
		t.Fatalf("indent-tolerant edit: %s", r.Output)
	}
	data, _ = os.ReadFile(p)
	if !strings.Contains(string(data), "func b() {\r\n\treturn 4\r\n") {
		t.Errorf("file = %q", data)
	}
	r = run(t, env, "edit", map[string]any{"path": "nope.go", "old": "a", "new": "b"})
	if !r.IsError || !strings.Contains(r.Output, "Use write") {
		t.Errorf("missing file = %+v", r)
	}
}

func TestEditPreview(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, "f.txt", "a\nb\nc\nd\ne\n")
	prev := editTool{}.Preview(env, map[string]any{"path": "f.txt", "old": "c", "new": "C1\nC2"})
	want := "@@ line 3 @@\n  a\n  b\n- c\n+ C1\n+ C2\n  d\n  e"
	if prev != want {
		t.Errorf("preview:\n%s\nwant:\n%s", prev, want)
	}
}

func TestGrepAndGlob(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, "a/one.go", "package a\nfunc Hello() {}\n")
	writeFile(t, env, "b/two.go", "package b\n// hello there\n")
	writeFile(t, env, "b/notes.md", "Hello md\n")
	writeFile(t, env, "node_modules/x/y.go", "func Hello() {}\n")

	r := run(t, env, "grep", map[string]any{"pattern": "(?i)hello", "include": "*.go"})
	if r.Output != "a/one.go:2: func Hello() {}\nb/two.go:2: // hello there" {
		t.Errorf("grep = %q", r.Output)
	}
	if r = run(t, env, "grep", map[string]any{"pattern": "func ("}); !r.IsError || !strings.Contains(r.Output, "Escape") {
		t.Errorf("bad regex = %+v", r)
	}
	if r = run(t, env, "grep", map[string]any{"pattern": "zzz"}); r.Output != "no matches" {
		t.Errorf("no match = %q", r.Output)
	}

	r = run(t, env, "glob", map[string]any{"pattern": "*.go"})
	if r.Output != "a/one.go\nb/two.go" {
		t.Errorf("name glob = %q", r.Output)
	}
	r = run(t, env, "glob", map[string]any{"pattern": "b/*"})
	if r.Output != "b/notes.md\nb/two.go" {
		t.Errorf("path glob = %q", r.Output)
	}
}

func TestBash(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	env := newEnv(t)
	writeFile(t, env, "marker.txt", "x")
	cmd := "ls"
	if runtime.GOOS == "windows" {
		cmd = "Get-ChildItem -Name; Write-Output 'çğış'; exit 3"
	}
	r := run(t, env, "bash", map[string]any{"command": cmd})
	if !strings.Contains(r.Output, "marker.txt") {
		t.Fatalf("not run in workdir: %q", r.Output)
	}
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(r.Output, "exit code 3") || !strings.Contains(r.Output, "çğış") {
			t.Errorf("exit/encoding: %q", r.Output)
		}
	}
}

func TestBashTimeoutAndCancel(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	env := newEnv(t)
	sleep := "sleep 30"
	if runtime.GOOS == "windows" {
		sleep = "Start-Sleep -Seconds 30"
	}
	r := run(t, env, "bash", map[string]any{"command": sleep, "timeout": 1})
	if !r.IsError || !strings.Contains(r.Output, "timed out after 1s") {
		t.Errorf("timeout = %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = All()["bash"].Run(ctx, env, map[string]any{"command": sleep})
	if !r.IsError {
		t.Errorf("cancel = %+v", r)
	}
}

func TestFilteredEnv(t *testing.T) {
	got := filteredEnv([]string{"PATH=x", "OPENROUTER_API_KEY=s", "GH_TOKEN=s", "db_password=s", "HOME=h"})
	if strings.Join(got, ",") != "PATH=x,HOME=h" {
		t.Errorf("env = %v", got)
	}
}

func TestTruncate(t *testing.T) {
	env := NewEnv(".", 10) // 40 chars
	out := env.Truncate(strings.Repeat("0123456789\n", 10), "read more with offset")
	if !strings.Contains(out, "[truncated: showing 3 of 11 lines; read more with offset]") {
		t.Errorf("truncate = %q", out)
	}
	mid := env.truncateMiddle(strings.Repeat("line\n", 50) + "ERROR at end")
	if !strings.HasSuffix(mid, "ERROR at end") || !strings.Contains(mid, "lines cut") {
		t.Errorf("middle = %q", mid)
	}
}

func TestInside(t *testing.T) {
	env := NewEnv(filepath.FromSlash("/work/proj"), 0)
	for p, want := range map[string]bool{"/work/proj": true, "/work/proj/a/b": true, "/work/project": false, "/work": false} {
		if got := env.Inside(filepath.FromSlash(p)); got != want {
			t.Errorf("Inside(%s) = %v", p, got)
		}
	}
	if got := env.Resolve("../x"); env.Inside(got) {
		t.Errorf("../x resolved inside: %s", got)
	}
}
