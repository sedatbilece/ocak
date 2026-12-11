package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
	"github.com/sedatbilece/ocak/internal/tools"
)

func newSettingsModel(t *testing.T) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	m, _ := newLocalModel(t, cfg, path)
	return m, path
}

func loadCfg(t *testing.T, path string) config.Config {
	t.Helper()
	c, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSetCommand(t *testing.T) {
	m, path := newSettingsModel(t)

	m = send(t, m, "/set local.num_ctx 24K")
	if m.cfg.Local.NumCtx != 24576 || loadCfg(t, path).Local.NumCtx != 24576 {
		t.Fatalf("num_ctx running=%d", m.cfg.Local.NumCtx)
	}
	if !strings.Contains(m.renderEntries(), "local.num_ctx = 24576") {
		t.Error("no confirmation")
	}

	// Invalid values are refused and change nothing.
	m = send(t, m, "/set local.num_predict 99999")
	m = send(t, m, "/set local.tools read, fly")
	m = send(t, m, "/set local.nothing 1")
	out := m.renderEntries()
	for _, want := range []string{"num_predict must be", `unknown tool "fly"`, `unknown setting "local.nothing"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if m.cfg.Local.NumPredict != 2048 || loadCfg(t, path).Local.NumPredict != 2048 {
		t.Error("refused value was applied")
	}

	// Startup defaults are saved but do not switch the running session.
	m = send(t, m, "/set general.side cloud")
	if m.cfg.General.Side != config.SideLocal || loadCfg(t, path).General.Side != config.SideCloud {
		t.Errorf("side running=%s saved=%s", m.cfg.General.Side, loadCfg(t, path).General.Side)
	}
	m = send(t, m, "/get general.side")
	if !strings.Contains(m.renderEntries(), "general.side = cloud") {
		t.Error("/get does not show the saved default")
	}

	// Permissions apply at once.
	m = send(t, m, "/set permissions.bash allow")
	if d, _ := m.perm.Check(tools.All()["bash"], m.env, map[string]any{"command": "ls"}); d != permission.Allow {
		t.Errorf("bash after /set = %s", d)
	}

	// Profile values; "-" clears one.
	m = send(t, m, "/set models.big:8b.tool_mode text")
	if m.cfg.Models["big:8b"].ToolMode != "text" || !m.useTextTools() {
		t.Error("profile tool_mode not applied")
	}
	m = send(t, m, "/set models.big:8b.tool_mode -")
	if loadCfg(t, path).Models["big:8b"].ToolMode != "" {
		t.Error("profile value not cleared")
	}

	m = send(t, m, "/set")
	if out := m.renderEntries(); !strings.Contains(out, "permissions.outside_workdir") || !strings.Contains(out, "models.<model>") {
		t.Error("/set does not list the settings")
	}
}

func TestSetHostRepointsProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	p := ollama.New("http://127.0.0.1:11434", "m")
	cfg := config.Default()
	m := New(Options{Config: cfg, Provider: p, ConfigPath: path, Version: "test"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	m = typeText(m, "/set local.host http://127.0.0.1:1")
	next, _ = m.Update(keyOf(tea.KeyEnter)) // the check command is not run here
	m = next.(Model)
	if p.Client().Host != "http://127.0.0.1:1" || m.cfg.Local.Host != "http://127.0.0.1:1" {
		t.Errorf("host = %s", p.Client().Host)
	}
	m.handleHostCheck(hostCheckMsg{host: "http://127.0.0.1:1", err: errTest("connection refused")})
	if !strings.Contains(m.renderEntries(), "Ollama address http://127.0.0.1:1: connection refused") {
		t.Error("failed address check not shown")
	}
}

func pressAll(m Model, keys ...tea.KeyMsg) Model {
	for _, k := range keys {
		m = press(m, k)
	}
	return m
}

func TestSettingsScreenEditAndSave(t *testing.T) {
	m, path := newSettingsModel(t)
	m = send(t, m, "/settings")
	if m.settings == nil {
		t.Fatal("settings did not open")
	}
	v := m.View()
	for _, want := range []string{"General", "Permissions", "Default side", "general.side ·"} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q", want)
		}
	}
	for i, l := range strings.Split(v, "\n") {
		if lipgloss.Width(l) > 120 {
			t.Errorf("line %d is %d wide", i, lipgloss.Width(l))
		}
	}
	if h := lipgloss.Height(v); h > 40 {
		t.Errorf("view is %d lines high in a 40-line window", h)
	}

	// Local tab: context +1 step, think on.
	m = pressAll(m, keyOf(tea.KeyTab), keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeyRight))
	if m.settings.draft.Local.NumCtx != 20480 {
		t.Fatalf("draft num_ctx = %d", m.settings.draft.Local.NumCtx)
	}
	m = pressAll(m, keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeySpace))
	if !m.settings.draft.Local.Think {
		t.Fatal("think not toggled")
	}
	if m.cfg.Local.NumCtx != 16384 {
		t.Error("draft leaked into the running config before saving")
	}

	// keep_alive: type a value.
	m = pressAll(m, keyOf(tea.KeyDown), keyOf(tea.KeyEnter))
	if !m.settings.editing {
		t.Fatal("not editing")
	}
	m = pressAll(m, keyOf(tea.KeyCtrlU), runes("1h"), keyOf(tea.KeyEnter))
	if m.settings.draft.Local.KeepAlive != "1h" {
		t.Fatalf("keep_alive = %q", m.settings.draft.Local.KeepAlive)
	}

	// Permissions tab: edit ask -> allow.
	m = pressAll(m, keyOf(tea.KeyShiftTab), keyOf(tea.KeyShiftTab), keyOf(tea.KeyShiftTab)) // Local -> General -> Appearance -> Permissions (wraps)
	if config.Tabs[m.settings.tab] != "Permissions" {
		t.Fatalf("tab = %s", config.Tabs[m.settings.tab])
	}
	m = pressAll(m, keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeyRight)) // bash, read-only bash, write, edit

	next, cmd := m.Update(keyOf(tea.KeyCtrlS))
	m = runAll(t, next.(Model), cmd)
	if m.settings != nil {
		t.Fatal("still open after saving")
	}
	saved := loadCfg(t, path)
	if saved.Local.NumCtx != 20480 || !saved.Local.Think || saved.Local.KeepAlive != "1h" || saved.Permissions.Edit != config.PermAllow {
		t.Errorf("saved local=%+v perms=%+v", saved.Local, saved.Permissions)
	}
	if m.cfg.Local.NumCtx != 20480 || m.cfg.Permissions.Edit != config.PermAllow {
		t.Error("running config not updated")
	}
	if !strings.Contains(m.renderEntries(), "saved 4 setting(s)") {
		t.Errorf("no save note:\n%s", m.renderEntries())
	}
}

func TestSettingsRefusesBadValuesAndAsksBeforeDiscard(t *testing.T) {
	m, path := newSettingsModel(t)
	m = send(t, m, "/settings")
	// Local tab, Ollama address: type an address without http://.
	m = pressAll(m, keyOf(tea.KeyTab), keyOf(tea.KeyEnter), keyOf(tea.KeyCtrlU), runes("localhost:11434"), keyOf(tea.KeyEnter))
	if !m.settings.msgErr || !strings.Contains(m.settings.msg, "http://") || len(m.settings.order) != 0 {
		t.Fatalf("msg=%q order=%v", m.settings.msg, m.settings.order)
	}

	m = pressAll(m, keyOf(tea.KeyDown), keyOf(tea.KeyDown), keyOf(tea.KeyRight)) // a real change
	m = press(m, keyOf(tea.KeyEsc))
	if m.settings == nil || !strings.Contains(m.settings.msg, "Esc again discards") {
		t.Fatal("closed without asking")
	}
	m = press(m, keyOf(tea.KeyEsc))
	if m.settings != nil || loadCfg(t, path).Local.NumCtx != 16384 || m.cfg.Local.NumCtx != 16384 {
		t.Error("discarded changes were applied")
	}
}

func TestSettingsModelsTab(t *testing.T) {
	m, path := newSettingsModel(t)
	m = send(t, m, "/settings")
	for config.Tabs[m.settings.tab] != "Models" {
		m = press(m, keyOf(tea.KeyTab))
	}
	if !strings.Contains(m.View(), "‹ big:8b ›") {
		t.Fatalf("model selector:\n%s", m.View())
	}
	// num_ctx is the first profile row: empty, → takes the first preset.
	m = pressAll(m, keyOf(tea.KeyDown), keyOf(tea.KeyRight))
	if got := m.settings.draft.Models["big:8b"].NumCtx; got != 4096 {
		t.Fatalf("profile num_ctx = %d", got)
	}
	next, cmd := m.Update(keyOf(tea.KeyCtrlS))
	m = runAll(t, next.(Model), cmd)
	if loadCfg(t, path).Models["big:8b"].NumCtx != 4096 || m.effectiveNumCtx() != 4096 {
		t.Error("profile not saved or not applied")
	}
}
