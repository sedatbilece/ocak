package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func numbered(n int, eol string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d ğ%s", i, eol)
	}
	return b.String()
}

// rewrite replaces a file's content and moves its mtime, as a command would.
func rewrite(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, later, later)
}

func TestCheckChangesRestoresFormatAndReportsCut(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "README.md", numbered(30, "\n"))
	snap := env.snapshotFiles("Get-Content README.md -TotalCount 10 | Set-Content README.md")
	// What PowerShell 5.1 leaves: BOM, CRLF, first 10 lines.
	rewrite(t, p, append([]byte{0xEF, 0xBB, 0xBF}, numbered(10, "\r\n")...))

	note, sum := env.checkChanges(snap, "Get-Content README.md -TotalCount 10 | Set-Content README.md")
	for _, want := range []string{"README.md: 30 → 10 lines", "UTF-8 without BOM and LF line endings", "Most of the file is gone", "git checkout -- README.md"} {
		if !strings.Contains(note, want) {
			t.Errorf("note misses %q:\n%s", want, note)
		}
	}
	if sum != " · README.md 30→10 lines" {
		t.Errorf("summary = %q", sum)
	}
	b, _ := os.ReadFile(p)
	if string(b) != numbered(10, "\n") {
		t.Errorf("format not restored: %q", b[:20])
	}
}

func TestCheckChangesFormatOnly(t *testing.T) {
	env := newEnv(t)
	orig := numbered(5, "\n")
	p := writeFile(t, env, "a.txt", orig)
	env.markRead(p)
	snap := env.snapshotFiles("(Get-Content a.txt) | Set-Content a.txt")
	rewrite(t, p, append([]byte{0xEF, 0xBB, 0xBF}, numbered(5, "\r\n")...))
	if note, _ := env.checkChanges(snap, "x"); note != "" {
		t.Errorf("a format-only rewrite should be silent once restored, got %q", note)
	}
	if b, _ := os.ReadFile(p); string(b) != orig {
		t.Errorf("file = %q", b)
	}
}

func TestCheckChangesKeepsIntendedFormat(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "a.txt", numbered(3, "\n"))
	cmd := "(Get-Content a.txt) | Set-Content -Encoding Unicode a.txt; unix2dos a.txt"
	snap := env.snapshotFiles(cmd)
	want := encodeText(numbered(3, "\r\n"), encUTF16LE)
	rewrite(t, p, want)
	note, _ := env.checkChanges(snap, cmd)
	if strings.Contains(note, "restored") {
		t.Errorf("asked-for change was undone: %s", note)
	}
	if b, _ := os.ReadFile(p); string(b) != string(want) {
		t.Error("file was changed back")
	}
}

func TestCheckChangesDeletedAndUntouched(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "gone.txt", numbered(4, "\n"))
	q := writeFile(t, env, "same.txt", "x\n")
	env.markRead(q)
	snap := env.snapshotFiles("rm gone.txt")
	if len(snap) != 2 {
		t.Fatalf("snapshot has %d files, want 2", len(snap))
	}
	os.Remove(p)
	note, sum := env.checkChanges(snap, "rm gone.txt")
	if !strings.Contains(note, "gone.txt: deleted (it had 4 lines)") || strings.Contains(note, "same.txt") {
		t.Errorf("note = %q", note)
	}
	if sum != " · 1 file changed" {
		t.Errorf("summary = %q", sum)
	}
}

func TestWriteReportsShrink(t *testing.T) {
	env := newEnv(t)
	p := writeFile(t, env, "big.txt", numbered(40, "\n"))
	env.markRead(p)
	res := run(t, env, "write", map[string]any{"path": "big.txt", "content": "only\n"})
	if !strings.Contains(res.Output, "(1 line, was 40)") || !strings.Contains(res.Output, "most of the old content is gone") {
		t.Errorf("output = %q", res.Output)
	}
}

// TestBashPowerShellKeepsFormat runs the real Windows PowerShell 5.1 case
// that cut README.md and gave it a BOM and CRLF endings.
func TestBashPowerShellKeepsFormat(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows PowerShell only")
	}
	env := newEnv(t)
	p := writeFile(t, env, "notes.md", numbered(20, "\n"))
	res := run(t, env, "bash", map[string]any{"command": "(Get-Content notes.md) -replace 'line 1 ','LINE 1 ' | Set-Content notes.md"})
	b, _ := os.ReadFile(p)
	if strings.HasPrefix(string(b), "\xEF\xBB\xBF") || strings.Contains(string(b), "\r\n") || !strings.HasPrefix(string(b), "LINE 1 ") {
		t.Errorf("file = %q", b[:24])
	}
	if !strings.Contains(res.Output, "notes.md: 20 → 20 lines; ocak restored its UTF-8 without BOM and LF line endings") {
		t.Errorf("output = %q", res.Output)
	}
}

func TestCheckChangesNewFileLosesBOM(t *testing.T) {
	env := newEnv(t)
	cmd := `Set-Content -Path notes.txt -Value "remember the milk"`
	snap := env.snapshotFiles(cmd)
	p := filepath.Join(env.Workdir, "notes.txt")
	rewrite(t, p, []byte("\xEF\xBB\xBFremember the milk\r\n"))
	note, _ := env.checkChanges(snap, cmd)
	if !strings.Contains(note, "notes.txt: created (1 line); ocak removed the UTF-8 byte order mark") {
		t.Errorf("note = %q", note)
	}
	if b, _ := os.ReadFile(p); string(b) != "remember the milk\r\n" {
		t.Errorf("file = %q", b)
	}
	// Words that are not paths, and files that stay missing, are no news.
	if note, _ := env.checkChanges(env.snapshotFiles("rm nothing.txt; go build"), "rm nothing.txt"); note != "" {
		t.Errorf("note = %q", note)
	}
}

func TestBashNewFileHasNoBOM(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows PowerShell only")
	}
	env := newEnv(t)
	run(t, env, "bash", map[string]any{"command": `Set-Content -Path notes.txt -Value "remember the milk"`})
	if b, _ := os.ReadFile(filepath.Join(env.Workdir, "notes.txt")); strings.HasPrefix(string(b), "\xEF\xBB\xBF") {
		t.Errorf("file = %q", b)
	}
}
