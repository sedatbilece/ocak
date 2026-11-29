package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

// localProv is a fake provider that behaves like Ollama: several models,
// SetModel, and per-model details. It records the last chat request.
type localProv struct {
	*fake.Provider
	mu      sync.Mutex
	model   string
	lastReq provider.ChatRequest
}

func newLocalProv() *localProv { return &localProv{Provider: &fake.Provider{ContextLength: 16384}} }

func (p *localProv) Name() string { return "ollama" }

func (p *localProv) SetModel(id string) { p.mu.Lock(); p.model = id; p.mu.Unlock() }

func (p *localProv) ListModels(context.Context) ([]provider.ModelInfo, error) {
	return []provider.ModelInfo{
		{ID: "small:4b", SizeBytes: 2 << 30, Quantization: "Q4_K_M"},
		{ID: "big:8b", SizeBytes: 5 << 30, Quantization: "Q4_K_M"},
	}, nil
}

func (p *localProv) ModelDetails(_ context.Context, id string) (provider.ModelInfo, error) {
	ctx := 40960
	if id == "small:4b" {
		ctx = 8192
	}
	return provider.ModelInfo{ID: id, ContextLength: ctx, SupportsThink: true}, nil
}

func (p *localProv) Status(context.Context) (provider.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return provider.Status{Model: p.model, State: provider.StateUnloaded}, nil
}

func (p *localProv) Chat(ctx context.Context, req provider.ChatRequest) (<-chan provider.ChatEvent, error) {
	p.mu.Lock()
	p.lastReq = req
	p.mu.Unlock()
	return p.Provider.Chat(ctx, req)
}

// runAll executes cmd and feeds every resulting message (except ticks) back
// into the model, following batches and follow-up commands.
func runAll(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 500; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case statusMsg, modelsMsg, detailsMsg, streamEventMsg, cloudInfoMsg, localCompactedMsg:
			next, nc := m.Update(msg)
			m = next.(Model)
			queue = append(queue, nc)
		}
	}
	return m
}

func newLocalModel(t *testing.T, cfg config.Config, path string) (Model, *localProv) {
	t.Helper()
	p := newLocalProv()
	m := New(Options{Config: cfg, Provider: p, ConfigPath: path, Version: "test", Workdir: `C:\work`})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)
	return runAll(t, m, m.Init()), p
}

func TestAutoSelectsFirstModelWhenNoneConfigured(t *testing.T) {
	m, p := newLocalModel(t, config.Default(), "")
	if m.cfg.Local.Model != "small:4b" || p.model != "small:4b" {
		t.Fatalf("model = %q / provider %q", m.cfg.Local.Model, p.model)
	}
	if m.modelInfo.ContextLength != 8192 {
		t.Errorf("details not loaded: %+v", m.modelInfo)
	}
	// 16K configured, model max 8K: the request is capped and the user told.
	if m.effectiveNumCtx() != 8192 {
		t.Errorf("num_ctx = %d", m.effectiveNumCtx())
	}
	if !strings.Contains(m.renderEntries(), "above small:4b's maximum") {
		t.Error("no clamp note")
	}
}

func TestRequestCarriesLocalParamsAndSystemPrompt(t *testing.T) {
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	m, p := newLocalModel(t, cfg, "")
	m = typeText(m, "merhaba")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runAll(t, next.(Model), cmd)

	r := p.lastReq
	if r.Model != "big:8b" || r.NumCtx != 16384 || r.MaxTokens != 2048 || r.KeepAlive != "30m" {
		t.Fatalf("request = %+v", r)
	}
	if r.Think == nil || *r.Think {
		t.Errorf("think = %v", r.Think)
	}
	if len(r.Messages) != 2 || r.Messages[0].Role != provider.RoleSystem ||
		!strings.Contains(r.Messages[0].Content, `C:\work`) {
		t.Fatalf("messages = %+v", r.Messages)
	}
	if len(m.history) != 2 {
		t.Errorf("system prompt leaked into history: %d messages", len(m.history))
	}
}

func TestModelCommandSelectsAndSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	m, p := newLocalModel(t, cfg, path)
	m.cfg.General.Mode = config.ModePlan // runtime change that must not be saved

	m = typeText(m, "/model small:4b")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runAll(t, next.(Model), cmd)

	if m.cfg.Local.Model != "small:4b" || p.model != "small:4b" || m.modelInfo.ContextLength != 8192 {
		t.Fatalf("model=%q prov=%q info=%+v", m.cfg.Local.Model, p.model, m.modelInfo)
	}
	saved, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Local.Model != "small:4b" || saved.General.Mode != config.ModeBuild {
		t.Errorf("saved model=%q mode=%q", saved.Local.Model, saved.General.Mode)
	}
}

