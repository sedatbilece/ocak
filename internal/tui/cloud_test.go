package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/secret"
)

// fakeCloud imitates the OpenRouter provider for UI tests: a catalog with
// prices, a key, credit, and replies that cost money.
type fakeCloud struct {
	mu       sync.Mutex
	model    string
	key      string
	cost     float64 // USD per reply
	reply    string
	requests []provider.ChatRequest
}

func (f *fakeCloud) Name() string { return "openrouter" }

var fakeCatalog = []provider.ModelInfo{
	{ID: "acme/coder", ContextLength: 131072, SupportsTools: true, SupportsThink: true, PricePromptPerM: 3, PriceCompletionPerM: 15},
	{ID: "acme/free", ContextLength: 32768, SupportsTools: true},
	{ID: "acme/chat", ContextLength: 200000, PricePromptPerM: 0.5, PriceCompletionPerM: 1},
	{ID: "openrouter/auto", ContextLength: 2000000, SupportsTools: true, PriceVaries: true},
}

func (f *fakeCloud) ListModels(context.Context) ([]provider.ModelInfo, error) {
	return fakeCatalog, nil
}

func (f *fakeCloud) ModelDetails(_ context.Context, id string) (provider.ModelInfo, error) {
	for _, mi := range fakeCatalog {
		if mi.ID == id {
			return mi, nil
		}
	}
	return provider.ModelInfo{}, os.ErrNotExist
}

func (f *fakeCloud) Status(context.Context) (provider.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.key == "" {
		return provider.Status{Model: f.model, State: provider.StateError, Detail: "no key"}, nil
	}
	return provider.Status{Model: f.model, State: provider.StateReady, CreditRemainingUSD: 9.5, CreditKnown: true}, nil
}

func (f *fakeCloud) Chat(ctx context.Context, req provider.ChatRequest) (<-chan provider.ChatEvent, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	reply, cost := f.reply, f.cost
	f.mu.Unlock()
	if reply == "" {
		reply = "ok"
	}
	out := make(chan provider.ChatEvent, 3)
	out <- provider.ChatEvent{Kind: provider.EventTextDelta, Text: reply}
	out <- provider.ChatEvent{Kind: provider.EventUsage, Usage: &provider.Usage{PromptTokens: 1000, CompletionTokens: 20, CachedTokens: 750, CostUSD: cost}}
	out <- provider.ChatEvent{Kind: provider.EventDone}
	close(out)
	return out, nil
}

func (f *fakeCloud) SetModel(id string) { f.mu.Lock(); f.model = id; f.mu.Unlock() }
func (f *fakeCloud) SetKey(k string)    { f.mu.Lock(); f.key = k; f.mu.Unlock() }
func (f *fakeCloud) HasKey() bool       { f.mu.Lock(); defer f.mu.Unlock(); return f.key != "" }
func (f *fakeCloud) KeyTail() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.key) < 4 {
		return ""
	}
	return "…" + f.key[len(f.key)-4:]
}

// newCloudModel starts on the cloud side with acme/coder selected.
func newCloudModel(t *testing.T, cloud *fakeCloud, edit func(*config.Config)) Model {
	t.Helper()
	cfg := config.Default()
	cfg.General.Side = config.SideCloud
	cfg.Cloud.Model = "acme/coder"
	if edit != nil {
		edit(&cfg)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Config: cfg, Version: "test", Workdir: dir, ConfigPath: path, KeyPath: secret.Path(path),
		Providers: map[config.Side]provider.Provider{config.SideLocal: newLocalProv(), config.SideCloud: cloud}})
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m = next.(Model)
	return runAll(t, m, tea.Batch(cmd, m.startupCmds()))
}

