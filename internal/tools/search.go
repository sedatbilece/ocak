package tools

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/sedatbilece/ocak/internal/provider"
)

const (
	grepMaxMatches = 100
	globMaxFiles   = 200
	grepMaxFile    = 1 << 20 // skip files over 1 MB
	grepLineChars  = 200
)

// skipDirs are never searched: VCS data, dependencies and build output.
var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, "node_modules": true, "bin": true, "obj": true,
	"dist": true, "build": true, ".venv": true, "venv": true, "__pycache__": true,
	".idea": true, ".vscode": true, ".next": true, "target": true,
}

// walkFiles calls fn for every regular file under root, skipping skipDirs.
func walkFiles(ctx context.Context, root string, fn func(path string, d fs.DirEntry) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return nil // unreadable entry: skip it
		}
		if d.IsDir() {
			if p != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return fn(p, d)
	})
}

var errStop = fmt.Errorf("stop")

// --- grep -------------------------------------------------------------------

type grepTool struct{}

func (grepTool) Name() string   { return "grep" }
func (grepTool) ReadOnly() bool { return true }

func (grepTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "grep",
		Description: "Search file contents with a regular expression. Returns file:line: text.",
		Parameters: schema([]string{"pattern"}, map[string][2]string{
			"pattern": {"string", "Regular expression"},
			"path":    {"string", "Directory or file, default ."},
			"include": {"string", "File name filter, e.g. *.go"},
		}),
	}
}

func (grepTool) Describe(args map[string]any) string {
	d := "grep " + str(args, "pattern")
	if inc := str(args, "include"); inc != "" {
		d += " in " + inc
	}
	return d
}

func (grepTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	pattern := str(args, "pattern")
	if pattern == "" {
		return errorf("grep needs a pattern")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return errorf("invalid regular expression %q: %v. Escape special characters like ( ) . with a backslash.", pattern, err)
	}
	root := env.Resolve(str(args, "path"))
	if _, err := os.Stat(root); err != nil {
		return errorf("%s does not exist", env.Rel(root))
	}
	include := str(args, "include")

	var matches []string
	files := 0
	search := func(p string) {
		data, err := os.ReadFile(p)
		if err != nil || isBinary(data) {
			return
		}
		found := false
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 64*1024), grepMaxFile)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if !re.MatchString(line) {
				continue
			}
			found = true
			line = strings.TrimSpace(line)
			if len(line) > grepLineChars {
				line = line[:grepLineChars] + "…"
			}
			matches = append(matches, fmt.Sprintf("%s:%d: %s", env.Rel(p), n, line))
			if len(matches) > grepMaxMatches {
				return
			}
		}
		if found {
			files++
		}
	}

	if st, _ := os.Stat(root); st != nil && !st.IsDir() {
		search(root)
	} else {
		err = walkFiles(ctx, root, func(p string, d fs.DirEntry) error {
			if include != "" {
				if ok, _ := doublestar.Match(include, d.Name()); !ok {
					return nil
				}
			}
			if info, err := d.Info(); err != nil || info.Size() > grepMaxFile {
				return nil
			}
			search(p)
			if len(matches) > grepMaxMatches {
				return errStop
			}
			return nil
		})
		if err != nil && err != errStop {
			return errorf("%v", err)
		}
	}

	if len(matches) == 0 {
		return Result{Output: "no matches", Summary: "no matches"}
	}
	more := ""
	if len(matches) > grepMaxMatches {
		matches = matches[:grepMaxMatches]
		more = fmt.Sprintf("\n[first %d matches shown; narrow the pattern, path or include]", grepMaxMatches)
	}
	out := env.Truncate(strings.Join(matches, "\n")+more, "narrow the pattern, path or include")
	return Result{Output: out, Summary: plural(len(matches), "match")}
}

// HasRipgrep reports whether rg is on PATH (shown by /doctor later).
func HasRipgrep() bool {
	_, err := exec.LookPath("rg")
	return err == nil
}

// --- glob -------------------------------------------------------------------

type globTool struct{}

func (globTool) Name() string   { return "glob" }
func (globTool) ReadOnly() bool { return true }

func (globTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "glob",
		Description: "Find files by name pattern, e.g. **/*.go or src/*.ts. A pattern without / matches file names in all folders. To find text inside files, use grep.",
		Parameters: schema([]string{"pattern"}, map[string][2]string{
			"pattern": {"string", "Glob pattern"},
			"path":    {"string", "Base directory, default ."},
		}),
	}
}

func (globTool) Describe(args map[string]any) string { return "glob " + str(args, "pattern") }

func (globTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	pattern := filepath.ToSlash(strings.TrimSpace(str(args, "pattern")))
	if pattern == "" {
		return errorf("glob needs a pattern, e.g. **/*.go")
	}
	if !doublestar.ValidatePattern(pattern) {
		return errorf("invalid glob pattern %q", pattern)
	}
	root := env.Resolve(str(args, "path"))
	nameOnly := !strings.Contains(pattern, "/")

	var found []string
	err := walkFiles(ctx, root, func(p string, d fs.DirEntry) error {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		subject := filepath.ToSlash(rel)
		if nameOnly {
			subject = d.Name()
		}
		if ok, _ := doublestar.Match(pattern, subject); ok {
			found = append(found, env.Rel(p))
			if len(found) > globMaxFiles {
				return errStop
			}
		}
		return nil
	})
	if err != nil && err != errStop {
		return errorf("%v", err)
	}
	if len(found) == 0 {
		return Result{Output: "no files found", Summary: "no files"}
	}
	sort.Strings(found)
	more := ""
	if len(found) > globMaxFiles {
		found = found[:globMaxFiles]
		more = fmt.Sprintf("\n[first %d files shown; use a narrower pattern]", globMaxFiles)
	}
	return Result{Output: env.Truncate(strings.Join(found, "\n")+more, "use a narrower pattern"),
		Summary: plural(len(found), "file")}
}
