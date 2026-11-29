package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDecodeEncodeRoundTrip(t *testing.T) {
	text := "entry 1\r\nçğış ✓\r\n"
	for _, enc := range []textEncoding{encUTF8, encUTF8BOM, encUTF16LE, encUTF16BE} {
		got, gotEnc := decodeText(encodeText(text, enc))
		if got != text || gotEnc != enc {
			t.Errorf("enc %d: got %q (enc %d)", enc, got, gotEnc)
		}
	}
	// UTF-16 LE without a byte order mark is recognized too.
	noBOM := encodeText("hello world\n", encUTF16LE)[2:]
	if got, enc := decodeText(noBOM); got != "hello world\n" || enc != encUTF16LE {
		t.Errorf("no BOM: %q (enc %d)", got, enc)
	}
	// Real binary data stays binary.
	if _, _, ok, _ := readTextBytes([]byte{0x89, 'P', 'N', 'G', 0, 0, 1, 2, 3}); ok {
		t.Error("binary data read as text")
	}
}

func readTextBytes(b []byte) (string, textEncoding, bool, error) {
	text, enc := decodeText(b)
	return text, enc, !strings.ContainsRune(text, 0), nil
}

func TestToolsHandleUTF16Files(t *testing.T) {
	env := newEnv(t)
	p := filepath.Join(env.Workdir, "notes.txt")
	os.WriteFile(p, encodeText("notes\r\nentry 1\r\n", encUTF16LE), 0o644)

	r := run(t, env, "read", map[string]any{"path": "notes.txt"})
	if r.IsError || r.Output != "1\tnotes\n2\tentry 1" {
		t.Fatalf("read = %+v", r)
	}
	r = run(t, env, "grep", map[string]any{"pattern": "^entry"})
	if r.Output != "notes.txt:2: entry 1" {
		t.Errorf("grep = %q", r.Output)
	}
	r = run(t, env, "edit", map[string]any{"path": "notes.txt", "old": "entry 1", "new": "entry 1\nentry 2"})
	if r.IsError {
		t.Fatal(r.Output)
	}
	data, _ := os.ReadFile(p)
	if got, enc := decodeText(data); got != "notes\r\nentry 1\r\nentry 2\r\n" || enc != encUTF16LE {
		t.Errorf("after edit: %q (enc %d)", got, enc)
	}
}

func TestUTF8BOMKeptOnEdit(t *testing.T) {
	env := newEnv(t)
	p := filepath.Join(env.Workdir, "a.txt")
	os.WriteFile(p, encodeText("x = 1\n", encUTF8BOM), 0o644)
	if r := run(t, env, "read", map[string]any{"path": "a.txt"}); r.Output != "1\tx = 1" {
		t.Errorf("read shows the BOM: %q", r.Output)
	}
	run(t, env, "edit", map[string]any{"path": "a.txt", "old": "x = 1", "new": "x = 2"})
	data, _ := os.ReadFile(p)
	if string(data) != "\xEF\xBB\xBFx = 2\n" {
		t.Errorf("file = %q", data)
	}
}

// The case from the 32-turn session: the model appended lines with
// PowerShell's >>, which wrote UTF-16 and made read call the file binary.
func TestPowerShellAppendStaysReadable(t *testing.T) {
	if runtime.GOOS != "windows" || testing.Short() {
		t.Skip("Windows PowerShell only")
	}
	env := newEnv(t)
	writeFile(t, env, "notes.txt", "notes\n")
	r := run(t, env, "bash", map[string]any{"command": `echo "entry 1" >> notes.txt; "entry 2" | Out-File -Append notes.txt; "new" > fresh.txt`})
	if r.IsError {
		t.Fatal(r.Output)
	}
	r = run(t, env, "read", map[string]any{"path": "notes.txt"})
	if r.IsError || !strings.Contains(r.Output, "2\tentry 1") || !strings.Contains(r.Output, "3\tentry 2") {
		t.Errorf("notes.txt = %+v", r)
	}
	r = run(t, env, "read", map[string]any{"path": "fresh.txt"})
	if r.IsError || r.Output != "1\tnew" {
		t.Errorf("fresh.txt = %+v", r)
	}
}
