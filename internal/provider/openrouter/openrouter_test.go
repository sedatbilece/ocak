package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

// fakeServer imitates the OpenRouter endpoints ocak uses.
type fakeServer struct {
	t      *testing.T
	mu     sync.Mutex
	hits   map[string]int
	bodies []map[string]any
	auth   []string
	// chat returns the SSE lines for one /chat/completions call, or a status
	// code to fail with.
	chat func(n int) (status int, lines []string)
	key  string // /key response body
}

func newFake(t *testing.T) (*fakeServer, *httptest.Server) {
	f := &fakeServer{t: t, hits: map[string]int{},
		key: `{"data":{"label":"k","usage":1.5,"limit":10,"limit_remaining":8.5}}`}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.hits[r.URL.Path]++
	n := f.hits[r.URL.Path]
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.mu.Unlock()
	switch r.URL.Path {
	case "/models":
		fmt.Fprint(w, `{"data":[
			{"id":"acme/coder","name":"Acme Coder","context_length":131072,
			 "pricing":{"prompt":"0.000003","completion":"0.000015"},
			 "supported_parameters":["tools","reasoning","max_tokens"],
			 "top_provider":{"context_length":131072,"max_completion_tokens":16384},
			 "architecture":{"input_modalities":["text","image"]}},
			{"id":"acme/free","name":"Acme Free","context_length":32768,
			 "pricing":{"prompt":"0","completion":"0"},"supported_parameters":["max_tokens"]}]}`)
	case "/key":
		fmt.Fprint(w, f.key)
	case "/credits":
		fmt.Fprint(w, `{"data":{"total_credits":20,"total_usage":4.25}}`)
	case "/chat/completions":
		var body map[string]any
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		status, lines := f.chat(n)
		if status != 0 && status != 200 {
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"error":{"code":%d,"message":"fake failure %d"}}`, status, status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range lines {
			fmt.Fprintf(w, "%s\n\n", l)
			w.(http.Flusher).Flush()
		}
	default:
		http.NotFound(w, r)
	}
}

func newProvider(t *testing.T, srv *httptest.Server, key string) *Provider {
	p := New(Options{BaseURL: srv.URL, Key: key, Model: "acme/coder", CacheDir: t.TempDir()})
	p.Client().Backoff = time.Millisecond
	return p
}

func collect(t *testing.T, ch <-chan provider.ChatEvent) (text, thinking string, calls []provider.ToolCall, usage *provider.Usage, err error) {
	t.Helper()
	for ev := range ch {
		switch ev.Kind {
		case provider.EventTextDelta:
			text += ev.Text
		case provider.EventThinkingDelta:
			thinking += ev.Text
		case provider.EventToolCall:
			calls = append(calls, *ev.ToolCall)
		case provider.EventUsage:
			usage = ev.Usage
		case provider.EventError:
			err = ev.Err
		}
	}
	return
}

func TestChatStreamsTextReasoningAndCost(t *testing.T) {
	f, srv := newFake(t)
	f.chat = func(int) (int, []string) {
		return 0, []string{
			": OPENROUTER PROCESSING",
			`data: {"choices":[{"delta":{"reasoning":"thinking…"}}]}`,
			`data: {"choices":[{"delta":{"content":"Hello"}}]}`,
			`data: {"choices":[{"delta":{"content":", world"},"finish_reason":"stop"}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":1200,"completion_tokens":40,"cost":0.0042,"prompt_tokens_details":{"cached_tokens":900}}}`,
			"data: [DONE]",
		}
	}
	p := newProvider(t, srv, "sk-test")
	temp := 0.2
	ch, err := p.Chat(context.Background(), provider.ChatRequest{
		Model: "acme/coder", MaxTokens: 512, Temperature: &temp, Reasoning: "medium", Fallbacks: []string{"acme/free"},
		Messages: []provider.Message{{Role: provider.RoleSystem, Content: "sys"}, {Role: provider.RoleUser, Content: "hi"}},
		Tools:    []provider.ToolSpec{{Name: "read", Description: "Read a file", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	text, thinking, _, u, err := collect(t, ch)
	if err != nil || text != "Hello, world" || thinking != "thinking…" {
		t.Fatalf("text=%q thinking=%q err=%v", text, thinking, err)
	}
	if u == nil || u.PromptTokens != 1200 || u.CompletionTokens != 40 || u.CachedTokens != 900 || u.CostUSD != 0.0042 || u.StopReason != "stop" {
		t.Errorf("usage = %+v", u)
	}

	body := f.bodies[0]
	if body["model"] != "acme/coder" || body["stream"] != true || body["max_tokens"] != 512.0 || body["temperature"] != 0.2 {
		t.Errorf("body = %v", body)
	}
	if u, _ := body["usage"].(map[string]any); u["include"] != true {
		t.Errorf("usage not requested: %v", body["usage"])
	}
	if r, _ := body["reasoning"].(map[string]any); r["effort"] != "medium" {
		t.Errorf("reasoning = %v", body["reasoning"])
	}
	if ms, _ := body["models"].([]any); len(ms) != 2 || ms[1] != "acme/free" {
		t.Errorf("fallback models = %v", body["models"])
	}
	tools, _ := body["tools"].([]any)
	if len(tools) != 1 || !strings.Contains(fmt.Sprint(tools[0]), "name:read") {
		t.Errorf("tools = %v", body["tools"])
	}
	if f.auth[len(f.auth)-1] != "Bearer sk-test" {
		t.Errorf("auth header = %q", f.auth)
	}
}

func TestReasoningOnlyForModelsThatSupportIt(t *testing.T) {
	f, srv := newFake(t)
	f.chat = func(int) (int, []string) {
		return 0, []string{`data: {"choices":[{"delta":{"content":"ok"}}]}`, "data: [DONE]"}
	}
	p := newProvider(t, srv, "k")
	for _, c := range []struct{ model, effort string }{{"acme/free", "high"}, {"acme/coder", "off"}} {
		ch, _ := p.Chat(context.Background(), provider.ChatRequest{Model: c.model, Reasoning: c.effort,
			Messages: []provider.Message{{Role: provider.RoleUser, Content: "x"}}})
		collect(t, ch)
	}
	if _, ok := f.bodies[0]["reasoning"]; ok {
		t.Errorf("reasoning sent to a model without it: %v", f.bodies[0]["reasoning"])
	}
	if r, _ := f.bodies[1]["reasoning"].(map[string]any); r["enabled"] != false {
		t.Errorf("off = %v", f.bodies[1]["reasoning"])
	}
}

func TestToolCallsAssembledFromPieces(t *testing.T) {
	f, srv := newFake(t)
	f.chat = func(int) (int, []string) {
		return 0, []string{
			`data: {"choices":[{"delta":{"content":"Reading.","tool_calls":[{"index":0,"id":"tc_a","type":"function","function":{"name":"read","arguments":""}}]}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\": \"ma"}}]}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":1,"id":"tc_b","function":{"name":"edit","arguments":"{\"path\":\"a.go\",\"old\":\"\tx\",\"new\":\"\ty\"}"}}]}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"in.go\"}"}}]},"finish_reason":"tool_calls"}]}`,
			"data: [DONE]",
		}
	}
	p := newProvider(t, srv, "k")
	ch, _ := p.Chat(context.Background(), provider.ChatRequest{Model: "acme/coder", Messages: []provider.Message{{Role: provider.RoleUser, Content: "x"}}})
	text, _, calls, u, err := collect(t, ch)
	if err != nil || text != "Reading." || len(calls) != 2 {
		t.Fatalf("text=%q calls=%+v err=%v", text, calls, err)
	}
	if calls[0].ID != "tc_a" || calls[0].Name != "read" || calls[0].Arguments["path"] != "main.go" {
		t.Errorf("call 0 = %+v", calls[0])
	}
	// The JSON had raw tabs inside strings; they are repaired, not dropped.
	if calls[1].Name != "edit" || calls[1].Arguments["old"] != "\tx" {
		t.Errorf("call 1 = %+v", calls[1])
	}
	if u.StopReason != "tool_calls" {
		t.Errorf("stop = %q", u.StopReason)
	}
}

func TestRetriesAndErrors(t *testing.T) {
	f, srv := newFake(t)
	f.chat = func(n int) (int, []string) {
		if n <= 2 {
			return 503, nil
		}
		return 0, []string{`data: {"choices":[{"delta":{"content":"third time"}}]}`, "data: [DONE]"}
	}
	p := newProvider(t, srv, "k")
	msgs := []provider.Message{{Role: provider.RoleUser, Content: "x"}}
	ch, _ := p.Chat(context.Background(), provider.ChatRequest{Model: "acme/coder", Messages: msgs})
	if text, _, _, _, err := collect(t, ch); err != nil || text != "third time" || f.hits["/chat/completions"] != 3 {
		t.Errorf("retry: text=%q err=%v hits=%d", text, err, f.hits["/chat/completions"])
	}

	// 401 is not retried and says what is wrong.
	f.chat = func(int) (int, []string) { return 401, nil }
	before := f.hits["/chat/completions"]
	ch, _ = p.Chat(context.Background(), provider.ChatRequest{Model: "acme/coder", Messages: msgs})
	_, _, _, _, err := collect(t, ch)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 || !strings.Contains(err.Error(), "API key was rejected") ||
		f.hits["/chat/completions"] != before+1 {
		t.Errorf("401: err=%v hits=%d", err, f.hits["/chat/completions"]-before)
	}

	// An error inside the stream.
	f.chat = func(int) (int, []string) {
		return 0, []string{`data: {"choices":[{"delta":{"content":"par"}}]}`, `data: {"error":{"code":502,"message":"upstream died"}}`}
	}
	ch, _ = p.Chat(context.Background(), provider.ChatRequest{Model: "acme/coder", Messages: msgs})
	if _, _, _, _, err := collect(t, ch); err == nil || !strings.Contains(err.Error(), "upstream died") {
		t.Errorf("stream error: %v", err)
	}
}

func TestNoKey(t *testing.T) {
	_, srv := newFake(t)
	p := newProvider(t, srv, "")
	if _, err := p.Chat(context.Background(), provider.ChatRequest{Model: "acme/coder"}); !errors.Is(err, ErrNoKey) {
		t.Errorf("chat without key: %v", err)
	}
	st, err := p.Status(context.Background())
	if err != nil || st.State != provider.StateError || !strings.Contains(st.Detail, KeyEnv) {
		t.Errorf("status = %+v, %v", st, err)
	}
	// The catalog is public: listing works without a key.
	if ms, err := p.ListModels(context.Background()); err != nil || len(ms) != 2 {
		t.Errorf("models without key: %d, %v", len(ms), err)
	}
}

func TestCatalogInfoAndDiskCache(t *testing.T) {
	f, srv := newFake(t)
	dir := t.TempDir()
	p := New(Options{BaseURL: srv.URL, CacheDir: dir})
	ms, err := p.ListModels(context.Background())
	if err != nil || len(ms) != 2 {
		t.Fatalf("%v %v", ms, err)
	}
	c := ms[0]
	if c.ID != "acme/coder" || c.ContextLength != 131072 || c.MaxOutput != 16384 || !c.SupportsTools || !c.SupportsThink ||
		!c.SupportsVision || c.PricePromptPerM != 3 || c.PriceCompletionPerM != 15 {
		t.Errorf("info = %+v", c)
	}
	if ms[1].SupportsTools || ms[1].PricePromptPerM != 0 {
		t.Errorf("free model = %+v", ms[1])
	}
	// A new provider (next ocak start) reads the disk cache, not the API.
	p2 := New(Options{BaseURL: srv.URL, CacheDir: dir})
	if mi, err := p2.ModelDetails(context.Background(), "acme/free"); err != nil || mi.ContextLength != 32768 {
		t.Errorf("details = %+v, %v", mi, err)
	}
	if f.hits["/models"] != 1 {
		t.Errorf("/models fetched %d times", f.hits["/models"])
	}
	if _, err := p2.ModelDetails(context.Background(), "nope/x"); err == nil || !strings.Contains(err.Error(), "/model") {
		t.Errorf("unknown model: %v", err)
	}
}

func TestCreditFromKeyOrAccount(t *testing.T) {
	f, srv := newFake(t)
	f.chat = func(int) (int, []string) { return 0, []string{"data: [DONE]"} }
	p := newProvider(t, srv, "k")
	st, err := p.Status(context.Background())
	if err != nil || !st.CreditKnown || st.CreditRemainingUSD != 8.5 || st.State != provider.StateReady {
		t.Fatalf("status = %+v, %v", st, err)
	}
	p.Status(context.Background())
	if f.hits["/key"] != 1 {
		t.Errorf("credit not cached: /key hit %d times", f.hits["/key"])
	}
	// After a request the reading is stale and is fetched again.
	ch, _ := p.Chat(context.Background(), provider.ChatRequest{Model: "acme/coder", Messages: []provider.Message{{Role: provider.RoleUser, Content: "x"}}})
	collect(t, ch)
	p.Status(context.Background())
	if f.hits["/key"] != 2 {
		t.Errorf("credit not refreshed after a request: /key hit %d times", f.hits["/key"])
	}

	// A key without its own limit: the account balance.
	f.key = `{"data":{"label":"k","usage":3,"limit":null,"limit_remaining":null}}`
	p2 := newProvider(t, srv, "k")
	if st, _ := p2.Status(context.Background()); st.CreditRemainingUSD != 15.75 {
		t.Errorf("account credit = %v", st.CreditRemainingUSD)
	}
}

func TestWireMessages(t *testing.T) {
	// Two Ollama-style turns, both numbering from call_1; a cancelled call;
	// a tool result with no call (left over after compaction).
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"},
		{Role: provider.RoleTool, ToolName: "read", Content: "orphan"},
		{Role: provider.RoleUser, Content: "q1"},
		{Role: provider.RoleAssistant, Thinking: "secret", ToolCalls: []provider.ToolCall{
			{ID: "call_1", Name: "read", Arguments: map[string]any{"path": "a"}},
			{ID: "call_2", Name: "read", Arguments: map[string]any{"path": "b"}}}},
		{Role: provider.RoleTool, ToolCallID: "call_2", Content: "B"},
		{Role: provider.RoleTool, ToolCallID: "call_1", Content: "A"},
		{Role: provider.RoleAssistant, Content: "next", ToolCalls: []provider.ToolCall{{ID: "call_1", Name: "edit"}}},
		{Role: provider.RoleUser, Content: "q2"}, // the edit was cancelled: no result
	}
	w := toWireMessages(msgs)
	var got []string
	for _, m := range w {
		s := m.Role
		if c, ok := m.Content.(*string); ok && c != nil {
			s += ":" + *c
		}
		for _, tc := range m.ToolCalls {
			s += " " + tc.ID + "=" + tc.Function.Name + tc.Function.Arguments
		}
		if m.ToolCallID != "" {
			s += " ->" + m.ToolCallID
		}
		got = append(got, s)
	}
	want := []string{
		"system:sys",
		"user:[read result]\norphan",
		"user:q1",
		`assistant call_1=read{"path":"a"} call_2=read{"path":"b"}`,
		"tool:B ->call_2",
		"tool:A ->call_1",
		"assistant:next call_3=edit{}",
		"tool:Error: no result (the call was not run). ->call_3",
		"user:q2",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, m := range w {
		if c, ok := m.Content.(*string); ok && strings.Contains(*c, "secret") {
			t.Error("thinking was sent")
		}
	}
}

func TestCacheBreakpointsOnlyWhereNeeded(t *testing.T) {
	f, srv := newFake(t)
	f.chat = func(int) (int, []string) { return 0, []string{"data: [DONE]"} }
	p := newProvider(t, srv, "k")
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"},
		{Role: provider.RoleUser, Content: "q1"},
		{Role: provider.RoleAssistant, Content: "a1"},
		{Role: provider.RoleUser, Content: "q2"},
	}
	for _, model := range []string{"anthropic/claude-x", "deepseek/x"} {
		ch, _ := p.Chat(context.Background(), provider.ChatRequest{Model: model, Messages: msgs})
		collect(t, ch)
	}
	marked := func(body map[string]any) []int {
		var out []int
		for i, m := range body["messages"].([]any) {
			if parts, ok := m.(map[string]any)["content"].([]any); ok &&
				strings.Contains(fmt.Sprint(parts), "cache_control:map[type:ephemeral]") {
				out = append(out, i)
			}
		}
		return out
	}
	if got := marked(f.bodies[0]); fmt.Sprint(got) != "[0 3]" {
		t.Errorf("anthropic breakpoints at %v, want system and last user message", got)
	}
	if got := marked(f.bodies[1]); len(got) != 0 {
		t.Errorf("deepseek got breakpoints at %v", got)
	}
}
