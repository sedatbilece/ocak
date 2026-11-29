package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/openrouter"
	"github.com/sedatbilece/ocak/internal/secret"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// TestLiveCloudUI drives the real UI model against OpenRouter with the key
// saved by /key: an edit with a permission dialog, the status bar, the model
// picker with the real catalog and a favorite, and webfetch. It spends a
// little credit (well under a cent with deepseek-v4-flash) and is skipped
// unless OCAK_LIVE_CLOUD=1. OCAK_LIVE_CLOUD_MODEL picks the model.
//
//	$env:OCAK_LIVE_CLOUD = "1"; go test ./internal/tui -run LiveCloud -v
func TestLiveCloudUI(t *testing.T) {
	if os.Getenv("OCAK_LIVE_CLOUD") != "1" {
		t.Skip("set OCAK_LIVE_CLOUD=1 to drive the UI against the real OpenRouter API (costs a little credit)")
	}
	userCfg, err := config.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	key := os.Getenv(openrouter.KeyEnv)
	if key == "" {
		key, _ = secret.Load(secret.Path(userCfg))
	}
	if key == "" {
		t.Skip("no OpenRouter key saved with /key")
	}
	model := os.Getenv("OCAK_LIVE_CLOUD_MODEL")
	if model == "" {
		model = "deepseek/deepseek-v4-flash"
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"Hello\")\n}\n"), 0o644)
	cfgPath := filepath.Join(t.TempDir(), "config.toml") // a scratch config: the user's file is not touched
	cfg := config.Default()
	cfg.General.Side = config.SideCloud
	cfg.Cloud.Model = model
	cfg.Cloud.MaxSessionUSD = 0.10
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	cloud := openrouter.New(openrouter.Options{Key: key, Model: model, CacheDir: openrouter.DefaultCacheDir()})
	m := New(Options{Config: cfg, Version: "live", Workdir: dir, ConfigPath: cfgPath, KeySource: "saved",
		Providers: map[config.Side]provider.Provider{config.SideLocal: newLocalProv(), config.SideCloud: cloud}})
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 150, Height: 45})
	m = runAll(t, next.(Model), tea.Batch(cmd, m.startupCmds()))
	screen := func(label string) {
		t.Logf("──── %s ────\n%s", label, ansiRe.ReplaceAllString(m.View(), ""))
	}

	// 1. An edit: the permission dialog opens, we approve with y.
	m = send(t, m, `In main.go change the printed text from "Hello" to "Merhaba ocak". Do it with the edit tool.`)
	for i := 0; m.ask != nil && i < 6; i++ {
		screen("permission dialog")
		m = answer(t, m, runes("y"))
	}
	data, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	if !strings.Contains(string(data), `"Merhaba ocak"`) {
		t.Errorf("main.go after the edit:\n%s", data)
	}
	m = runAll(t, m, fetchStatus(m.prov))
	status := ansiRe.ReplaceAllString(renderStatus(m.statusInfo(), 150), "")
	t.Logf("status bar: %s", status)
	for _, want := range []string{"CLOUD", model, "req $", "session $", "/$0.10", "credit $"} {
		if !strings.Contains(status, want) {
			t.Errorf("status bar lacks %q", want)
		}
	}
	screen("after the edit")

	// 2. The picker with the real catalog: filter and star a model.
	m = send(t, m, "/model")
	if m.picker == nil {
		t.Fatal("picker did not open")
	}
	m = typeText(m, "+tools deepseek-v4")
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	screen("picker: +tools deepseek-v4, first row starred")
	saved, _, _ := config.Load(cfgPath)
	if len(saved.Cloud.FavoriteModels) != 1 {
		t.Errorf("favorite not saved: %v", saved.Cloud.FavoriteModels)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})

	// 3. webfetch asks first; approve it.
	m = send(t, m, "Use webfetch to read https://example.com and tell me the page title in one line.")
	asked := false
	for i := 0; m.ask != nil && i < 4; i++ {
		if m.ask.Tool == "webfetch" {
			asked = true
			screen("webfetch permission")
		}
		m = answer(t, m, runes("y"))
	}
	if !asked {
		t.Error("webfetch did not ask for permission")
	}
	if out := m.renderEntries(); !strings.Contains(strings.ToLower(out), "example domain") {
		t.Errorf("webfetch answer missing the title")
	}
	screen("final")
	t.Logf("session cost: $%.6f in %d requests", m.sessionCost, m.cloudRequests)
}
