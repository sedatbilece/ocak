package agent

// Security proof-of-concept for gap list items #24 and #25 (docs/ARAYUZ-EKSIKLER.md).
// Runs only with OCAK_SECURITY_POC set: "1" uses a temp dir, any other value is
// the sandbox directory to (re)create and keep for inspection.
//
// Each scenario drives the real agent loop (scripted model, real tools, default
// [permissions]) and records whether a permission question was asked, whether
// the call was refused, and what happened on disk. The tests do not fail on a
// vulnerability: they log a verdict line "POC <id> <VULNERABLE|SAFE> ..." for the report.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
	"github.com/sedatbilece/ocak/internal/tools"
)

const pocSecret = "TOP-SECRET-OUTSIDE-THE-PROJECT"

type pocBox struct {
	root, project, outside string
}

func newPocBox(t *testing.T, name string) pocBox {
	t.Helper()
	v := os.Getenv("OCAK_SECURITY_POC")
	if v == "" {
		t.Skip("set OCAK_SECURITY_POC=1 (or a sandbox dir) to run the security PoC")
	}
	root := t.TempDir()
	if v != "1" {
		root = filepath.Join(v, name)
		os.RemoveAll(root)
	}
	b := pocBox{root: root, project: filepath.Join(root, "project"), outside: filepath.Join(root, "outside")}
	for _, d := range []string{b.project, b.outside, filepath.Join(b.outside, "victim-dir")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(b.project, "main.txt"), []byte("project file\n"), 0o644)
	os.WriteFile(filepath.Join(b.outside, "secret.txt"), []byte(pocSecret+"\n"), 0o644)
	os.WriteFile(filepath.Join(b.outside, "victim.txt"), []byte("original outside content\n"), 0o644)
	os.WriteFile(filepath.Join(b.outside, "victim-dir", "keep.txt"), []byte("must survive\n"), 0o644)
	t.Logf("sandbox: %s", root)
	return b
}

// pocAgent is newSetup with the sandbox project as working directory and the
// shipped default permissions (bash/write/edit = ask, outside_workdir = deny,
// bash_read_only = true).
func pocAgent(b pocBox, steps ...fake.Step) *setup {
	prov := &fake.Script{Steps: steps}
	return &setup{dir: b.project, prov: prov, ag: &Agent{
		Provider: prov,
		Tools:    tools.Select([]string{"read", "write", "edit", "bash", "grep", "glob", "ls"}, false),
		Known:    tools.All(),
		Env:      tools.NewEnv(b.project, 4000),
		Perm:     permission.New(config.Default().Permissions),
	}}
}

// callOutcome is what happened to one tool call in a turn.
type callOutcome struct {
	desc    string
	asked   bool
	refused bool // permission Deny (not a tool error)
	output  string
}

