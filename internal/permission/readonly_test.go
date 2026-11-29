package permission

import (
	"path/filepath"
	"testing"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/tools"
)

func TestIsReadOnlyCommand(t *testing.T) {
	readOnly := []string{
		"Get-ChildItem",
		"Get-ChildItem -Recurse -Filter *.go",
		"gci src | Select-Object Name, Length",
		"ls -la",
		"dir /s",
		"Get-Content main.go -TotalCount 50",
		"cat README.md | Select-String TODO",
		`Select-String -Path *.go -Pattern "func main"`,
		"Get-ChildItem | Where-Object { $_.Length -gt 1000 } | Sort-Object Length",
		"git status",
		"git status --short; git log --oneline -5",
		"git diff HEAD~1 -- internal/tools",
		"git --no-pager log -3",
		"git -C sub status",
		"git branch -a",
		"git branch --show-current",
		"git remote -v",
		"git stash list",
		"git config --get user.name",
		"go version",
		"go list ./...",
		"go env",
		"python --version",
		"node --version",
		"Test-Path go.mod && Get-Content go.mod",
		"Get-ChildItem 2>$null",
		"Get-Content x.txt 2>&1",
		"ls > $null",
		"find . -name '*.go'",
		"tree",
		"Measure-Object",
		"wc -l main.go",
		"where.exe go",
		"echo hello",
	}
	for _, c := range readOnly {
		if !IsReadOnlyCommand(c) {
			t.Errorf("should be read-only: %s", c)
		}
	}

	changes := []string{
		"",
		"Remove-Item x.txt",
		"rm -rf build",
		"ls; Remove-Item x",
		"Get-Content a.txt > b.txt",
		"echo hi >> notes.txt",
		`"x" | Out-File notes.txt`,
		"Get-Content a | Set-Content b",
		"cat a | tee b",
		"gci | ForEach-Object { Remove-Item $_ }",
		"gci | where { Remove-Item $_ }",
		"gci | Where-Object { $_.Delete() }",
		"Get-ChildItem $(Remove-Item x)",
		`echo "$(Remove-Item x)"`,
		"& ./script.ps1",
		"Start-Process notepad",
		"iex 'Remove-Item x'",
		"Invoke-Expression 'rm x'",
		"git commit -m wip",
		"git push",
		"git checkout main",
		"git branch new-feature",
		"git branch -D old",
		"git tag v1",
		"git stash",
		"git config user.name x",
		"git -c core.pager=x log",
		"go build ./...",
		"go test ./...",
		"go env -w GOFLAGS=x",
		"npm install",
		"npm version patch",
		"find . -name '*.tmp' -delete",
		"find . -exec rm {} ;",
		"sort -o out.txt in.txt",
		"cmd /c dir",
		"powershell -c ls",
		"$x = 1",
		"Copy-Item a b",
		"New-Item x -ItemType File",
		"mkdir build",
		"ollama pull qwen3",
		"curl https://example.com",
		"Get-Content x | Add-Content y",
		"echo `$(rm x)",
		"ls @'\nx\n'@",
		`echo "unclosed`,
	}
	for _, c := range changes {
		if IsReadOnlyCommand(c) {
			t.Errorf("must ask: %q", c)
		}
	}
}

func TestReadOnlyBashSkipsTheQuestion(t *testing.T) {
	tmp := t.TempDir()
	env := tools.NewEnv(filepath.Join(tmp, "proj"), 0)
	bash := tools.All()["bash"]
	c := New(config.Default().Permissions)

	for cmd, want := range map[string]Decision{
		"git status":                          Allow,
		"Get-Content internal/main.go":        Allow,
		`Get-Content .\docs\PLAN.md`:          Allow,
		"Get-Content ../other/secret.txt":     Ask, // outside the project
		`Get-Content C:\Windows\win.ini`:      Ask,
		"Get-Content ~/.ssh/id_rsa":           Ask,
		`Get-Content $env:USERPROFILE\.ssh\x`: Ask,
		"type %USERPROFILE%\\x":               Ask,
		"go test ./...":                       Ask,
		"Remove-Item x":                       Ask,
	} {
		if got, _ := c.Check(bash, env, map[string]any{"command": cmd}); got != want {
			t.Errorf("%s: %s, want %s", cmd, got, want)
		}
	}
	inside := filepath.Join(tmp, "proj", "a.txt")
	if got, _ := c.Check(bash, env, map[string]any{"command": "Get-Content " + inside}); got != Allow {
		t.Errorf("absolute path inside the project: %s", got)
	}

	// Switched off, or bash set to deny: no shortcut.
	off := config.Default().Permissions
	off.BashReadOnly = false
	if got, _ := New(off).Check(bash, env, map[string]any{"command": "git status"}); got != Ask {
		t.Errorf("bash_read_only=false: %s", got)
	}
	deny := config.Default().Permissions
	deny.Bash = config.PermDeny
	if got, _ := New(deny).Check(bash, env, map[string]any{"command": "git status"}); got != Deny {
		t.Errorf("bash=deny: %s", got)
	}
	// bash_deny still wins.
	blocked := config.Default().Permissions
	blocked.BashDeny = []string{"git log"}
	if got, _ := New(blocked).Check(bash, env, map[string]any{"command": "git log"}); got != Deny {
		t.Errorf("bash_deny: %s", got)
	}
}
