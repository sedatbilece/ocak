package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The pdf tool prints HTML with a Chromium-based browser in headless mode
// (docs/PDF-PLAN.md). Edge ships with Windows, so nothing has to be installed
// there; elsewhere Chrome or Chromium is needed.

const pdfTimeout = 60 * time.Second

// browserCandidates lists likely browser paths for this OS, best first.
// Replaced in tests.
var browserCandidates = func() []string {
	var out []string
	switch runtime.GOOS {
	case "windows":
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if base != "" {
				out = append(out, filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`))
			}
		}
		for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if base != "" {
				out = append(out, filepath.Join(base, `Google\Chrome\Application\chrome.exe`))
			}
		}
	case "darwin":
		out = append(out,
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium")
	}
	for _, name := range []string{"msedge", "microsoft-edge", "chrome", "google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// findBrowser returns the browser to print with: the configured one
// (general.pdf_browser) if set, otherwise the first candidate that exists.
func findBrowser(configured string) (string, error) {
	if configured = strings.Trim(strings.TrimSpace(configured), `"`); configured != "" {
		if st, err := os.Stat(configured); err == nil && !st.IsDir() {
			return configured, nil
		}
		if p, err := exec.LookPath(configured); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("the browser set in general.pdf_browser was not found: %s", configured)
	}
	for _, p := range browserCandidates() {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("no Edge, Chrome or Chromium found to make the PDF; install one or set general.pdf_browser to its path")
}

// browserArgs are the command-line arguments for printing in to out.
// The proxy flags send every request (loopback too) to a closed port, so
// pages cannot reach the network even without the CSP that pdfHTML adds.
func browserArgs(profile, in, out string) []string {
	return []string{
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--proxy-server=127.0.0.1:9",
		"--proxy-bypass-list=<-loopback>",
		"--no-pdf-header-footer",
		"--user-data-dir=" + profile,
		"--print-to-pdf=" + out,
		fileURL(in),
	}
}

func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x -> /C:/x
	}
	return "file://" + strings.ReplaceAll(strings.ReplaceAll(p, "%", "%25"), " ", "%20")
}

// runBrowser prints the HTML file in to the PDF file out. Replaced in tests.
var runBrowser = func(ctx context.Context, browser, in, out string) error {
	profile, err := os.MkdirTemp("", "ocak-pdf-profile-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(profile) // a still-closing browser may keep it busy; it is in TEMP anyway

	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, browserArgs(profile, in, out)...)
	output, runErr := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("the browser did not finish within %s", pdfTimeout)
	}
	// Edge prints harmless errors to stderr (e.g. "LoadEnclaveImageW failed"),
	// so success is judged by the file, not by the output.
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return nil
	}
	msg := lastLines(string(output), 3)
	if runErr != nil && msg == "" {
		msg = runErr.Error()
	}
	if msg == "" {
		msg = "no output"
	}
	return fmt.Errorf("the browser did not write the PDF (%s)", msg)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, " | "))
}