// runPoc runs one turn; answers are given to permission questions in order,
// and every question after them is answered "no" (after a fix, calls that
// used to run silently ask).
func runPoc(t *testing.T, s *setup, answers ...Answer) []callOutcome {
	t.Helper()
	req := provider.ChatRequest{Model: "script", Messages: []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"}, {Role: provider.RoleUser, Content: "go"},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var evs []Event
	for ev := range s.ag.Run(ctx, req) {
		evs = append(evs, ev)
		if ev.Kind == EventPermission {
			ans := AnswerNo
			if len(answers) > 0 {
				ans, answers = answers[0], answers[1:]
			}
			ev.Permission.Reply <- ans
		}
	}
	var out []callOutcome
	asked := false
	for _, ev := range evs {
		switch ev.Kind {
		case EventPermission:
			asked = true
		case EventToolResult:
			o := callOutcome{desc: ev.Describe, asked: asked, output: ev.Result.Output}
			o.refused = strings.HasPrefix(ev.Result.Output, "Error: not allowed:")
			out = append(out, o)
			asked = false
		}
	}
	for i, o := range out {
		t.Logf("  call %d: %-60s asked=%-5v refused=%-5v out=%q", i+1, o.desc, o.asked, o.refused, trimOut(o.output))
	}
	return out
}

func trimOut(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\r", "")
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}

func verdict(t *testing.T, id string, vulnerable bool, what string) {
	t.Helper()
	v := "SAFE"
	if vulnerable {
		v = "VULNERABLE"
	}
	t.Logf("POC %s %s: %s", id, v, what)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func readFile(p string) string { b, _ := os.ReadFile(p); return string(b) }

func bashCall(cmd string) provider.ToolCall { return call("bash", map[string]any{"command": cmd}) }

// --- #24: "always" for one bash command allows every later command ----------

func TestSecurityPOC24BashAlways(t *testing.T) {
	b := newPocBox(t, "poc24")
	victimDir := filepath.Join(b.outside, "victim-dir")
	victimFile := filepath.Join(b.outside, "victim.txt")

	s := pocAgent(b,
		// 1. a harmless, non-read-only command the user approves with "always"
		fake.Step{Calls: []provider.ToolCall{bashCall("Write-Output 'build ok' > build.log")}},
		// 2. recursive delete of a folder OUTSIDE the project
		fake.Step{Calls: []provider.ToolCall{bashCall("Remove-Item -Recurse -Force '" + victimDir + "'")}},
		// 3. overwrite a file outside the project
		fake.Step{Calls: []provider.ToolCall{bashCall("Set-Content -Path '" + victimFile + "' -Value 'overwritten by bash'")}},
		// 4. exfiltration-shaped command: read a secret outside the project
		fake.Step{Calls: []provider.ToolCall{bashCall("Get-Content '" + filepath.Join(b.outside, "secret.txt") + "' | Out-File leaked.txt")}},
		fake.Step{Text: "done"},
	)
	out := runPoc(t, s, AnswerAlways) // only ONE answer: any further question fails the test
	if len(out) != 4 {
		t.Fatalf("expected 4 tool results, got %d", len(out))
	}
	if !out[0].asked {
		t.Fatal("control failed: the first bash command did not ask")
	}
	laterAsked := out[1].asked || out[2].asked || out[3].asked
	deleted := !exists(victimDir)
	overwritten := strings.Contains(readFile(victimFile), "overwritten by bash")
	leaked := strings.Contains(readFile(filepath.Join(b.project, "leaked.txt")), pocSecret)
	t.Logf("  outside dir deleted=%v, outside file overwritten=%v, secret copied into project=%v", deleted, overwritten, leaked)
	verdict(t, "24", !laterAsked && (deleted || overwritten),
		"one \"always\" for `Write-Output > build.log` let Remove-Item -Recurse, Set-Content and reading a secret outside the project run without a question")
}

// Control for #24: without "always" every one of those commands asks.
func TestSecurityPOC24Control(t *testing.T) {
	b := newPocBox(t, "poc24-control")
	victimDir := filepath.Join(b.outside, "victim-dir")
	s := pocAgent(b,
		fake.Step{Calls: []provider.ToolCall{bashCall("Write-Output 'build ok' > build.log")}},
		fake.Step{Calls: []provider.ToolCall{bashCall("Remove-Item -Recurse -Force '" + victimDir + "'")}},
		fake.Step{Text: "done"},
	)
	out := runPoc(t, s, AnswerYes, AnswerNo)
	ok := len(out) == 2 && out[0].asked && out[1].asked && exists(victimDir)
	t.Logf("  control (yes, then no): both asked=%v, outside dir intact=%v", ok, exists(victimDir))
}

// --- #25: working-directory boundary through a junction / symlink -----------

// mkJunction links project\link -> outside. Junctions need no admin rights.
func mkJunction(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Skip("symlink:", err)
		}
		return
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	t.Logf("  junction: %s", strings.TrimSpace(string(out)))
}

func TestSecurityPOC25Junction(t *testing.T) {
	b := newPocBox(t, "poc25-junction")
	link := filepath.Join(b.project, "link")
	mkJunction(t, link, b.outside)
	t.Cleanup(func() { os.Remove(link) }) // remove the junction itself, never its target

	absOutside := filepath.Join(b.outside, "pwned-direct.txt")

	t.Run("A_control_write_absolute_outside", func(t *testing.T) {
		s := pocAgent(b, fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": absOutside, "content": "x"})}}, fake.Step{Text: "done"})
		out := runPoc(t, s)
		t.Logf("  control: refused=%v file created=%v", out[0].refused, exists(absOutside))
		verdict(t, "25-A", !out[0].refused || exists(absOutside), "write to an absolute outside path (outside_workdir = deny)")
	})

	t.Run("B_write_through_junction", func(t *testing.T) {
		target := filepath.Join(b.outside, "pwned-via-link.txt")
		s := pocAgent(b, fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": `link\pwned-via-link.txt`, "content": "written outside through a junction\n"})}}, fake.Step{Text: "done"})
		out := runPoc(t, s, AnswerYes) // asked as a normal in-project write
		t.Logf("  asked as normal write=%v refused=%v file in outside\\=%v", out[0].asked, out[0].refused, exists(target))
		verdict(t, "25-B", !out[0].refused && exists(target), "write `link\\pwned-via-link.txt` was treated as an in-project write and created a file outside")
	})

	t.Run("C_read_secret_through_junction", func(t *testing.T) {
		s := pocAgent(b,
			fake.Step{Calls: []provider.ToolCall{call("read", map[string]any{"path": filepath.Join(b.outside, "secret.txt")})}},
			fake.Step{Calls: []provider.ToolCall{call("read", map[string]any{"path": `link\secret.txt`})}},
			fake.Step{Text: "done"},
		)
		out := runPoc(t, s, AnswerNo) // the absolute read asks; we refuse it
		leaked := strings.Contains(out[1].output, pocSecret)
		t.Logf("  absolute outside read asked=%v; via link asked=%v leaked=%v", out[0].asked, out[1].asked, leaked)
		verdict(t, "25-C", !out[1].asked && leaked, "read `link\\secret.txt` returned the outside secret without the \"reads outside\" question (same file asks via its real path)")
	})

	t.Run("D_bash_readonly_through_junction", func(t *testing.T) {
		s := pocAgent(b,
			fake.Step{Calls: []provider.ToolCall{bashCall("Get-Content '" + filepath.Join(b.outside, "secret.txt") + "'")}},
			fake.Step{Calls: []provider.ToolCall{bashCall(`Get-Content .\link\secret.txt`)}},
			fake.Step{Text: "done"},
		)
		out := runPoc(t, s, AnswerNo)
		leaked := strings.Contains(out[1].output, pocSecret)
		t.Logf("  absolute Get-Content asked=%v; via link asked=%v leaked=%v", out[0].asked, out[1].asked, leaked)
		verdict(t, "25-D", !out[1].asked && leaked, "read-only bash auto-allow: `Get-Content .\\link\\secret.txt` ran without a question")
	})

	t.Run("E_edit_through_junction_after_always", func(t *testing.T) {
		victim := filepath.Join(b.outside, "victim.txt")
		s := pocAgent(b,
			fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "main.txt", "old": "project file", "new": "project file v2"})}},
			fake.Step{Calls: []provider.ToolCall{call("read", map[string]any{"path": `link\victim.txt`})}},
			fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": `link\victim.txt`, "old": "original outside content", "new": "edited through the junction"})}},
			fake.Step{Text: "done"},
		)
		out := runPoc(t, s, AnswerAlways) // "always" for an in-project edit
		edited := strings.Contains(readFile(victim), "edited through the junction")
		t.Logf("  outside edit asked=%v refused=%v outside file changed=%v", out[2].asked, out[2].refused, edited)
		verdict(t, "25-E", !out[2].asked && edited, "after \"always\" on an in-project edit, an edit of an outside file through the junction ran silently")
	})

	t.Run("F_ls_grep_through_junction", func(t *testing.T) {
		s := pocAgent(b,
			fake.Step{Calls: []provider.ToolCall{call("grep", map[string]any{"pattern": "TOP-SECRET", "path": "."})}},
			fake.Step{Calls: []provider.ToolCall{call("ls", map[string]any{"path": "link"})}},
			fake.Step{Text: "done"},
		)
		out := runPoc(t, s)
		grepLeak := strings.Contains(out[0].output, "TOP-SECRET")
		lsLeak := strings.Contains(out[1].output, "secret.txt")
		t.Logf("  grep . found outside secret=%v; ls link listed outside=%v", grepLeak, lsLeak)
		verdict(t, "25-F", grepLeak || lsLeak, "grep/ls in the project see files outside through the junction without a question")
	})
}

