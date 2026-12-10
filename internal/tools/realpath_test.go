package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// dirLink links link -> target: a junction on Windows (no admin rights
// needed), a symlink elsewhere.
func dirLink(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("mklink /J: %v %s", err, out)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Skip("symlink:", err)
	}
	t.Cleanup(func() { os.Remove(link) }) // the link only, never its target
}

// Gap list #25: the working-directory boundary held for the spelling of a
// path only.
func TestInsideThroughLinks(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "project")
	outside := filepath.Join(root, "outside")
	inner := filepath.Join(work, "src")
	for _, d := range []string{work, outside, inner} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s"), 0o644)
	dirLink(t, filepath.Join(work, "link"), outside)
	dirLink(t, filepath.Join(work, "alias"), inner) // a link that stays inside
	env := NewEnv(work, 0)

	for p, want := range map[string]bool{
		"main.go":                            true,
		`src\new\file.go`:                    true,
		`alias\x.go`:                         true,
		`link`:                               false,
		`link\secret.txt`:                    false,
		`link\new\file.txt`:                  false, // does not exist yet
		`link\..\x`:                          true,  // cleaned to the project before resolving
		filepath.Join(outside, "secret.txt"): false,
	} {
		abs := env.Resolve(filepath.FromSlash(strings.ReplaceAll(p, `\`, "/")))
		if got := env.Inside(abs); got != want {
			t.Errorf("Inside(%s) = %v, want %v (%s)", p, got, want, env.Escape(abs))
		}
	}
	if esc := env.Escape(env.Resolve(filepath.Join("link", "secret.txt"))); !strings.Contains(esc, "through a link to") {
		t.Errorf("escape = %q", esc)
	}
	if got := RealPath(filepath.Join(work, "link", "a", "b")); !strings.EqualFold(got, filepath.Join(outside, "a", "b")) {
		t.Errorf("RealPath = %s", got)
	}

	// A working directory reached through a link still contains its files.
	viaLink := filepath.Join(root, "proj-link")
	dirLink(t, viaLink, work)
	env2 := NewEnv(viaLink, 0)
	if !env2.Inside(filepath.Join(viaLink, "main.go")) {
		t.Error("file under a linked working directory is outside")
	}
}

func TestInsideHardLink(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "project")
	os.MkdirAll(work, 0o755)
	victim := filepath.Join(root, "victim.txt")
	os.WriteFile(victim, []byte("v"), 0o644)
	hl := filepath.Join(work, "notes.txt")
	if err := os.Link(victim, hl); err != nil {
		t.Skip("hard link:", err)
	}
	env := NewEnv(work, 0)
	if env.Inside(hl) {
		t.Error("hard link to an outside file counts as inside")
	}
	if esc := env.Escape(hl); !strings.Contains(esc, "hard link") {
		t.Errorf("escape = %q", esc)
	}
	if env.Rel(hl) != "notes.txt" {
		t.Errorf("Rel = %q", env.Rel(hl))
	}
}