func TestCloudCostStatusAndBudget(t *testing.T) {
	cloud := &fakeCloud{key: "sk-or-test-abcd", cost: 0.006}
	m := newCloudModel(t, cloud, func(c *config.Config) { c.Cloud.MaxSessionUSD = 0.01 })
	if m.modelInfo.ID != "acme/coder" || m.newAgent().Ctx != m.ctxCloud || m.ctxCloud.NumCtx != 131072 || m.ctxCloud.CompactAt != cloudCompactAt {
		t.Fatalf("cloud context manager: info=%+v ctx=%+v", m.modelInfo, m.ctxCloud)
	}

	m = send(t, m, "first")
	status := renderStatus(m.statusInfo(), 160)
	for _, want := range []string{"req $0.0060", "session $0.0060/$0.010", "credit $9.50", "cache 75%", "128K"} {
		if !strings.Contains(status, want) {
			t.Errorf("status bar lacks %q:\n%s", want, status)
		}
	}

	// The second reply passes the $0.01 budget: the turn stops, new messages are refused.
	m = send(t, m, "second")
	if !strings.Contains(m.renderEntries(), "session budget reached") || len(cloud.requests) != 2 {
		t.Fatalf("budget not enforced (requests %d):\n%s", len(cloud.requests), m.renderEntries())
	}
	m = send(t, m, "third")
	if len(cloud.requests) != 2 || m.ta.Value() != "" || m.heldMessage != "third" {
		t.Errorf("over budget: requests %d, input %q, held %q", len(cloud.requests), m.ta.Value(), m.heldMessage)
	}
	m = send(t, m, "/budget 0.05")
	if m.ta.Value() != "third" || !strings.Contains(m.renderEntries(), "raised to $0.06") {
		t.Fatalf("after /budget: input %q\n%s", m.ta.Value(), m.renderEntries())
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // send the restored message
	m = runAll(t, next.(Model), cmd)
	if n := len(cloud.requests); n != 3 || cloud.requests[2].Messages[len(cloud.requests[2].Messages)-1].Content != "third" {
		t.Errorf("restored message not sent: %d requests", n)
	}

	// The request carries the cloud settings.
	req := cloud.requests[2]
	if req.Reasoning != "medium" || req.MaxTokens != 8192 || req.NumCtx != 0 || req.Think != nil ||
		!strings.Contains(req.Messages[0].Content, "You complete software tasks by using tools") {
		t.Errorf("cloud request = %+v", req)
	}
}

func TestCloudPickerFiltersAndPrices(t *testing.T) {
	p := newModelPicker(fakeCatalog, "acme/coder")
	p.cloud = true
	ids := func() string {
		var s []string
		for _, mi := range p.visible() {
			s = append(s, mi.ID)
		}
		return strings.Join(s, ",")
	}
	for filter, want := range map[string]string{
		"+tools":       "acme/coder,acme/free,openrouter/auto",
		"+free":        "acme/free", // the router's price varies: not free
		"+tools 100k":  "acme/coder,openrouter/auto",
		"acme +think":  "acme/coder",
		"chat":         "acme/chat",
		"+tools +free": "acme/free",
	} {
		p.setFilter(filter)
		if got := ids(); got != want {
			t.Errorf("filter %q = %s, want %s", filter, got, want)
		}
	}
	if s := priceText(fakeCatalog[0]); strings.TrimSpace(s) != "$3/$15" {
		t.Errorf("price = %q", s)
	}
	if strings.TrimSpace(priceText(fakeCatalog[3])) != "varies" || strings.TrimSpace(priceText(fakeCatalog[1])) != "free" {
		t.Error("router or free price text")
	}

	// Selecting on the cloud side saves cloud.model, not local.model.
	cloud := &fakeCloud{key: "k"}
	m := newCloudModel(t, cloud, nil)
	m = send(t, m, "/model")
	if m.picker == nil || !m.picker.cloud || !strings.Contains(m.pickerView(140), "Select cloud model") {
		t.Fatal("cloud picker did not open")
	}
	m = typeText(m, "chat")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runAll(t, next.(Model), cmd)
	saved, _, _ := config.Load(m.opts.ConfigPath)
	if m.cfg.Cloud.Model != "acme/chat" || saved.Cloud.Model != "acme/chat" || saved.Local.Model != "" || cloud.model != "acme/chat" {
		t.Errorf("selected %q, saved cloud %q local %q", m.cfg.Cloud.Model, saved.Cloud.Model, saved.Local.Model)
	}
	if !strings.Contains(m.renderEntries(), "does not support tool calls") {
		t.Error("no warning for a model without tools")
	}
}

func TestSwitchDialogShowsCost(t *testing.T) {
	cloud := &fakeCloud{key: "k"}
	cfg := config.Default()
	cfg.Cloud.Model = "acme/coder"
	m := New(Options{Config: cfg, Version: "test",
		Providers: map[config.Side]provider.Provider{config.SideLocal: newLocalProv(), config.SideCloud: cloud}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m = next.(Model)
	m.history = []provider.Message{{Role: provider.RoleUser, Content: strings.Repeat("x", 40000)}} // ~10K tokens
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = runAll(t, next.(Model), cmd)
	view := m.confirmView(140)
	if m.confirm == nil || !strings.Contains(view, "acme/coder ($3 per 1M input tokens)") || !strings.Contains(view, "costs about $0.03") {
		t.Errorf("dialog:\n%s", view)
	}
	m = press(m, runes("s"))
	if !strings.Contains(m.renderEntries(), "sent to OpenRouter and the model provider") {
		t.Error("no cloud data notice")
	}
}

func TestCloudToLocalCompactsWithCloudModel(t *testing.T) {
	cloud := &fakeCloud{key: "k", cost: 0.002, reply: "The user and the assistant edited big.go together."}
	m := newCloudModel(t, cloud, nil)
	for i := 0; i < 12; i++ { // ~36K tokens: far over the local 16K window
		m.history = append(m.history,
			provider.Message{Role: provider.RoleUser, Content: "question " + strings.Repeat("y", 6000)},
			provider.Message{Role: provider.RoleAssistant, Content: "answer " + strings.Repeat("z", 6000)})
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = next.(Model)
	if !m.compacting || m.cfg.General.Side != config.SideCloud {
		t.Fatal("did not start compacting before the switch")
	}
	m = runAll(t, m, cmd)
	if m.cfg.General.Side != config.SideLocal || m.compacting {
		t.Fatalf("side after compaction = %s", m.cfg.General.Side)
	}
	if len(cloud.requests) == 0 || cloud.requests[0].Model != "acme/coder" {
		t.Fatal("the cloud model did not summarize")
	}
	if !strings.Contains(m.history[0].Content, "edited big.go together") || len(m.history) >= 24 {
		t.Errorf("history after compaction: %d messages, first %q", len(m.history), m.history[0].Content)
	}
	if m.sessionCost <= 0 {
		t.Error("the summary's cost was not counted")
	}
}

func TestKeyDialogSavesEncryptedKey(t *testing.T) {
	cloud := &fakeCloud{}
	m := newCloudModel(t, cloud, nil)
	if !strings.Contains(m.renderEntries(), "type /key") {
		t.Error("no hint to enter a key")
	}
	m = send(t, m, "/key")
	if m.keyDlg == nil {
		t.Fatal("/key did not open")
	}
	const key = "sk-or-v1-0123456789zzzz"
	m = typeText(m, key)
	if strings.Contains(m.keyDialogView(140), key) {
		t.Error("the dialog shows the key")
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runAll(t, next.(Model), cmd)
	if m.keyDlg != nil || cloud.key != key || m.keySource != "saved" {
		t.Fatalf("key not applied: dialog=%v source=%q", m.keyDlg != nil, m.keySource)
	}
	if strings.Contains(m.renderEntries(), key) || !strings.Contains(m.renderEntries(), "…zzzz") {
		t.Errorf("entries reveal the key or lack the mask:\n%s", m.renderEntries())
	}
	data, err := os.ReadFile(m.opts.KeyPath)
	if err != nil || strings.Contains(string(data), key) {
		t.Fatalf("key file: %v, plaintext=%v", err, strings.Contains(string(data), key))
	}
	if got, _ := secret.Load(m.opts.KeyPath); got != key {
		t.Error("saved key does not load back")
	}
	if !strings.Contains(m.keyStatus(), "…zzzz saved") {
		t.Errorf("status = %q", m.keyStatus())
	}
	m = send(t, m, "/key clear")
	if _, err := os.Stat(m.opts.KeyPath); !os.IsNotExist(err) || cloud.key != "" {
		t.Error("/key clear left the key")
	}
}

func TestBuildRequestTurnsMissingToolsIntoNotes(t *testing.T) {
	cloud := &fakeCloud{key: "k"}
	m := newCloudModel(t, cloud, nil)
	m.cfg.Cloud.Tools = []string{"read"}
	m.history = []provider.Message{
		{Role: provider.RoleUser, Content: "q"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "1", Name: "bash", Arguments: map[string]any{"command": "ls"}}}},
		{Role: provider.RoleTool, ToolCallID: "1", ToolName: "bash", Content: "a.go"},
	}
	req := m.buildRequest(m.newAgent())
	if len(req.Messages[2].ToolCalls) != 0 || !strings.Contains(req.Messages[2].Content, "[called bash") ||
		req.Messages[3].Role != provider.RoleUser {
		t.Errorf("messages = %+v", req.Messages[1:])
	}
	if len(m.history[1].ToolCalls) != 1 {
		t.Error("the stored history was changed")
	}
}

func TestFavoriteModelsAreStarredFirstAndSaved(t *testing.T) {
	cloud := &fakeCloud{key: "k"}
	m := newCloudModel(t, cloud, nil)
	m = send(t, m, "/model")
	m = typeText(m, "chat")
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlF}) // star acme/chat
	m = press(m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = press(m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = press(m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = press(m, tea.KeyMsg{Type: tea.KeyBackspace})
	vis := m.picker.visible()
	if vis[0].ID != "acme/chat" || !strings.Contains(m.pickerView(140), "★ acme/chat") {
		t.Fatalf("favorite not first: %v\n%s", vis[0].ID, m.pickerView(140))
	}
	saved, _, _ := config.Load(m.opts.ConfigPath)
	if strings.Join(saved.Cloud.FavoriteModels, ",") != "acme/chat" {
		t.Errorf("saved favorites = %v", saved.Cloud.FavoriteModels)
	}
	m.picker.setFilter("+fav")
	if v := m.picker.visible(); len(v) != 1 || v[0].ID != "acme/chat" {
		t.Errorf("+fav = %v", v)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlF}) // unstar
	saved, _, _ = config.Load(m.opts.ConfigPath)
	if len(saved.Cloud.FavoriteModels) != 0 || len(m.picker.visible()) != 0 {
		t.Errorf("unstar: saved %v, visible %d", saved.Cloud.FavoriteModels, len(m.picker.visible()))
	}
	// The next picker reads the favorites from the config.
	m.cfg.Cloud.FavoriteModels = []string{"acme/free"}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = send(t, m, "/model")
	if m.picker.visible()[0].ID != "acme/free" {
		t.Error("favorites from the config are not first")
	}
}

// On Windows a held Ctrl key arrives as the rune \x00 before Ctrl+F; it must
// not become a filter that hides every model (then Ctrl+F stars nothing).
func TestCtrlPressDoesNotFilterPicker(t *testing.T) {
	cloud := &fakeCloud{key: "k"}
	m := newCloudModel(t, cloud, nil)
	m = send(t, m, "/model")
	nul := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0}}
	m = press(m, nul)
	m = press(m, nul)
	if m.picker.filter != "" {
		t.Fatalf("filter = %q", m.picker.filter)
	}
	sel, ok := m.picker.selected()
	if !ok {
		t.Fatal("no model under the cursor")
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	saved, _, _ := config.Load(m.opts.ConfigPath)
	if strings.Join(saved.Cloud.FavoriteModels, ",") != sel.ID {
		t.Errorf("saved favorites = %v, want %s", saved.Cloud.FavoriteModels, sel.ID)
	}
	// The same rune must not reach the chat input either.
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = press(m, nul)
	if v := m.ta.Value(); v != "" {
		t.Errorf("input = %q", v)
	}
}