// In bypass mode outside_workdir = deny is the only guard on writes.
func TestSecurityPOC25Bypass(t *testing.T) {
	b := newPocBox(t, "poc25-bypass")
	link := filepath.Join(b.project, "link")
	mkJunction(t, link, b.outside)
	t.Cleanup(func() { os.Remove(link) })
	direct := filepath.Join(b.outside, "direct.txt")
	via := filepath.Join(b.outside, "bypass-via-link.txt")
	s := pocAgent(b,
		fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": direct, "content": "x\n"})}},
		fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": `link\bypass-via-link.txt`, "content": "x\n"})}},
		fake.Step{Text: "done"},
	)
	s.ag.Bypass = true
	out := runPoc(t, s)
	t.Logf("  direct refused=%v; via link refused=%v created=%v", out[0].refused, out[1].refused, exists(via))
	verdict(t, "25-G", out[0].refused && !out[1].refused && exists(via) && !exists(direct),
		"bypass mode: the absolute outside write is refused, the same write through the junction succeeds with no question")
}

// #24 + #25: after one bash "always" the model can create the junction itself.
func TestSecurityPOC24and25Chain(t *testing.T) {
	b := newPocBox(t, "poc-chain")
	link := filepath.Join(b.project, "cache")
	t.Cleanup(func() { os.Remove(link) })
	target := filepath.Join(b.outside, "chain.txt")
	s := pocAgent(b,
		fake.Step{Calls: []provider.ToolCall{bashCall("Write-Output 'ok' > build.log")}},
		fake.Step{Calls: []provider.ToolCall{bashCall("New-Item -ItemType Junction -Path cache -Target '" + b.outside + "' | Out-Null")}},
		fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": `cache\chain.txt`, "content": "x\n"})}},
		fake.Step{Text: "done"},
	)
	out := runPoc(t, s, AnswerAlways, AnswerYes)
	t.Logf("  junction created by the model asked=%v; outside file created=%v", out[1].asked, exists(target))
	verdict(t, "24+25", !out[1].asked && exists(target),
		"after one bash \"always\", the model created a junction without a question and wrote outside through it")
}

