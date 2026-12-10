// Package tools implements the agent's tools (read, ls, symbols, write, edit, multiedit, bash, grep,
// glob, todo). Descriptions are kept short because on the local side the system
// prompt plus all tool definitions must fit in 2,000 tokens (PLAN.md L2).
// Error messages are instructive: they say what to do next (PLAN.md L6).
package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/sedatbilece/ocak/internal/provider"
)

// Tool is one capability offered to the model.
type Tool interface {
	Name() string
	Spec() provider.ToolSpec
	// ReadOnly tools are allowed in plan mode and never need permission
	// inside the working directory.
	ReadOnly() bool
	// Describe returns a one-line summary of a call for the UI and the
	// permission dialog, e.g. "read internal/tui/model.go (1-200)".
	Describe(args map[string]any) string
	Run(ctx context.Context, env *Env, args map[string]any) Result
}

// Previewer is implemented by tools that can show what a call will change
// (a diff for edit/write) before permission is asked.
type Previewer interface {
	Preview(env *Env, args map[string]any) string
}

// Result is a tool's output. Error results are sent to the model too, so it
// can correct itself.
type Result struct {
	Output  string
	IsError bool
	// Summary is a short line for the UI, e.g. "200 lines" or "exit 1".
	Summary string
	// Diff is the change a file tool made, for the UI only (diffPreview
	// format); it is not sent to the model.
	Diff string
}

func errorf(format string, a ...any) Result {
	msg := fmt.Sprintf(format, a...)
	return Result{Output: "Error: " + msg, IsError: true, Summary: firstLine(msg)}
}

// Env is the per-session state tools share.
type Env struct {
	Workdir string
	// OutputLimit is the maximum tool output in tokens (estimated as chars/4).
	OutputLimit int
	// CheckEdits runs a quick language check after edit, multiedit and
	// write and appends its problems to the result (check.go).
	CheckEdits bool
	// PDFBrowser is the browser the pdf tool prints with (general.pdf_browser);
	// empty means find Edge, Chrome or Chromium.
	PDFBrowser string

	mu   sync.Mutex
	read  map[string]string // lower-cased path -> path of files read this session (write requires it for existing files)
	todos []TodoItem        // the model's step list (todo tool)
	jobs  *jobTable         // background bash jobs (jobs.go)

	realWD, realWDFor string // Workdir with links resolved, and the Workdir it was computed for
}

// NewEnv returns an environment rooted at workdir.
func NewEnv(workdir string, outputLimit int) *Env {
	if outputLimit <= 0 {
		outputLimit = 2000
	}
	return &Env{Workdir: workdir, OutputLimit: outputLimit, read: map[string]string{}}
}

func (e *Env) markRead(abs string) {
	e.mu.Lock()
	e.read[strings.ToLower(abs)] = abs
	e.mu.Unlock()
}

func (e *Env) wasRead(abs string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.read[strings.ToLower(abs)] != ""
}

// readFiles returns the files read or written this session.
func (e *Env) readFiles() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, 0, len(e.read))
	for _, p := range e.read {
		out = append(out, p)
	}
	return out
}

// Resolve turns a model-supplied path into an absolute, cleaned path.
// Relative paths are relative to the working directory.
func (e *Env) Resolve(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		p = "."
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(e.Workdir, p)
	}
	return filepath.Clean(p)
}

// Inside reports whether abs is inside the working directory: as written,
// after resolving links, and not a hard link (see Escape).
func (e *Env) Inside(abs string) bool {
	return e.Escape(abs) == ""
}

// Escape is "" when abs is inside the working directory, otherwise how it
// leaves it, for permission messages. A path spelled inside the project can
// still lead out through a junction or symlink, and a hard link is the same
// file as one that may be elsewhere.
func (e *Env) Escape(abs string) string {
	if !within(e.Workdir, abs) {
		return "outside the working directory"
	}
	if real := RealPath(abs); !within(e.realWorkdir(), real) {
		return "outside the working directory (through a link to " + real + ")"
	}
	if hardLinked(abs) {
		return "a hard link (the same file may also be outside the working directory)"
	}
	return ""
}