func openPickerWith(t *testing.T, cmdText string, path string) (Model, *localProv) {
	t.Helper()
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	if path != "" {
		if err := config.Save(path, cfg); err != nil {
			t.Fatal(err)
		}
	}
	m, p := newLocalModel(t, cfg, path)
	m = typeText(m, cmdText)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runAll(t, next.(Model), cmd)
	if m.picker == nil {
		t.Fatalf("%s did not open the picker", cmdText)
	}
	return m, p
}

func TestModelAndModelsOpenPickerOnCurrentModel(t *testing.T) {
	for _, c := range []string{"/model", "/models"} {
		m, _ := openPickerWith(t, c, "")
		if mi, _ := m.picker.selected(); mi.ID != "big:8b" {
			t.Errorf("%s: cursor on %q, want current model", c, mi.ID)
		}
		v := m.View()
		if !strings.Contains(v, "Select local model") || !strings.Contains(v, "small:4b") {
			t.Errorf("%s: picker not rendered:\n%s", c, v)
		}
	}
}

func TestPickerKeyboardSelectsAndSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	m, p := openPickerWith(t, "/model", path)

	m = press(m, tea.KeyMsg{Type: tea.KeyDown}) // wraps from the last row to the first
	if mi, _ := m.picker.selected(); mi.ID != "small:4b" {
		t.Fatalf("after down: %q", mi.ID)
	}
	m = press(m, runes("x")) // keys go to the picker, not the input
	if m.ta.Value() != "" {
		t.Fatal("picker leaked keys to the input")
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyBackspace})

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runAll(t, next.(Model), cmd)
	if m.picker != nil {
		t.Fatal("picker still open after enter")
	}
	if m.cfg.Local.Model != "small:4b" || p.model != "small:4b" || m.modelInfo.ContextLength != 8192 {
		t.Fatalf("model=%q prov=%q info=%+v", m.cfg.Local.Model, p.model, m.modelInfo)
	}
	saved, _, _ := config.Load(path)
	if saved.Local.Model != "small:4b" {
		t.Errorf("saved model = %q", saved.Local.Model)
	}
}

func TestPickerFilterAndEsc(t *testing.T) {
	m, _ := openPickerWith(t, "/models", "")
	m = press(m, runes("sma"))
	if vis := m.picker.visible(); len(vis) != 1 || vis[0].ID != "small:4b" {
		t.Fatalf("filtered = %+v", vis)
	}
	m = press(m, runes("zzz"))
	if _, ok := m.picker.selected(); ok {
		t.Fatal("selection with no matches")
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker != nil || m.cfg.Local.Model != "big:8b" {
		t.Fatalf("esc: picker=%v model=%q", m.picker, m.cfg.Local.Model)
	}
}

func TestPickerScrollsLongLists(t *testing.T) {
	var ms []provider.ModelInfo
	for i := 0; i < 20; i++ {
		ms = append(ms, provider.ModelInfo{ID: fmt.Sprintf("m%02d", i)})
	}
	p := newModelPicker(ms, "m15")
	if p.cursor != 15 || p.offset > 15 || p.offset+pickerRows <= 15 {
		t.Fatalf("cursor=%d offset=%d", p.cursor, p.offset)
	}
	p.move(-15)
	if p.cursor != 0 || p.offset != 0 {
		t.Fatalf("after moving to top: cursor=%d offset=%d", p.cursor, p.offset)
	}
}

func TestSideSwitchChangesProvider(t *testing.T) {
	local, cloud := newLocalProv(), &fake.Provider{ContextLength: 1000}
	cfg := config.Default()
	cfg.Local.Model = "big:8b"
	m := New(Options{Config: cfg, Providers: map[config.Side]provider.Provider{
		config.SideLocal: local, config.SideCloud: cloud}, Version: "test"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.prov != provider.Provider(cloud) {
		t.Fatalf("provider after switch = %s", m.prov.Name())
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.prov != provider.Provider(local) {
		t.Fatalf("provider after switching back = %s", m.prov.Name())
	}
}
