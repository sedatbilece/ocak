package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

const (
	readDefaultLimit = 200
	maxLineChars     = 500
)

// --- read -------------------------------------------------------------------

type readTool struct{}

func (readTool) Name() string   { return "read" }
func (readTool) ReadOnly() bool { return true }

func (readTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "read",
		Description: "Read a file with line numbers, 200 lines at a time.",
		Parameters: schema([]string{"path"}, map[string][2]string{
			"path":   {"string", "File or directory path"},
			"offset": {"integer", "First line, 1-based"},
			"limit":  {"integer", "Number of lines"},
		}),
	}
}

func (readTool) Describe(args map[string]any) string {
	d := "read " + str(args, "path")
	if off := intArg(args, "offset", 0); off > 1 {
		d += fmt.Sprintf(" (from line %d)", off)
	}
	return d
}

func (readTool) Run(_ context.Context, env *Env, args map[string]any) Result {
	p := env.PathArg(args)
	if p == "" {
		return errorf("read needs a path, e.g. {\"path\": \"main.go\"}")
	}
	st, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return errorf("%s does not exist. Use glob to find the right path.", env.Rel(p))
	}
	if err != nil {
		return errorf("%v", err)
	}
	if st.IsDir() {
		return listDir(env, p)
	}
	text, _, isText, err := readText(p)
	if err != nil {
		return errorf("%v", err)
	}
	if !isText {
		return errorf("%s is a binary file (%d bytes) and cannot be shown.", env.Rel(p), st.Size())
	}
	env.markRead(p)

	lines := splitLines(text)
	offset := intArg(args, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	limit := intArg(args, "limit", readDefaultLimit)
	if limit < 1 {
		limit = readDefaultLimit
	}
	if len(lines) == 0 {
		return Result{Output: "(empty file)", Summary: "empty file"}
	}
	if offset > len(lines) {
		return errorf("offset %d is past the end; %s has %d lines.", offset, env.Rel(p), len(lines))
	}
	end := offset - 1 + limit
	if end > len(lines) {
		end = len(lines)
	}
	var b strings.Builder
	for i := offset - 1; i < end; i++ {
		l := lines[i]
		if len(l) > maxLineChars {
			l = l[:maxLineChars] + "…"
		}
		fmt.Fprintf(&b, "%d\t%s\n", i+1, l)
	}
	if end < len(lines) {
		fmt.Fprintf(&b, "[lines %d-%d of %d; use offset=%d to read more]", offset, end, len(lines), end+1)
	}
	out := env.Truncate(strings.TrimRight(b.String(), "\n"), "use offset and limit to read a smaller range")
	return Result{Output: out, Summary: fmt.Sprintf("lines %d-%d of %d", offset, end, len(lines))}
}

func listDir(env *Env, dir string) Result {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errorf("%v", err)
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() {
			n += "/"
		}
		names = append(names, n)
	}
	sort.Strings(names)
	out := strings.Join(names, "\n")
	if out == "" {
		out = "(empty directory)"
	}
	return Result{Output: env.Truncate(out, "use glob to narrow down"), Summary: plural(len(names), "entry")}
}

// splitLines splits text into lines, dropping \r and a final empty line.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// --- write ------------------------------------------------------------------

type writeTool struct{}

func (writeTool) Name() string   { return "write" }
func (writeTool) ReadOnly() bool { return false }

func (writeTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "write",
		Description: "Create a file or replace all of it. Read an existing file first.",
		Parameters: schema([]string{"path", "content"}, map[string][2]string{
			"path":    {"string", "File path"},
			"content": {"string", "Full file content"},
		}),
	}
}

func (writeTool) Describe(args map[string]any) string {
	return fmt.Sprintf("write %s (%s)", str(args, "path"), plural(len(splitLines(str(args, "content"))), "line"))
}

func (writeTool) Preview(env *Env, args map[string]any) string {
	p := env.PathArg(args)
	old, _, _, _ := readText(p)
	return diffPreview(old, str(args, "content"))
}

