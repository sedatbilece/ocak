package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func TestBypassRunsWithoutAsking(t *testing.T) {
	s := newSetup(t,
		fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "a.txt", "old": "world", "new": "ocak"})}},
		fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": "new.txt", "content": "x"})}},
		fake.Step{Text: "done"},
	)
	s.ag.Bypass = true
	evs := runTurn(t, s) // runTurn fails the test on any permission question
	if count(evs, EventPermission) != 0 {
		t.Fatal("asked in bypass mode")
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, "a.txt"))
	if string(data) != "hello ocak\n" {
		t.Errorf("a.txt = %q", data)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "new.txt")); err != nil {
		t.Error("write did not run")
	}
}

func TestBypassKeepsDenyRules(t *testing.T) {
	s := newSetup(t,
		fake.Step{Calls: []provider.ToolCall{call("bash", map[string]any{"command": "rm -rf /"})}},
		fake.Step{Calls: []provider.ToolCall{call("write", map[string]any{"path": "../outside.txt", "content": "x"})}},
		fake.Step{Text: "ok"},
	)
	perms := config.Default().Permissions
	perms.BashDeny = []string{"rm -rf /"}
	s.ag.Perm = permission.New(perms)
	s.ag.Bypass = true
	msgs := messages(runTurn(t, s))
	if !strings.Contains(msgs[1].Content, "blocked pattern") {
		t.Errorf("bash_deny ignored in bypass: %q", msgs[1].Content)
	}
	if !strings.Contains(msgs[3].Content, "outside the working directory is not allowed") {
		t.Errorf("outside write allowed in bypass: %q", msgs[3].Content)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(s.dir), "outside.txt")); err == nil {
		t.Error("file written outside the project")
	}
}
