package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Automatic check after edit, multiedit and write (ARAC-ADAYLARI.md E): a
// fast, language-specific check runs on the changed file and its problems
// are appended to the tool result, so a broken edit is reported in the same
// turn instead of at the next build. Checks that are missing (no go, no
// python on PATH) are skipped silently.

const (
	checkTimeout  = 45 * time.Second
	checkMaxLines = 30
)

// checker runs one check. It returns the tool name for the message, the
// problems found ("" when clean) and whether the check ran at all.
type checker func(ctx context.Context, env *Env, path string) (name, problems string, ran bool)

func checkerFor(path string) checker {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return checkGo
	case ".py":
		return checkPython
	case ".js", ".mjs", ".cjs":
		return checkNode
	case ".json":
		return checkJSON
	}
	return nil
}

// afterEdit appends check results to a successful edit result.
func (e *Env) afterEdit(ctx context.Context, path string, res Result) Result {
	if !e.CheckEdits || res.IsError {
		return res
	}
	c := checkerFor(path)
	if c == nil {
		return res
	}
	name, problems, ran := c(ctx, e, path)
	if !ran || ctx.Err() != nil {
		return res
	}
	if problems == "" {
		res.Output += fmt.Sprintf("\n%s: no problems.", name)
		return res
	}
	lines := strings.Split(problems, "\n")
	if len(lines) > checkMaxLines {
		lines = append(lines[:checkMaxLines], fmt.Sprintf("[… %d more lines]", len(lines)-checkMaxLines))
	}
	res.Output += fmt.Sprintf("\n%s found problems; fix them before going on:\n%s", name, strings.Join(lines, "\n"))
	res.Summary += " · " + name + ": " + plural(len(lines), "problem line")
	return res
}

// runCheck runs a check command with a timeout and returns its combined
// output. ok is false when the program is not installed or timed out.
func runCheck(ctx context.Context, dir, prog string, args ...string) (out string, failed, ok bool) {
	if _, err := exec.LookPath(prog); err != nil {
		return "", false, false
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, prog, args...)
	cmd.Dir = dir
	cmd.Env = filteredEnv(os.Environ())
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", false, false
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return "", false, false
	}
	return strings.TrimSpace(strings.ReplaceAll(b.String(), "\r\n", "\n")), err != nil, true
}

// checkGo runs go vet on the file's package (it type-checks, so it catches
// compile errors such as a half-done rename). Outside a module it vets the
// folder's .go files as a file list; if they import packages that cannot be
// found without a module, it falls back to gofmt -e (syntax only). Paths in
// the output are made relative to the working directory.
func checkGo(ctx context.Context, env *Env, path string) (string, string, bool) {
	dir := filepath.Dir(path)
	args := []string{"vet", "."}
	if moduleRoot(dir) == "" {
		args = append([]string{"vet"}, goFiles(dir)...)
	}
	if len(args) > 1 {
		out, failed, ok := runCheck(ctx, dir, "go", args...)
		if ok && !(failed && args[1] != "." && missingImport(out)) {
			if !failed {
				return "go vet", "", true
			}
			return "go vet", cleanGoOutput(env, dir, out), true
		}
	}
	out, failed, ok := runCheck(ctx, dir, "gofmt", "-e", "-l", path)
	if !ok {
		return "", "", false
	}
	if !failed {
		return "gofmt", "", true // -l may print the name of an unformatted file: not an error
	}
	return "gofmt", cleanGoOutput(env, dir, out), true
}

// goFiles lists the non-test .go files directly in dir, by name.
func goFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			out = append(out, n)
		}
	}
	return out
}

// missingImport reports go output that failed only because an import cannot
// be resolved without a module (not a problem the edit caused).
func missingImport(out string) bool {
	return strings.Contains(out, "is not in std") || strings.Contains(out, "cannot find package") ||
		strings.Contains(out, "no required module provides package") || strings.Contains(out, "go.mod file not found")
}

// cleanGoOutput drops go's "# package" headers and makes paths relative to
// the working directory.
func cleanGoOutput(env *Env, dir, out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "# ") || strings.TrimSpace(l) == "" {
			continue
		}
		// "vet: ./x.go:3:1: msg", "vet.exe: .\x.go:3:1: msg" (Windows),
		// "./x.go:3:1: msg" or "C:\abs\x.go:3:1: msg".
		l = vetPrefixRe.ReplaceAllString(l, "")
		if i := strings.Index(l, ".go:"); i > 0 && !strings.ContainsAny(l[:i], " \t") {
			file := l[:i+3]
			if !filepath.IsAbs(file) {
				file = filepath.Join(dir, file)
			}
			l = env.Rel(file) + l[i+3:]
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n")
}

var vetPrefixRe = regexp.MustCompile(`^(?:vet(?:\.exe)?:\s*)?(?:\.[/\\])?`)

// moduleRoot returns the folder holding go.mod at or above dir, or "".
func moduleRoot(dir string) string {
	for d := dir; ; {
		if fileExists(filepath.Join(d, "go.mod")) {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}

func checkPython(ctx context.Context, env *Env, path string) (string, string, bool) {
	for _, py := range []string{"python", "python3"} {
		out, failed, ok := runCheck(ctx, env.Workdir, py, "-m", "py_compile", path)
		if !ok {
			continue
		}
		if !failed {
			return "python syntax check", "", true
		}
		return "python syntax check", strings.ReplaceAll(out, env.Workdir+string(filepath.Separator), ""), true
	}
	return "", "", false
}

func checkNode(ctx context.Context, env *Env, path string) (string, string, bool) {
	out, failed, ok := runCheck(ctx, env.Workdir, "node", "--check", path)
	if !ok {
		return "", "", false
	}
	if !failed {
		return "node --check", "", true
	}
	return "node --check", strings.ReplaceAll(out, env.Workdir+string(filepath.Separator), ""), true
}

// checkJSON parses the file; no external program needed.
func checkJSON(_ context.Context, env *Env, path string) (string, string, bool) {
	text, _, isText, err := readText(path)
	if err != nil || !isText {
		return "", "", false
	}
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		msg := err.Error()
		var se *json.SyntaxError
		if errors.As(err, &se) {
			line := strings.Count(text[:min(int(se.Offset), len(text))], "\n") + 1
			msg = fmt.Sprintf("%s:%d: %s", env.Rel(path), line, se.Error())
		}
		return "JSON check", msg, true
	}
	return "JSON check", "", true
}
