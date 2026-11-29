package tools

import (
	"strings"
	"testing"
)

func TestLeftoverNoteAfterHalfRename(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, "store.go", "package app\n\nconst MaxItems = 100\n\nfunc A(s []int) bool { return len(s) > MaxItems }\nfunc B(s []int) bool { return len(s) > MaxItems }\n")

	// Only the definition: the note names the two uses left.
	r := run(t, env, "edit", map[string]any{"path": "store.go", "old": "const MaxItems = 100", "new": "const MaxEntries = 100"})
	if !strings.Contains(r.Output, "Note: MaxItems still appears 2 times in store.go") {
		t.Errorf("half rename:\n%s", r.Output)
	}
	// Finishing it: no note.
	r = run(t, env, "multiedit", map[string]any{"path": "store.go", "edits": []any{
		map[string]any{"old": "MaxItems", "new": "MaxEntries", "all": true}}})
	if strings.Contains(r.Output, "Note:") {
		t.Errorf("full rename:\n%s", r.Output)
	}
}

func TestLeftoverNoteQuietForOrdinaryEdits(t *testing.T) {
	cases := [][2]string{
		{"return a + b", "return b + a"},                                   // same names
		{"if err != nil {\n\treturn err", "if err != nil {\n\treturn nil"}, // common words
		{"old line", "new line"},                                           // removed word absent afterwards
	}
	after := "package p\n\nfunc f() error {\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn b + a\n}\n"
	for _, c := range cases {
		if n := leftoverNote(after, "p.go", c[0], c[1]); n != "" {
			t.Errorf("%q -> %q: %q", c[0], c[1], n)
		}
	}
}