func (writeTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := env.PathArg(args)
	if p == "" {
		return errorf("write needs a path and content")
	}
	if _, ok := args["content"]; !ok {
		return errorf("write needs content (the full file text)")
	}
	exists := fileExists(p)
	if exists && !env.wasRead(p) {
		return errorf("%s already exists. Read it first, then use edit for changes or write the full new content.", env.Rel(p))
	}
	content := str(args, "content")
	oldLines, oldText := -1, ""
	if old, _, _, err := readText(p); err == nil {
		oldLines, oldText = lineCount(old), strings.ReplaceAll(old, "\r\n", "\n")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return errorf("%v", err)
	}
	if err := writeKeepingEOL(p, content); err != nil {
		return errorf("%v", err)
	}
	env.markRead(p)
	verb := "created"
	if exists {
		verb = "overwrote"
	}
	n := len(splitLines(content))
	out := fmt.Sprintf("%s %s (%s)", verb, env.Rel(p), plural(n, "line"))
	sum := fmt.Sprintf("%s, %s", verb, plural(n, "line"))
	if oldLines >= 0 {
		out = fmt.Sprintf("%s %s (%s, was %d)", verb, env.Rel(p), plural(n, "line"), oldLines)
		sum = fmt.Sprintf("%s, %d → %s", verb, oldLines, plural(n, "line"))
	}
	if oldLines >= 20 && n*2 < oldLines {
		out += "\nNote: most of the old content is gone. If you meant to change only part of the file, " +
			"write the full content again or use edit."
	}
	return env.afterEdit(ctx, p, Result{Output: out, Summary: sum,
		Diff: diffLimited(oldText, strings.ReplaceAll(content, "\r\n", "\n"), resultDiffMaxLines)})
}

// writeKeepingEOL writes content, keeping the existing file's line endings
// (CRLF) and encoding (UTF-16, UTF-8 with BOM). New files are UTF-8.
func writeKeepingEOL(p, content string) error {
	enc := encUTF8
	if old, oldEnc, _, err := readText(p); err == nil {
		enc = oldEnc
		if strings.Contains(old, "\r\n") {
			content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\n", "\r\n")
		}
	}
	return os.WriteFile(p, encodeText(content, enc), 0o644)
}

// --- edit -------------------------------------------------------------------

type editTool struct{}

func (editTool) Name() string   { return "edit" }
func (editTool) ReadOnly() bool { return false }

func (editTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "edit",
		Description: "Replace text in a file. old must match exactly, indentation included, and be unique.",
		Parameters: schema([]string{"path", "old", "new"}, map[string][2]string{
			"path": {"string", "File path"},
			"old":  {"string", "Text to replace"},
			"new":  {"string", "Replacement"},
			"all":  {"boolean", "Replace every match"},
		}),
	}
}

func (editTool) Describe(args map[string]any) string { return "edit " + str(args, "path") }

// loadEditable reads the file an edit call names, with LF line endings.
func loadEditable(env *Env, args map[string]any, tool string) (path, text string, res *Result) {
	p := env.PathArg(args)
	fail := func(r Result) (string, string, *Result) { return p, "", &r }
	if p == "" {
		if tool == "multiedit" {
			return fail(errorf("multiedit needs path and edits"))
		}
		return fail(errorf("edit needs path, old and new"))
	}
	raw, _, isText, err := readText(p)
	if errors.Is(err, os.ErrNotExist) {
		return fail(errorf("%s does not exist. Use write to create a new file.", env.Rel(p)))
	}
	if err != nil {
		return fail(errorf("%v", err))
	}
	if !isText {
		return fail(errorf("%s is a binary file and cannot be edited.", env.Rel(p)))
	}
	return p, strings.ReplaceAll(raw, "\r\n", "\n"), nil
}

// apply computes the edited file content without writing it.
func (editTool) apply(env *Env, args map[string]any) (path, before, after string, res *Result) {
	p, text, res := loadEditable(env, args, "edit")
	if res != nil {
		return p, "", "", res
	}
	after, res = replaceIn(text, str(args, "old"), str(args, "new"), boolArg(args, "all"), env.Rel(p))
	if res != nil {
		return p, "", "", res
	}
	return p, text, after, nil
}

