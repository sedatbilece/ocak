package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// ls shows the project as an indented tree (ARAC-ADAYLARI.md C): limited
// depth, skipDirs and .gitignore respected, and a cap on lines so a large
// project costs a bounded number of tokens.

const (
	lsDefaultDepth = 3
	lsMaxDepth     = 6
	lsMaxEntries   = 250 // lines in the tree
	lsMaxPerDir    = 40  // files shown per folder; the rest are counted
)

type lsTool struct{}

func (lsTool) Name() string   { return "ls" }
func (lsTool) ReadOnly() bool { return true }

func (lsTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "ls",
		Description: "Show the folder tree, without ignored and build folders.",
		Parameters: schema(nil, map[string][2]string{
			"path":  {"string", "Folder, default ."},
			"depth": {"integer", "Levels to show, default 3"},
		}),
	}
}

func (lsTool) Describe(args map[string]any) string {
	p := str(args, "path")
	if p == "" {
		p = "."
	}
	d := "ls " + p
	if n := intArg(args, "depth", 0); n > 0 {
		d += fmt.Sprintf(" (depth %d)", n)
	}
	return d
}

type lsWalk struct {
	ctx     context.Context
	root    string
	ig      *ignorer
	maxD    int
	lines   []string
	files   int
	dirs    int
	hidden  int // entries not shown because the line cap was reached
	ignored int
}

func (lsTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	root := env.Resolve(str(args, "path"))
	st, err := os.Stat(root)
	if err != nil {
		return errorf("%s does not exist. Use glob to find the right path.", env.Rel(root))
	}
	if !st.IsDir() {
		return errorf("%s is a file; use read to see it.", env.Rel(root))
	}
	depth := intArg(args, "depth", lsDefaultDepth)
	if depth < 1 {
		depth = lsDefaultDepth
	}
	if depth > lsMaxDepth {
		depth = lsMaxDepth
	}

	// Paths are kept relative to the working directory so .gitignore files
	// above root (the project's own) apply as they do in git.
	base, start := root, ""
	if env.Inside(root) {
		base = env.Workdir
		if rel, _ := filepath.Rel(env.Workdir, root); rel != "." {
			start = filepath.ToSlash(rel)
		}
	}
	w := &lsWalk{ctx: ctx, root: base, ig: &ignorer{}, maxD: depth}
	if start != "" {
		parts := strings.Split(start, "/")
		for i := 0; i < len(parts); i++ {
			w.ig.load(base, strings.Join(parts[:i], "/"))
		}
	}
	w.walk(start, 0)
	if ctx.Err() != nil {
		return errorf("cancelled")
	}

	head := env.Rel(root)
	if head == "." {
		head = "./"
	} else if !strings.HasSuffix(head, "/") {
		head += "/"
	}
	out := head + "\n" + strings.Join(w.lines, "\n")
	if len(w.lines) == 0 {
		out = head + "\n(empty)"
	}
	var notes []string
	if w.hidden > 0 {
		notes = append(notes, fmt.Sprintf("%d more entries not shown; ls a subfolder or lower depth", w.hidden))
	}
	if w.ignored > 0 {
		notes = append(notes, fmt.Sprintf("%d ignored or build folders/files skipped", w.ignored))
	}
	if len(notes) > 0 {
		out += "\n[" + strings.Join(notes, "; ") + "]"
	}
	return Result{
		Output:  env.Truncate(out, "ls a subfolder or use a lower depth"),
		Summary: fmt.Sprintf("%s, %s", plural(w.dirs, "folder"), plural(w.files, "file")),
	}
}

// walk lists dir (relative to root, slash form) at the given level.
func (w *lsWalk) walk(dir string, level int) {
	if w.ctx.Err() != nil {
		return
	}
	w.ig.load(w.root, dir)
	entries, err := os.ReadDir(filepath.Join(w.root, filepath.FromSlash(dir)))
	if err != nil {
		w.add(level, "(unreadable)")
		return
	}
	var dirs, files []string
	for _, e := range entries {
		name := e.Name()
		rel := name
		if dir != "" {
			rel = dir + "/" + name
		}
		isDir := e.IsDir()
		if (isDir && skipDirs[name]) || w.ig.ignored(rel, isDir) {
			w.ignored++
			continue
		}
		if isDir {
			dirs = append(dirs, name)
		} else {
			files = append(files, name)
		}
	}
	sort.Strings(dirs)
	sort.Strings(files)

	for _, d := range dirs {
		w.dirs++
		rel := d
		if dir != "" {
			rel = dir + "/" + d
		}
		if level+1 >= w.maxD {
			w.add(level, d+"/ "+w.summary(rel))
			continue
		}
		if !w.add(level, d+"/") {
			w.hidden++
			continue
		}
		w.walk(rel, level+1)
	}
	for i, f := range files {
		w.files++
		if i == lsMaxPerDir {
			rest := len(files) - i
			w.files += rest - 1
			w.add(level, fmt.Sprintf("… %d more files", rest))
			return
		}
		if !w.add(level, f) {
			w.hidden++
		}
	}
}

// summary counts a folder's direct entries, for folders past the depth limit.
func (w *lsWalk) summary(rel string) string {
	entries, err := os.ReadDir(filepath.Join(w.root, filepath.FromSlash(rel)))
	if err != nil {
		return "(unreadable)"
	}
	nd, nf := 0, 0
	for _, e := range entries {
		sub := rel + "/" + e.Name()
		if (e.IsDir() && skipDirs[e.Name()]) || w.ig.ignored(sub, e.IsDir()) {
			continue
		}
		if e.IsDir() {
			nd++
		} else {
			nf++
		}
	}
	switch {
	case nd == 0 && nf == 0:
		return "(empty)"
	case nd == 0:
		return "(" + plural(nf, "file") + ")"
	case nf == 0:
		return "(" + plural(nd, "folder") + ")"
	}
	return fmt.Sprintf("(%s, %s)", plural(nd, "folder"), plural(nf, "file"))
}

// add appends a tree line; it reports false once the line cap is reached.
func (w *lsWalk) add(level int, text string) bool {
	if len(w.lines) >= lsMaxEntries {
		return false
	}
	w.lines = append(w.lines, strings.Repeat("  ", level)+text)
	return true
}