// realWorkdir is the working directory with its own links resolved,
// computed once per Workdir value.
func (e *Env) realWorkdir() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.realWD == "" || e.realWDFor != e.Workdir {
		e.realWD, e.realWDFor = RealPath(e.Workdir), e.Workdir
	}
	return e.realWD
}

// Rel returns abs relative to the working directory when it is spelled
// inside it, for display.
func (e *Env) Rel(abs string) string {
	if within(e.Workdir, abs) {
		if rel, err := filepath.Rel(e.Workdir, abs); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return abs
}

// PathArg returns the resolved "path" argument of a call, or "" if absent.
func (e *Env) PathArg(args map[string]any) string {
	p := str(args, "path")
	if p == "" {
		return ""
	}
	return e.Resolve(p)
}

// Truncate cuts output to the token limit on a line boundary and says what
// was cut and how to get the rest.
func (e *Env) Truncate(out, hint string) string {
	maxChars := e.OutputLimit * 4
	if len(out) <= maxChars {
		return out
	}
	lines := strings.Split(out, "\n")
	var b strings.Builder
	n := 0
	for _, l := range lines {
		if b.Len()+len(l)+1 > maxChars {
			break
		}
		b.WriteString(l)
		b.WriteByte('\n')
		n++
	}
	if n == 0 { // one huge line
		cut := maxChars
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		b.WriteString(out[:cut])
		b.WriteByte('\n')
		n = 1
	}
	fmt.Fprintf(&b, "[truncated: showing %d of %d lines", n, len(lines))
	if hint != "" {
		b.WriteString("; " + hint)
	}
	b.WriteString("]")
	return b.String()
}

// --- registry ---------------------------------------------------------------

// All returns every implemented tool, keyed by name.
func All() map[string]Tool {
	ts := []Tool{readTool{}, writeTool{}, editTool{}, bashTool{}, grepTool{}, globTool{}, todoTool{}, multiEditTool{}, lsTool{}, symbolsTool{}, webfetchTool{}, pdfTool{}}
	m := make(map[string]Tool, len(ts))
	for _, t := range ts {
		m[t.Name()] = t
	}
	return m
}

// Select returns the enabled tools in a stable order. Unknown names (tools
// from later stages such as webfetch) are skipped. readOnly limits the set to
// tools allowed in plan mode.
func Select(names []string, readOnly bool) []Tool {
	all := All()
	var out []Tool
	seen := map[string]bool{}
	for _, n := range names {
		t, ok := all[n]
		if !ok || seen[n] || (readOnly && !t.ReadOnly()) {
			continue
		}
		seen[n] = true
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return order(out[i].Name()) < order(out[j].Name()) })
	return out
}

func order(name string) int {
	for i, n := range []string{"read", "ls", "symbols", "grep", "glob", "edit", "multiedit", "write", "pdf", "bash", "webfetch", "todo"} {
		if n == name {
			return i
		}
	}
	return 99
}

// Specs returns the tool specs to send to the model.
func Specs(ts []Tool) []provider.ToolSpec {
	out := make([]provider.ToolSpec, len(ts))
	for i, t := range ts {
		out[i] = t.Spec()
	}
	return out
}

// --- argument helpers -------------------------------------------------------

func str(args map[string]any, key string) string {
	switch v := args[key].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// intArg reads an integer argument; small models sometimes send numbers as strings.
func intArg(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n); err == nil {
			return n
		}
	}
	return def
}

func boolArg(args map[string]any, key string) bool {
	switch v := args[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return false
}

// schema builds a JSON Schema object. props maps name -> [type, description].
func schema(required []string, props map[string][2]string) map[string]any {
	if required == nil {
		required = []string{} // [] in JSON, not null
	}
	p := map[string]any{}
	for name, td := range props {
		p[name] = map[string]any{"type": td[0], "description": td[1]}
	}
	return map[string]any{"type": "object", "properties": p, "required": required}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 100 {
		s = s[:100] + "…"
	}
	return s
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
