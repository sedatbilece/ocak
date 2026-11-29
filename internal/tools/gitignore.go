package tools

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// A small .gitignore matcher for ls: comments, blank lines, ! negation,
// trailing / (directories only), leading or inner / (anchored to the
// .gitignore's folder) and ** are supported. As in git, a file inside an
// ignored directory cannot be re-included, because the directory is skipped.

type ignoreRule struct {
	base     string // folder of the .gitignore, slash-separated, "" for the root
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

type ignorer struct{ rules []ignoreRule }

// load reads dir/.gitignore (dir is relative to the walk root, slash form)
// and adds its rules. Missing files are fine.
func (ig *ignorer) load(root, dir string) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), ".gitignore"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, " \t")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r := ignoreRule{base: dir}
		if strings.HasPrefix(line, "!") {
			r.negate, line = true, line[1:]
		}
		line = strings.TrimPrefix(line, `\`) // \# and \! escape a leading character
		if strings.HasSuffix(line, "/") {
			r.dirOnly, line = true, strings.TrimRight(line, "/")
		}
		if strings.Contains(line, "/") {
			r.anchored, line = true, strings.TrimPrefix(line, "/")
		}
		if line == "" {
			continue
		}
		r.pattern = line
		ig.rules = append(ig.rules, r)
	}
}

// ignored reports whether rel (slash form, relative to the walk root) is
// ignored. The last matching rule wins.
func (ig *ignorer) ignored(rel string, isDir bool) bool {
	out := false
	for _, r := range ig.rules {
		if r.dirOnly && !isDir {
			continue
		}
		sub := rel
		if r.base != "" {
			if !strings.HasPrefix(rel, r.base+"/") {
				continue
			}
			sub = rel[len(r.base)+1:]
		}
		var ok bool
		if r.anchored {
			ok, _ = doublestar.Match(r.pattern, sub)
		} else {
			ok, _ = doublestar.Match(r.pattern, path.Base(sub))
		}
		if ok {
			out = !r.negate
		}
	}
	return out
}
