package tools

import (
	"os"
	"path/filepath"
	"strings"
)

// The working-directory boundary must hold for the file a path really
// names, not for how it is spelled: project\link\x is outside when link is
// a junction or symlink to another folder, and an in-project hard link is
// the same file as its twin elsewhere. filepath.EvalSymlinks does not
// resolve Windows junctions (mount points, Go 1.23+), so RealPath walks the
// path itself.

// maxLinkDepth stops link loops.
const maxLinkDepth = 40

// RealPath resolves symlinks and Windows junctions in an absolute path.
// Parts that do not exist yet are kept as written, so it works for a file
// about to be created.
func RealPath(p string) string {
	return realPath(filepath.Clean(p), 0)
}

func realPath(p string, depth int) string {
	if depth > maxLinkDepth {
		return p
	}
	vol := filepath.VolumeName(p)
	sep := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(p[len(vol):], sep), sep)
	cur := vol + sep
	for i, part := range parts {
		if part == "" {
			continue
		}
		next := filepath.Join(cur, part)
		fi, err := os.Lstat(next)
		if err != nil {
			// Does not exist (yet): the rest cannot be a link.
			return filepath.Join(append([]string{next}, parts[i+1:]...)...)
		}
		// Junctions are ModeIrregular on Windows; other reparse points
		// (OneDrive placeholders …) fail Readlink and are kept as they are.
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			if target, err := os.Readlink(next); err == nil && target != "" {
				if !filepath.IsAbs(target) {
					target = filepath.Join(cur, target)
				}
				resolved := realPath(filepath.Clean(target), depth+1)
				return realPath(filepath.Join(append([]string{resolved}, parts[i+1:]...)...), depth+1)
			}
		}
		cur = next
	}
	return cur
}

// within reports whether abs is dir or below it, comparing the spelling only.
func within(dir, abs string) bool {
	rel, err := filepath.Rel(dir, abs)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

// hardLinked reports whether p is an existing file with more than one name.
func hardLinked(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	n, err := linkCount(p, fi)
	return err == nil && n > 1
}
