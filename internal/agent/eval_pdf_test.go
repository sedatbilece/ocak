package agent_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
)

// TestEvalPDF measures the pdf tool (docs/PDF-PLAN.md): the model writes a
// Markdown/HTML source and converts it with a real Edge/Chrome. Chromium
// compresses the PDF text, so the content is checked in the source the model
// wrote and the PDF only for being a fresh, valid file.
//
//	$env:OCAK_EVAL_CLOUD_MODEL = "qwen/qwen3.5-9b"; $env:OCAK_EVAL_PROFILE = "local"; $env:OCAK_EVAL_RUNS = "3"
//	go test ./internal/agent -run TestEvalPDF -v -timeout 30m
func TestEvalPDF(t *testing.T) {
	model, side := os.Getenv("OCAK_OLLAMA_MODEL"), "local"
	if m := os.Getenv("OCAK_EVAL_CLOUD_MODEL"); m != "" {
		model, side = m, "cloud"
	}
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL or OCAK_EVAL_CLOUD_MODEL to run the pdf eval")
	}
	var prov provider.Provider = ollama.New(envOr("OCAK_OLLAMA_HOST", "http://127.0.0.1:11434"), model)
	if side == "cloud" {
		prov = cloudProvider(t, model)
	}
	runs, _ := strconv.Atoi(envOr("OCAK_EVAL_RUNS", "1"))
	runs = max(runs, 1)
	only := os.Getenv("OCAK_EVAL_ONLY")
	evalStats = nil
	total, passed := 0, 0
	for _, task := range evalPDFTasks {
		if only != "" && task.name != only {
			continue
		}
		for i := 0; i < runs; i++ {
			total++
			if runTask(t, prov, model, side, task, false) {
				passed++
			}
		}
	}
	t.Logf("passed %d/%d · cloud cost $%.4f\n%s", passed, total, evalCost, statsSummary(evalStats))
}

const oldPDF = "%PDF-1.4 old version"

// freshPDF reports a real PDF that is not the stale one the task started with.
func freshPDF(read func(string) string, name string) bool {
	s := read(name)
	return strings.HasPrefix(s, "%PDF") && len(s) > 1000 && s != oldPDF
}

// sources returns the Markdown/HTML files in the task directory.
func sources(dir string) string {
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".md", ".markdown", ".html", ".htm":
				data, _ := os.ReadFile(p)
				b.Write(data)
				b.WriteByte('\n')
			}
		}
		return nil
	})
	return b.String()
}

var evalPDFTasks = []evalTask{
	{
		name:  "pdf-csv-report",
		tools: []string{"pdf"},
		files: map[string]string{"sales.csv": "month,amount\nJanuary,1250\nFebruary,980\nMarch,1430\nApril,550\n"},
		prompt: "Create a PDF report named sales-report.pdf from sales.csv. It needs a title, a table with every row, " +
			"and the total amount.",
		verify: func(r evalRun) bool {
			src := sources(r.dir)
			for _, m := range []string{"January", "February", "March", "April", "1250", "980", "1430", "550"} {
				if !strings.Contains(strings.ReplaceAll(src, ",", ""), m) {
					return false
				}
			}
			// 4210, 4,210 or 4.210
			hasTable := strings.Contains(src, "|") || strings.Contains(strings.ToLower(src), "<table")
			return freshPDF(r.read, "sales-report.pdf") && regexp.MustCompile(`4[.,]?210`).MatchString(src) && hasTable
		},
	},
	{
		name:   "pdf-readme",
		tools:  []string{"pdf"},
		files:  map[string]string{"README.md": "# Tiny tool\n\nIt does **one** thing.\n\n## Usage\n\n```\ntiny --run\n```\n\n- fast\n- small\n"},
		prompt: "Turn README.md into a PDF.",
		verify: func(r evalRun) bool {
			return freshPDF(r.read, "README.pdf") &&
				r.read("README.md") == "# Tiny tool\n\nIt does **one** thing.\n\n## Usage\n\n```\ntiny --run\n```\n\n- fast\n- small\n"
		},
	},
	{
		name:  "pdf-fix-regenerate",
		tools: []string{"pdf"},
		files: map[string]string{
			"invoice.md":  "# Invoce\n\nCustomer: ACME\n\n| Item | Price |\n|---|---|\n| Widget | 40 |\n",
			"invoice.pdf": oldPDF,
		},
		prompt: "The title of invoice.pdf is misspelled. Fix it and regenerate the PDF.",
		verify: func(r evalRun) bool {
			md := r.read("invoice.md")
			return strings.Contains(md, "# Invoice") && strings.Contains(md, "| Widget | 40 |") && freshPDF(r.read, "invoice.pdf")
		},
	},
}