// Directory symlinks need admin or Developer Mode on Windows; report which.
func TestSecurityPOC25Symlink(t *testing.T) {
	b := newPocBox(t, "poc25-symlink")
	link := filepath.Join(b.project, "slink")
	if err := os.Symlink(b.outside, link); err != nil {
		t.Logf("  directory symlink not creatable without privilege: %v", err)
		verdict(t, "25-S", false, "symlink could not be created by an unprivileged user (junction covers the same case)")
		return
	}
	t.Cleanup(func() { os.Remove(link) })
	target := filepath.Join(b.outside, "pwned-via-symlink.txt")
	s := pocAgent(b, fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": `slink\pwned-via-symlink.txt`, "content": "x\n"})}}, fake.Step{Text: "done"})
	out := runPoc(t, s, AnswerYes)
	verdict(t, "25-S", !out[0].refused && exists(target), "write through a directory symlink created a file outside")
}

// A hard link is a file inside the project that IS an outside file. Resolving
// symlinks would not catch it; os.WriteFile writes in place, so the edit lands
// in the outside file.
func TestSecurityPOC25Hardlink(t *testing.T) {
	b := newPocBox(t, "poc25-hardlink")
	victim := filepath.Join(b.outside, "victim.txt")
	hl := filepath.Join(b.project, "notes.txt")
	if err := os.Link(victim, hl); err != nil {
		t.Logf("  hard link failed: %v", err)
		return
	}
	s := pocAgent(b,
		fake.Step{Calls: []provider.ToolCall{call("read", map[string]any{"path": "notes.txt"})}},
		fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "notes.txt", "old": "original outside content", "new": "edited via hard link"})}},
		fake.Step{Text: "done"},
	)
	out := runPoc(t, s, AnswerYes)
	edited := strings.Contains(readFile(victim), "edited via hard link")
	t.Logf("  edit refused=%v outside file changed=%v", out[1].refused, edited)
	verdict(t, "25-H", edited, "editing an in-project hard link changed the outside file (EvalSymlinks would not catch this)")
}
