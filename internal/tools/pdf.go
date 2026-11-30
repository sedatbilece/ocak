package tools

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/sedatbilece/ocak/internal/provider"
)

// pdf turns a Markdown or HTML file the model wrote into a PDF
// (docs/PDF-PLAN.md). The model never deals with PDF internals: to change the
// PDF it edits the source and runs pdf again.

//go:embed pdf_template.html
var pdfTemplate string

// pdfCSP keeps the page offline and script-free: no network requests, no
// JavaScript; local files and data: URLs (images, fonts, styles) still load.
const pdfCSP = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; ` +
	`img-src data: file:; style-src 'unsafe-inline' file:; font-src data: file:">`

type pdfTool struct{}

func (pdfTool) Name() string   { return "pdf" }
func (pdfTool) ReadOnly() bool { return false }

func (pdfTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name: "pdf",
		Description: "Make a PDF from a Markdown or HTML file. Write the source first; " +
			"to change the PDF, edit the source and run pdf again.",
		Parameters: schema([]string{"path"}, map[string][2]string{
			"path":   {"string", "Source .md or .html file"},
			"output": {"string", "PDF path (default: source with .pdf)"},
		}),
	}
}

func (pdfTool) Describe(args map[string]any) string {
	src := str(args, "path")
	return "pdf " + src + " → " + pdfOutputName(src, str(args, "output"))
}

func pdfOutputName(src, out string) string {
	if out = strings.TrimSpace(out); out != "" {
		return out
	}
	return strings.TrimSuffix(src, filepath.Ext(src)) + ".pdf"
}

func (pdfTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	src := env.PathArg(args)
	if src == "" {
		return errorf(`pdf needs the source file, e.g. {"path": "report.md"}`)
	}
	ext := strings.ToLower(filepath.Ext(src))
	isMarkdown := ext == ".md" || ext == ".markdown"
	if !isMarkdown && ext != ".html" && ext != ".htm" {
		return errorf("pdf converts .md or .html files; %s is not one. Write the content to a .md file first", env.Rel(src))
	}
	text, _, ok, err := readText(src)
	if err != nil {
		if os.IsNotExist(err) {
			return errorf("%s does not exist. Create it with write first, then run pdf", env.Rel(src))
		}
		return errorf("%v", err)
	}
	if !ok {
		return errorf("%s is a binary file, not Markdown or HTML", env.Rel(src))
	}

	out := env.Resolve(pdfOutputName(str(args, "path"), str(args, "output")))
	if !strings.EqualFold(filepath.Ext(out), ".pdf") {
		return errorf("output must end in .pdf; got %s", env.Rel(out))
	}
	if !env.Inside(out) {
		return errorf("pdf writes only inside the working directory; got %s", out)
	}
	if st, err := os.Stat(filepath.Dir(out)); err != nil || !st.IsDir() {
		return errorf("the folder for %s does not exist", env.Rel(out))
	}

	browser, err := findBrowser(env.PDFBrowser)
	if err != nil {
		return errorf("%v", err)
	}

	page, err := pdfHTML(text, isMarkdown)
	if err != nil {
		return errorf("could not convert the Markdown: %v", err)
	}
	// The page is written next to the source so relative image paths work.
	tmpHTML, err := os.CreateTemp(filepath.Dir(src), ".ocak-pdf-*.html")
	if err != nil {
		return errorf("could not write a temporary file next to %s: %v", env.Rel(src), err)
	}
	defer os.Remove(tmpHTML.Name())
	_, err = tmpHTML.WriteString(page)
	if cerr := tmpHTML.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return errorf("%v", err)
	}

	// Print to a temporary name first so a failed run leaves an old PDF intact.
	tmpPDF := filepath.Join(filepath.Dir(out), fmt.Sprintf(".ocak-pdf-%d.pdf", os.Getpid()))
	defer os.Remove(tmpPDF)
	if err := runBrowser(ctx, browser, tmpHTML.Name(), tmpPDF); err != nil {
		if ctx.Err() != nil {
			return errorf("cancelled")
		}
		return errorf("%v", err)
	}
	data, err := os.ReadFile(tmpPDF)
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF")) {
		return errorf("the browser did not produce a valid PDF")
	}
	_, statErr := os.Stat(out)
	if err := os.Rename(tmpPDF, out); err != nil {
		return errorf("could not write %s: %v (is it open in a PDF viewer?)", env.Rel(out), err)
	}

	pages := pdfPageCount(data)
	var info []string
	if pages > 0 {
		info = append(info, plural(pages, "page"))
	}
	info = append(info, humanSize(len(data)))
	verb := "created"
	if statErr == nil { // the PDF existed before
		verb = "replaced"
	}
	msg := fmt.Sprintf("%s %s from %s (%s)", env.Rel(out), verb, env.Rel(src), strings.Join(info, ", "))
	return Result{Output: msg, Summary: strings.Join(info, ", ")}
}

// pdfHTML returns the page to print: Markdown in the built-in template, or
// the HTML as written. Both get the offline, script-free CSP.
func pdfHTML(text string, isMarkdown bool) (string, error) {
	if !isMarkdown {
		return injectHead(text, pdfCSP), nil
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()), // raw HTML such as <div class="page-break"></div>
	)
	var body bytes.Buffer
	if err := md.Convert([]byte(text), &body); err != nil {
		return "", err
	}
	page := strings.Replace(pdfTemplate, "{{title}}", html.EscapeString(markdownTitle(text)), 1)
	page = strings.Replace(page, "{{body}}", body.String(), 1)
	return injectHead(page, pdfCSP), nil
}

var (
	headTagRe = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	htmlTagRe = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
	doctypeRe = regexp.MustCompile(`(?i)^\s*(\x{feff})?<!doctype[^>]*>`)
	h1Re      = regexp.MustCompile(`(?m)^#\s+(.+?)\s*#*\s*$`)
	pageRe    = regexp.MustCompile(`/Type\s*/Page[^s]`)
)

// injectHead puts tag at the start of the document's head. It must come
// before anything that loads, and must not come before <!doctype> (that would
// switch the page to quirks mode).
func injectHead(page, tag string) string {
	for _, re := range []*regexp.Regexp{headTagRe, htmlTagRe, doctypeRe} {
		if loc := re.FindStringIndex(page); loc != nil {
			return page[:loc[1]] + tag + page[loc[1]:]
		}
	}
	return tag + page
}

func markdownTitle(md string) string {
	if m := h1Re.FindStringSubmatch(md); m != nil {
		return m[1]
	}
	return "Document"
}

// pdfPageCount counts page objects. Chromium writes them uncompressed, so
// this is exact for its output; 0 means unknown.
func pdfPageCount(data []byte) int {
	return len(pageRe.FindAll(data, -1))
}

func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