// replaceIn applies one old -> new replacement to text (LF line endings):
// exact match first, then without read's line numbers, then the loose
// whitespace match of fuzzy.go. rel names the file in error messages.
func replaceIn(text, old, repl string, all bool, rel string) (string, *Result) {
	fail := func(r Result) (string, *Result) { return "", &r }
	old = strings.ReplaceAll(old, "\r\n", "\n")
	repl = strings.ReplaceAll(repl, "\r\n", "\n")
	if old == "" {
		return fail(errorf("old is empty. Give the exact text to replace; use write to create a file."))
	}
	if old == repl {
		return fail(errorf("old and new are the same, so nothing would change. Put the corrected text in new."))
	}
	count := strings.Count(text, old)
	if count == 0 {
		// Line numbers copied from read output: drop them from old and new.
		if o, ok := stripLineNumbers(old); ok {
			old = o
			repl, _ = stripLineNumbers(repl)
			count = strings.Count(text, old)
		}
	}
	if count == 0 {
		// Loose matching applies a single match only, even with all=true:
		// several loose matches are too uncertain to change at once.
		start, end, indents, n := fuzzyMatch(text, old)
		switch {
		case n == 1:
			// The match covers whole lines without the final newline.
			if strings.HasSuffix(old, "\n") {
				repl = strings.TrimSuffix(repl, "\n")
			}
			return text[:start] + reindent(repl, indents) + text[end:], nil
		case n > 1:
			return fail(errorf("old text (ignoring whitespace) matches %d places in %s. Include more surrounding lines to make it unique.", n, rel))
		}
	}
	switch {
	case count == 0:
		return fail(errorf("old text not found in %s. Read the file and copy the lines to change exactly, without line numbers.", rel))
	case count > 1 && !all:
		return fail(errorf("%s", manyMatches(old, repl, count, rel)))
	}
	if all {
		return strings.ReplaceAll(text, old, repl), nil
	}
	return strings.Replace(text, old, repl, 1), nil
}

// manyMatches explains an ambiguous old. A short single-line old (usually a
// name being renamed) gets the exact edit to send, since small models read
// "set all=true" and then send the same call again.
func manyMatches(old, repl string, count int, rel string) string {
	if !strings.Contains(old, "\n") && len(old) <= 60 && !strings.Contains(repl, "\n") && len(repl) <= 60 {
		o, _ := json.Marshal(old)
		n, _ := json.Marshal(repl)
		return fmt.Sprintf("old text appears %d times in %s. To change all of them (e.g. a rename), send this one edit: "+
			`{"old": %s, "new": %s, "all": true}. To change only one, include more surrounding lines to make it unique.`,
			count, rel, o, n)
	}
	return fmt.Sprintf("old text appears %d times in %s. Include more surrounding lines to make it unique, "+
		`or add "all": true to change every one.`, count, rel)
}

func (t editTool) Preview(env *Env, args map[string]any) string {
	_, before, after, res := t.apply(env, args)
	if res != nil {
		return ""
	}
	return diffPreview(before, after)
}

func (t editTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p, before, after, res := t.apply(env, args)
	if res != nil {
		return *res
	}
	if r := writeVerified(env, p, after); r != nil {
		return *r
	}
	added, removed := lineDelta(before, after)
	return env.afterEdit(ctx, p, Result{
		Output: fmt.Sprintf("edited %s (+%d -%d lines)", env.Rel(p), added, removed) +
			leftoverNote(after, env.Rel(p), str(args, "old"), str(args, "new")),
		Summary: fmt.Sprintf("+%d -%d", added, removed),
		Diff:    diffLimited(before, after, resultDiffMaxLines),
	})
}

// writeVerified writes after (LF endings) to p and reads it back to check
// the change landed (PLAN.md L6).
func writeVerified(env *Env, p, after string) *Result {
	if err := writeKeepingEOL(p, after); err != nil {
		r := errorf("%v", err)
		return &r
	}
	written, _, _, err := readText(p)
	if err != nil || strings.ReplaceAll(written, "\r\n", "\n") != after {
		r := errorf("the edit was written but %s does not contain it afterwards; read the file and check.", env.Rel(p))
		return &r
	}
	env.markRead(p)
	return nil
}
