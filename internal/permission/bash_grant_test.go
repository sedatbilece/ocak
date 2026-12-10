package permission

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/tools"
)

func TestBashGrantKey(t *testing.T) {
	cases := map[string]string{
		"go test ./...":                           "bash:go test",
		"go test ./internal/... -run X":           "bash:go test",
		"go test ./... 2>&1 | Select-String FAIL": "bash:go test",
		"git status":                              "bash:git status",
		"git push origin main":                    "bash:git push",
		"npm run build":                           "bash:npm run build",
		"python script.py":                        "bash:python script.py",
		"pytest -q":                               "bash:pytest",
		"GO.EXE test":                             "bash:go test",
		// exact only
		"python -c \"print(1)\"":                        "bash=python -c \"print(1)\"",
		"Remove-Item -Recurse build":                    "bash=Remove-Item -Recurse build",
		"New-Item -ItemType Junction -Path c -Target x": "bash=New-Item -ItemType Junction -Path c -Target x",
		"git reset --hard":                              "bash=git reset --hard",
		"Write-Output ok > build.log":                   "bash=Write-Output ok > build.log",
		"go test ./...; Remove-Item x":                  "bash=go test ./...; Remove-Item x",
		"go build && .\\bin\\app.exe":                   "bash=go build && .\\bin\\app.exe",
		"cmd /c del x":                                  "bash=cmd /c del x",
	}
	for cmd, want := range cases {
		if got := bashGrantKey(cmd); got != want {
			t.Errorf("bashGrantKey(%q) = %q, want %q", cmd, got, want)
		}
	}
}

// Gap list #24: "always" for one bash command must not allow every command.
func TestBashAlwaysIsScoped(t *testing.T) {
	work := t.TempDir()
	env := tools.NewEnv(work, 0)
	bash := tools.All()["bash"]
	c := New(config.Default().Permissions)
	check := func(cmd string) Decision {
		d, _ := c.Check(bash, env, map[string]any{"command": cmd})
		return d
	}

	c.AllowAlways(c.GrantKey(bash, env, map[string]any{"command": "go test ./..."}))
	for cmd, want := range map[string]Decision{
		"go test ./internal/agent -run X":                                Allow,
		"go test ./... | Select-String ok":                               Allow,
		"go run .":                                                       Ask,
		"Remove-Item -Recurse -Force src":                                Ask,
		"go test ./...; Remove-Item src":                                 Ask,
		"go test " + filepath.Join(filepath.Dir(work), "other") + `\...`: Ask, // outside the project
		"go test ~/x":                                                    Ask,
	} {
		if got := check(cmd); got != want {
			t.Errorf("after always for go test: %q = %s, want %s", cmd, got, want)
		}
	}

	// An exact grant allows the same line only.
	c.AllowAlways(c.GrantKey(bash, env, map[string]any{"command": "Write-Output ok > build.log"}))
	if got := check("Write-Output ok > build.log"); got != Allow {
		t.Errorf("same exact command = %s", got)
	}
	if got := check("Write-Output ok > ../escape.log"); got != Ask {
		t.Errorf("other redirect after exact grant = %s", got)
	}

	// "Always" for a command naming an outside path is for that line only.
	out := "git init " + filepath.Join(filepath.Dir(work), "repo2")
	c.AllowAlways(c.GrantKey(bash, env, map[string]any{"command": out}))
	if got := check(out); got != Allow {
		t.Errorf("same outside line after its own always = %s", got)
	}
	if got := check("git init " + filepath.Join(filepath.Dir(work), "repo3")); got != Ask {
		t.Errorf("other outside path = %s", got)
	}
	if got := check("git init sub"); got != Ask {
		t.Errorf("exact outside grant widened to git init = %s", got)
	}

	// A granted program asks again when it names a path outside.
	if _, why := c.Check(bash, env, map[string]any{"command": "go test " + os.TempDir()}); why == "" {
		t.Error("outside path gave no reason")
	}

	if got := GrantLabel(bashGrantKey("go test ./...")); got != "`go test` commands" {
		t.Errorf("label = %q", got)
	}
	if got := GrantLabel(bashGrantKey("rm -rf x")); got != "this exact command" {
		t.Errorf("label = %q", got)
	}
}
