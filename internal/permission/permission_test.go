package permission

import (
	"path/filepath"
	"testing"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/tools"
)

func TestCheck(t *testing.T) {
	tmp := t.TempDir()
	work := filepath.Join(tmp, "proj")
	outside := filepath.Join(tmp, "elsewhere", "hosts")
	env := tools.NewEnv(work, 0)
	all := tools.All()
	c := New(config.Default().Permissions)
	c.cfg.BashDeny = []string{"rm -rf /"}

	cases := []struct {
		tool string
		args map[string]any
		want Decision
	}{
		{"read", map[string]any{"path": "a.go"}, Allow},
		{"grep", map[string]any{"pattern": "x"}, Allow},
		{"read", map[string]any{"path": outside}, Ask},
		{"edit", map[string]any{"path": "a.go"}, Ask},
		{"multiedit", map[string]any{"path": "a.go"}, Ask},
		{"multiedit", map[string]any{"path": "../x.go"}, Deny},
		{"todo", map[string]any{"list": "[ ] a"}, Allow},
		{"write", map[string]any{"path": "../other/x.go"}, Deny},
		{"pdf", map[string]any{"path": "report.md"}, Ask},
		{"pdf", map[string]any{"path": "../other/report.md"}, Deny},
		{"bash", map[string]any{"command": "go test ./..."}, Ask},
		{"bash", map[string]any{"command": "npm run dev", "background": true}, Ask},
		{"bash", map[string]any{"job": "job1"}, Allow},
		{"bash", map[string]any{"job": "job1", "stop": true}, Allow},
		{"bash", map[string]any{"command": "RM -RF / --no-preserve-root"}, Deny},
	}
	for _, tc := range cases {
		if got, why := c.Check(all[tc.tool], env, tc.args); got != tc.want {
			t.Errorf("%s %v = %s (%s), want %s", tc.tool, tc.args, got, why, tc.want)
		}
	}

	// "Always" for edit allows later edits, but not writes outside the project.
	args := map[string]any{"path": "a.go"}
	c.AllowAlways(c.GrantKey(all["edit"], env, args))
	if got, _ := c.Check(all["edit"], env, map[string]any{"path": "b.go"}); got != Allow {
		t.Errorf("edit after always = %s", got)
	}
	if got, _ := c.Check(all["edit"], env, map[string]any{"path": "../x.go"}); got != Deny {
		t.Errorf("outside edit after always = %s", got)
	}
	// multiedit shares edit's grant both ways.
	if got, _ := c.Check(all["multiedit"], env, map[string]any{"path": "b.go"}); got != Allow {
		t.Errorf("multiedit after always for edit = %s", got)
	}
	if k := c.GrantKey(all["multiedit"], env, args); k != "edit" {
		t.Errorf("multiedit grant key = %q", k)
	}
	// Always for bash never overrides bash_deny.
	c.AllowAlways("bash")
	if got, _ := c.Check(all["bash"], env, map[string]any{"command": "rm -rf /"}); got != Deny {
		t.Errorf("denied command after always = %s", got)
	}

	// Config policies.
	c2 := New(config.Permissions{Bash: config.PermDeny, Write: config.PermAllow, Edit: config.PermAllow, OutsideWorkdir: config.PermAsk})
	if got, _ := c2.Check(all["bash"], env, map[string]any{"command": "ls"}); got != Deny {
		t.Errorf("bash deny = %s", got)
	}
	if got, _ := c2.Check(all["write"], env, map[string]any{"path": "x"}); got != Allow {
		t.Errorf("write allow = %s", got)
	}
	if got, _ := c2.Check(all["write"], env, map[string]any{"path": outside}); got != Ask {
		t.Errorf("outside ask = %s", got)
	}
}
