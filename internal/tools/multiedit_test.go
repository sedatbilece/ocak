package tools

import (
	"os"
	"strings"
	"testing"
)

const goSrc = "package main\n\nfunc oldName() int {\n\treturn 1\n}\n\nfunc main() {\n\tprintln(oldName())\n}\n"

func edits(pairs ...string) []any {
	var out []any
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, map[string]any{"old": pairs[i], "new": pairs[i+1]})
	}
	return out
}

func TestMultiEditRenameInOneCall(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "main.go", goSrc)
	r := run(t, env, "multiedit", map[string]any{"path": "main.go", "edits": []any{
		map[string]any{"old": "oldName", "new": "newName", "all": true},
		map[string]any{"old": "return 1", "new": "return 2"},
	}})
	if r.IsError {
		t.Fatalf("result = %+v", r)
	}
	got, _ := os.ReadFile(p)
	want := strings.ReplaceAll(strings.ReplaceAll(goSrc, "oldName", "newName"), "return 1", "return 2")
	if string(got) != want {
		t.Errorf("file =\n%s", got)
	}
	if !strings.Contains(r.Output, "2 edits applied") || r.Summary != "2 edits, +6 -6" { // lines 3-8 changed region
		t.Errorf("output = %q, summary = %q", r.Output, r.Summary)
	}
}

func TestMultiEditAllOrNothing(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "main.go", goSrc)
	r := run(t, env, "multiedit", map[string]any{"path": "main.go", "edits": edits(
		"return 1", "return 2",
		"no such text", "x",
	)})
	if !r.IsError || !strings.Contains(r.Output, "edit 2 of 2: old text not found") ||
		!strings.Contains(r.Output, "The file was not changed; fix edit 2") {
		t.Fatalf("result = %q", r.Output)
	}
	if got, _ := os.ReadFile(p); string(got) != goSrc {
		t.Errorf("file changed:\n%s", got)
	}
}

func TestAmbiguousEditShowsTheCallToSend(t *testing.T) {
	// Run 4 of the session test: a rename sent without all, among other
	// edits, rejected again and again. The error now names the exact edit.
	env := newEnv(t)
	writeFile(t, env, "main.go", goSrc)
	r := run(t, env, "multiedit", map[string]any{"path": "main.go", "edits": edits("return 1", "return 2", "oldName", "newName")})
	want := `edit 2 of 2: old text appears 2 times in main.go. To change all of them (e.g. a rename), send this one edit: ` +
		`{"old": "oldName", "new": "newName", "all": true}.`
	if !r.IsError || !strings.Contains(r.Output, want) {
		t.Errorf("output:\n%s\nwant it to contain:\n%s", r.Output, want)
	}
	// Long or multi-line old text: the generic advice.
	writeFile(t, env, "b.txt", "a\nb\na\nb\n")
	r = run(t, env, "edit", map[string]any{"path": "b.txt", "old": "a\nb", "new": "c"})
	if !strings.Contains(r.Output, `Include more surrounding lines to make it unique, or add "all": true`) {
		t.Errorf("multi-line: %q", r.Output)
	}
}

func TestMultiEditSeesEarlierEdits(t *testing.T) {
	// The second edit matches text the first one produced.
	env := newEnv(t)
	p := writeFile(t, env, "a.txt", "one\ntwo\n")
	r := run(t, env, "multiedit", map[string]any{"path": "a.txt", "edits": edits("one", "uno", "uno\ntwo", "uno\ndos")})
	if got, _ := os.ReadFile(p); r.IsError || string(got) != "uno\ndos\n" {
		t.Errorf("result = %q, file = %q", r.Output, got)
	}
}

func TestMultiEditLooseArguments(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "main.go", goSrc)
	// Edits as a JSON string, and loose indentation (spaces for a tab).
	r := run(t, env, "multiedit", map[string]any{"path": "main.go",
		"edits": `[{"old": "func main() {\n    println(oldName())", "new": "func main() {\n    println(oldName() + 1)"}]`})
	got, _ := os.ReadFile(p)
	if r.IsError || !strings.Contains(string(got), "\tprintln(oldName() + 1)") {
		t.Errorf("result = %q, file =\n%s", r.Output, got)
	}
	// Raw tabs inside the JSON string, as qwen35-coder sent them in the eval.
	if es, err := parseEdits("[{\"old\": \"\tfmt.Println(add(2, 3))\", \"new\": \"\tfmt.Println(sum(2, 3))\"}]"); err != nil ||
		len(es) != 1 || es[0].Old != "\tfmt.Println(add(2, 3))" {
		t.Errorf("raw tab: %+v %v", es, err)
	}
	// A single object instead of a list.
	if es, err := parseEdits(map[string]any{"old": "a", "new": "b"}); err != nil || len(es) != 1 {
		t.Errorf("single object: %v %v", es, err)
	}
	for _, bad := range []any{nil, "not json", []any{}, []any{"x"}, []any{map[string]any{"old": "a"}}} {
		if _, err := parseEdits(bad); err == nil {
			t.Errorf("parseEdits(%#v) accepted", bad)
		}
	}
}

func TestMultiEditKeepsCRLF(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "w.txt", "a\r\nb\r\nc\r\n")
	run(t, env, "multiedit", map[string]any{"path": "w.txt", "edits": edits("a", "A", "c", "C")})
	if got, _ := os.ReadFile(p); string(got) != "A\r\nb\r\nC\r\n" {
		t.Errorf("file = %q", got)
	}
}

func TestMultiEditPreviewShowsEachHunk(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, "main.go", goSrc)
	args := map[string]any{"path": "main.go", "edits": edits("return 1", "return 2", "println(oldName())", "println(0)")}
	pv := multiEditTool{}.Preview(env, args)
	if strings.Count(pv, "@@") != 4 || !strings.Contains(pv, "+ \treturn 2") || !strings.Contains(pv, "+ \tprintln(0)") {
		t.Errorf("preview:\n%s", pv)
	}
	if d := (multiEditTool{}).Describe(args); d != "multiedit main.go (2 edits)" {
		t.Errorf("describe = %q", d)
	}
}
