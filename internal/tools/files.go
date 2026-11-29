package tools

import (
	"context"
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
		Description: "Read a text file with line numbers (200 lines by default), or list a directory.",
		Parameters: schema([]string{"path"}, map[string][2]string{
			"path":   {"string", "File or directory path"},
			"offset": {"integer", "First line to read, 1-based"},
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
		Description: "Create a file or replace its whole content. For an existing file, read it first; prefer edit for small changes.",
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

func (writeTool) Run(_ context.Context, env *Env, args map[string]any) Result {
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
	return Result{Output: fmt.Sprintf("%s %s (%s)", verb, env.Rel(p), plural(n, "line")),
		Summary: fmt.Sprintf("%s, %s", verb, plural(n, "line"))}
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
		Description: "Replace exact text in a file. old must match the file exactly (including indentation) and be unique; copy it from read output without the line numbers.",
		Parameters: schema([]string{"path", "old", "new"}, map[string][2]string{
			"path": {"string", "File path"},
			"old":  {"string", "Exact text to replace"},
			"new":  {"string", "Replacement text"},
			"all":  {"boolean", "Replace every occurrence"},
		}),
	}
}

func (editTool) Describe(args map[string]any) string { return "edit " + str(args, "path") }

// apply computes the edited file content without writing it.
func (editTool) apply(env *Env, args map[string]any) (path, before, after string, res *Result) {
	p := env.PathArg(args)
	fail := func(r Result) (string, string, string, *Result) { return p, "", "", &r }
	if p == "" {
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
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	old := strings.ReplaceAll(str(args, "old"), "\r\n", "\n")
	repl := strings.ReplaceAll(str(args, "new"), "\r\n", "\n")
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
			return p, text, text[:start] + reindent(repl, indents) + text[end:], nil
		case n > 1:
			return fail(errorf("old text (ignoring whitespace) matches %d places in %s. Include more surrounding lines to make it unique.", n, env.Rel(p)))
		}
	}
	switch {
	case count == 0:
		return fail(errorf("old text not found in %s. Read the file and copy the lines to change exactly, without line numbers.", env.Rel(p)))
	case count > 1 && !boolArg(args, "all"):
		return fail(errorf("old text appears %d times in %s. Include more surrounding lines to make it unique, or set all=true.", count, env.Rel(p)))
	}
	if boolArg(args, "all") {
		return p, text, strings.ReplaceAll(text, old, repl), nil
	}
	return p, text, strings.Replace(text, old, repl, 1), nil
}

func (t editTool) Preview(env *Env, args map[string]any) string {
	_, before, after, res := t.apply(env, args)
	if res != nil {
		return ""
	}
	return diffPreview(before, after)
}

func (t editTool) Run(_ context.Context, env *Env, args map[string]any) Result {
	p, before, after, res := t.apply(env, args)
	if res != nil {
		return *res
	}
	if err := writeKeepingEOL(p, after); err != nil {
		return errorf("%v", err)
	}
	// Verify the change landed (PLAN.md L6).
	written, _, _, err := readText(p)
	if err != nil || strings.ReplaceAll(written, "\r\n", "\n") != after {
		return errorf("the edit was written but %s does not contain it afterwards; read the file and check.", env.Rel(p))
	}
	env.markRead(p)
	added, removed := lineDelta(before, after)
	return Result{
		Output:  fmt.Sprintf("edited %s (+%d -%d lines)", env.Rel(p), added, removed),
		Summary: fmt.Sprintf("+%d -%d", added, removed),
	}
}
