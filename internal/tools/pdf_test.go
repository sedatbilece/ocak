package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInjectHead(t *testing.T) {
	const tag = "<X>"
	cases := []struct{ in, want string }{
		{`<!doctype html><html lang="tr"><head><title>a</title></head>`, `<!doctype html><html lang="tr"><head><X><title>a</title></head>`},
		{`<!DOCTYPE html><HTML><body>b</body>`, `<!DOCTYPE html><HTML><X><body>b</body>`},
		{"\ufeff<!doctype html><p>c", "\ufeff<!doctype html><X><p>c"},
		{`<p>d</p>`, `<X><p>d</p>`},
		{`<header>e</header>`, `<X><header>e</header>`}, // <header> is not <head>
	}
	for _, c := range cases {
		if got := injectHead(c.in, tag); got != c.want {
			t.Errorf("injectHead(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPDFHTMLMarkdown(t *testing.T) {
	md := "# Rapor <1>\n\nMerhaba **dünya**.\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<div class=\"page-break\"></div>\n"
	page, err := pdfHTML(md, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<title>Rapor &lt;1&gt;</title>",
		"<strong>dünya</strong>",
		"<table>",
		`<div class="page-break"></div>`,
		"Content-Security-Policy",
		"@page { size: A4",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Index(page, "Content-Security-Policy") > strings.Index(page, "<style>") {
		t.Error("the CSP must come before the styles")
	}
	if !strings.HasPrefix(page, "<!doctype html>") {
		t.Error("the page must start with the doctype (no quirks mode)")
	}
}

// fakeBrowser replaces the browser for one test.
func fakeBrowser(t *testing.T, run func(in, out string) error) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "msedge.exe")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	oldC, oldR := browserCandidates, runBrowser
	browserCandidates = func() []string { return []string{filepath.Join(t.TempDir(), "missing.exe"), exe} }
	runBrowser = func(_ context.Context, browser, in, out string) error {
		if browser != exe {
			t.Errorf("browser = %s, want %s", browser, exe)
		}
		return run(in, out)
	}
	t.Cleanup(func() { browserCandidates, runBrowser = oldC, oldR })
}

func TestPDFTool(t *testing.T) {
	dir := t.TempDir()
	env := NewEnv(dir, 0)
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("docs/report.md", "# Report\n\nHello.\n")
	write("page.html", "<!doctype html><html><head></head><body>Hi</body></html>")

	var printed string
	fakeBrowser(t, func(in, out string) error {
		data, err := os.ReadFile(in)
		if err != nil {
			return err
		}
		printed = string(data)
		if filepath.Dir(in) != filepath.Dir(filepath.Join(dir, "docs/report.md")) && !strings.Contains(printed, "Hi") {
			t.Errorf("temporary page %s is not next to the source", in)
		}
		return os.WriteFile(out, []byte("%PDF-1.4\n1 0 obj << /Type /Page >>\n2 0 obj << /Type /Page /Parent 3 0 R >>\n3 0 obj << /Type /Pages >>\n"), 0o644)
	})

	r := pdfTool{}.Run(context.Background(), env, map[string]any{"path": "docs/report.md"})
	if r.IsError || r.Output != "docs/report.pdf created from docs/report.md (2 pages, 102 bytes)" {
		t.Fatalf("first run: %+v", r)
	}
	if !strings.Contains(printed, "<h1") || !strings.Contains(printed, "Content-Security-Policy") {
		t.Errorf("printed page: %s", printed)
	}
	r = pdfTool{}.Run(context.Background(), env, map[string]any{"path": "docs/report.md"})
	if r.IsError || !strings.Contains(r.Output, "replaced") {
		t.Fatalf("second run: %+v", r)
	}

	r = pdfTool{}.Run(context.Background(), env, map[string]any{"path": "page.html", "output": "out/x.pdf"})
	if !r.IsError || !strings.Contains(r.Output, "folder") {
		t.Errorf("missing output folder: %+v", r)
	}
	r = pdfTool{}.Run(context.Background(), env, map[string]any{"path": "page.html", "output": "page2.pdf"})
	if r.IsError || !strings.Contains(printed, "<head><meta http-equiv=\"Content-Security-Policy\"") {
		t.Errorf("html run: %+v\n%s", r, printed)
	}

	// No temporary files are left behind.
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if strings.HasPrefix(d.Name(), ".ocak-pdf-") {
			t.Errorf("left behind: %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	errorCases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "needs the source"},
		{map[string]any{"path": "notes.txt"}, "Write the content to a .md file"},
		{map[string]any{"path": "missing.md"}, "Create it with write first"},
		{map[string]any{"path": "docs/report.md", "output": "report.docx"}, "must end in .pdf"},
		{map[string]any{"path": "docs/report.md", "output": "../escape.pdf"}, "only inside the working directory"},
	}
	for _, c := range errorCases {
		r := pdfTool{}.Run(context.Background(), env, c.args)
		if !r.IsError || !strings.Contains(r.Output, c.want) {
			t.Errorf("%v: %+v, want error with %q", c.args, r, c.want)
		}
	}
}

func TestPDFToolKeepsOldPDFOnFailure(t *testing.T) {
	dir := t.TempDir()
	env := NewEnv(dir, 0)
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("# A\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("%PDF old"), 0o644)
	fakeBrowser(t, func(in, out string) error {
		os.WriteFile(out, []byte("half"), 0o644)
		return errors.New("the browser did not write the PDF (crash)")
	})
	r := pdfTool{}.Run(context.Background(), env, map[string]any{"path": "a.md"})
	if !r.IsError || !strings.Contains(r.Output, "crash") {
		t.Errorf("got %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.pdf")); string(b) != "%PDF old" {
		t.Errorf("old PDF changed: %q", b)
	}
}

func TestFindBrowser(t *testing.T) {
	old := browserCandidates
	browserCandidates = func() []string { return nil }
	t.Cleanup(func() { browserCandidates = old })
	if _, err := findBrowser(""); err == nil || !strings.Contains(err.Error(), "general.pdf_browser") {
		t.Errorf("no browser: %v", err)
	}
	if _, err := findBrowser(filepath.Join(t.TempDir(), "nope.exe")); err == nil {
		t.Error("a missing configured browser must be an error")
	}
	exe := filepath.Join(t.TempDir(), "my browser.exe")
	os.WriteFile(exe, nil, 0o755)
	if got, err := findBrowser(`"` + exe + `"`); err != nil || got != exe {
		t.Errorf("configured browser: %q %v", got, err)
	}
}

func TestFileURL(t *testing.T) {
	if got := fileURL(`C:\Users\a b\x%y.html`); got != "file:///C:/Users/a%20b/x%25y.html" {
		t.Errorf("fileURL = %s", got)
	}
	if got := fileURL("/tmp/a.html"); got != "file:///tmp/a.html" {
		t.Errorf("fileURL = %s", got)
	}
}

// TestRealPDF prints with the real browser: OCAK_PDF_REAL=1 go test ./internal/tools -run RealPDF -v
func TestRealPDF(t *testing.T) {
	if os.Getenv("OCAK_PDF_REAL") == "" {
		t.Skip("set OCAK_PDF_REAL=1 to print with the real Edge/Chrome")
	}
	dir := t.TempDir()
	env := NewEnv(dir, 0)
	md := "# Aylık rapor ✨\n\nÇalışma özeti: ğüşıöç.\n\n| Ay | Tutar |\n|---|---:|\n| Ocak | 1.250 |\n| Şubat | 980 |\n\n" +
		"![uzak](http://127.0.0.1:9/x.png)\n\n<script>document.body.innerHTML='SCRIPT RAN'</script>\n\n" +
		"<div class=\"page-break\"></div>\n\n## İkinci sayfa\n\nSon.\n"
	os.WriteFile(filepath.Join(dir, "rapor.md"), []byte(md), 0o644)
	r := pdfTool{}.Run(context.Background(), env, map[string]any{"path": "rapor.md"})
	t.Log(r.Output)
	if r.IsError {
		t.Fatal(r.Output)
	}
	if !strings.Contains(r.Output, "2 pages") {
		t.Errorf("want 2 pages (page-break div): %s", r.Output)
	}
	if out := os.Getenv("OCAK_PDF_KEEP"); out != "" {
		data, _ := os.ReadFile(filepath.Join(dir, "rapor.pdf"))
		os.WriteFile(out, data, 0o644)
	}
}
