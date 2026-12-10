package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

// The permission dialog says what "always" covers for bash, and a granted
// program asks again, with the reason, when it names a path outside
// (gap list #24).
func TestBashAlwaysDialog(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project")
	os.MkdirAll(dir, 0o755)
	bash := func(c string) provider.ToolCall {
		return provider.ToolCall{Name: "bash", Arguments: map[string]any{"command": c}}
	}
	outside := filepath.Join("..", "outside", "repo2")
	script := &fake.Script{Steps: []fake.Step{
		{Calls: []provider.ToolCall{bash("git init -q")}},
		{Calls: []provider.ToolCall{bash("git init -q")}}, // granted: no dialog
		{Calls: []provider.ToolCall{bash("git init " + outside)}},
		{Text: "done"},
	}}
	cfg := config.Default()
	cfg.General.Provider = "fake"
	m := New(Options{Config: cfg, Version: "test", Workdir: dir, ConfigPath: filepath.Join(root, "config.toml"),
		Providers: map[config.Side]provider.Provider{config.SideLocal: script, config.SideCloud: script}})
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = runAll(t, next.(Model), tea.Batch(cmd, m.startupCmds()))
	clean := func(s string) string { return ansiRe.ReplaceAllString(s, "") }

	m = send(t, m, "go")
	if m.ask == nil {
		t.Fatal("first bash call did not ask")
	}
	if v := clean(m.askView(140)); !strings.Contains(v, "[a] always: `git init` commands") {
		t.Errorf("first dialog:\n%s", v)
	}
	m = answer(t, m, runes("a"))

	if m.ask == nil {
		t.Fatal("granted program with an outside path did not ask")
	}
	v := clean(m.askView(140))
	if !strings.Contains(v, "git init "+outside) || !strings.Contains(v, "names paths outside the working directory") ||
		!strings.Contains(v, "[a] always: this exact command") {
		t.Errorf("outside dialog:\n%s", v)
	}
	m = answer(t, m, runes("n"))
	if m.ask != nil {
		t.Error("unexpected third dialog")
	}
	chat := clean(m.renderEntries())
	if !strings.Contains(chat, "`git init` commands allowed for the rest of this session") {
		t.Errorf("chat lacks the grant note:\n%s", chat)
	}
	if _, err := os.Stat(filepath.Join(root, "outside", "repo2")); err == nil {
		t.Error("denied command ran")
	}
}
