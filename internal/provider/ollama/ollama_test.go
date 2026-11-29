package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

// qwen3Show mirrors a real /api/show response for huihui_ai/qwen3-abliterated:8b.
const qwen3Show = `{
  "details": {"family": "qwen3", "parameter_size": "8.2B", "quantization_level": "Q4_K_M"},
  "capabilities": ["completion", "tools", "thinking"],
  "model_info": {
    "general.architecture": "qwen3",
    "qwen3.attention.head_count": 32,
    "qwen3.attention.head_count_kv": 8,
    "qwen3.attention.key_length": 128,
    "qwen3.block_count": 36,
    "qwen3.context_length": 40960,
    "qwen3.embedding_length": 4096
  }
}`

const qwen3Tags = `{"models":[{"name":"qwen3:8b","model":"qwen3:8b","size":5027793060,
  "details":{"parameter_size":"8.2B","quantization_level":"Q4_K_M"}}]}`

// fakeServer serves canned Ollama responses and records the last /api/chat body.
type fakeServer struct {
	*httptest.Server
	chatBody   chatRequest
	chatStream []string // NDJSON lines
	chatStatus int
	ps         string
	show       string
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{ps: `{"models":[]}`, show: qwen3Show}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, qwen3Tags)
		case "/api/show":
			io.WriteString(w, f.show)
		case "/api/ps":
			io.WriteString(w, f.ps)
		case "/api/chat":
			if err := json.NewDecoder(r.Body).Decode(&f.chatBody); err != nil {
				t.Errorf("decode chat body: %v", err)
			}
			if f.chatStatus != 0 {
				w.WriteHeader(f.chatStatus)
			}
			for _, l := range f.chatStream {
				io.WriteString(w, l+"\n")
				w.(http.Flusher).Flush()
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func collect(t *testing.T, ch <-chan provider.ChatEvent) []provider.ChatEvent {
	t.Helper()
	var evs []provider.ChatEvent
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return evs
			}
			evs = append(evs, ev)
		case <-timeout:
			t.Fatal("stream did not close")
		}
	}
}

func TestModelDetailsFromShow(t *testing.T) {
	f := newFakeServer(t)
	p := New(f.URL, "qwen3:8b")
	mi, err := p.ModelDetails(context.Background(), "qwen3:8b")
	if err != nil {
		t.Fatal(err)
	}
	want := provider.ArchInfo{Layers: 36, KVHeads: 8, HeadDim: 128, KeyLen: 128}
	if mi.ContextLength != 40960 || mi.Arch != want {
		t.Errorf("ctx=%d arch=%+v", mi.ContextLength, mi.Arch)
	}
	if !mi.SupportsTools || !mi.SupportsThink || mi.SupportsVision {
		t.Errorf("capabilities: %+v", mi)
	}
	if mi.SizeBytes != 5027793060 || mi.Quantization != "Q4_K_M" {
		t.Errorf("size=%d quant=%q", mi.SizeBytes, mi.Quantization)
	}
}

func TestHeadDimFallbackAndPerLayerHeads(t *testing.T) {
	mi := infoFromShow("x", showResponse{ModelInfo: map[string]any{
		"general.architecture":       "llama",
		"llama.attention.head_count": float64(32),
		"llama.embedding_length":     float64(4096),
		// Some architectures list KV heads per layer.
		"llama.attention.head_count_kv": []any{float64(8), float64(4), float64(8)},
	}})
	if mi.Arch.HeadDim != 128 || mi.Arch.KVHeads != 8 {
		t.Errorf("arch = %+v", mi.Arch)
	}
}

func TestChatSendsOptionsAndStreams(t *testing.T) {
	f := newFakeServer(t)
	f.chatStream = []string{
		`{"message":{"role":"assistant","content":"","thinking":"hmm"},"done":false}`,
		`{"message":{"role":"assistant","content":"Mer"},"done":false}`,
		`{"message":{"role":"assistant","content":"haba"},"done":false}`,
		`{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop",` +
			`"prompt_eval_count":120,"eval_count":40,"eval_duration":1000000000}`,
	}
	p := New(f.URL, "qwen3:8b")
	think, temp := false, 0.6
	ch, err := p.Chat(context.Background(), provider.ChatRequest{
		Model: "qwen3:8b",
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: "sys"},
			{Role: provider.RoleUser, Content: "hi"},
			{Role: provider.RoleAssistant, Content: "hello", Thinking: "old reasoning"},
			{Role: provider.RoleUser, Content: "merhaba"},
		},
		MaxTokens: 2048, NumCtx: 16384, KeepAlive: "30m", Think: &think, Temperature: &temp,
	})
	if err != nil {
		t.Fatal(err)
	}
	evs := collect(t, ch)

	b := f.chatBody
	if !b.Stream || b.Options.NumCtx != 16384 || b.Options.NumPredict != 2048 || b.KeepAlive != "30m" {
		t.Errorf("request options = %+v", b)
	}
	if b.Think == nil || *b.Think {
		t.Errorf("think should be sent as false for a thinking model, got %v", b.Think)
	}
	if b.Options.Temperature == nil || *b.Options.Temperature != 0.6 {
		t.Errorf("temperature = %v", b.Options.Temperature)
	}
	for _, m := range b.Messages {
		if m.Thinking != "" {
			t.Errorf("thinking re-sent: %+v", m)
		}
	}

	var text, thinking string
	var usage *provider.Usage
	var done bool
	for _, ev := range evs {
		switch ev.Kind {
		case provider.EventTextDelta:
			text += ev.Text
		case provider.EventThinkingDelta:
			thinking += ev.Text
		case provider.EventUsage:
			usage = ev.Usage
		case provider.EventDone:
			done = true
		case provider.EventError:
			t.Fatalf("error event: %v", ev.Err)
		}
	}
	if text != "Merhaba" || thinking != "hmm" || !done {
		t.Errorf("text=%q thinking=%q done=%v", text, thinking, done)
	}
	if usage == nil || usage.PromptTokens != 120 || usage.CompletionTokens != 40 || usage.StopReason != "stop" {
		t.Fatalf("usage = %+v", usage)
	}
	if tps := usage.TokensPerSecond(); tps != 40 {
		t.Errorf("tok/s = %v", tps)
	}
}

func TestThinkOmittedForModelsWithoutThinking(t *testing.T) {
	f := newFakeServer(t)
	f.show = strings.Replace(qwen3Show, `, "thinking"`, "", 1)
	f.chatStream = []string{`{"message":{"content":"ok"},"done":true}`}
	p := New(f.URL, "qwen3:8b")
	think := true
	ch, err := p.Chat(context.Background(), provider.ChatRequest{Model: "qwen3:8b", Think: &think})
	if err != nil {
		t.Fatal(err)
	}
	collect(t, ch)
	if f.chatBody.Think != nil {
		t.Errorf("think sent to a model without thinking: %v", *f.chatBody.Think)
	}
}

func TestChatToolCalls(t *testing.T) {
	f := newFakeServer(t)
	f.chatStream = []string{
		`{"message":{"content":"","tool_calls":[{"function":{"name":"read","arguments":{"path":"a.go"}}}]},"done":false}`,
		`{"message":{"content":""},"done":true,"prompt_eval_count":10,"eval_count":5}`,
	}
	p := New(f.URL, "qwen3:8b")
	ch, _ := p.Chat(context.Background(), provider.ChatRequest{Model: "qwen3:8b"})
	var call *provider.ToolCall
	for _, ev := range collect(t, ch) {
		if ev.Kind == provider.EventToolCall {
			call = ev.ToolCall
		}
	}
	if call == nil || call.Name != "read" || call.Arguments["path"] != "a.go" || call.ID == "" {
		t.Fatalf("tool call = %+v", call)
	}
}

func TestChatErrors(t *testing.T) {
	f := newFakeServer(t)
	f.chatStatus = http.StatusNotFound
	f.chatStream = []string{`{"error":"model \"nope\" not found, try pulling it first"}`}
	p := New(f.URL, "nope")
	ch, err := p.Chat(context.Background(), provider.ChatRequest{Model: "nope"})
	if err != nil {
		t.Fatal(err)
	}
	evs := collect(t, ch)
	if len(evs) != 1 || evs[0].Kind != provider.EventError || !strings.Contains(evs[0].Err.Error(), "not found") {
		t.Fatalf("events = %+v", evs)
	}

	// An error in the middle of a 200 stream.
	f.chatStatus = 0
	f.chatStream = []string{`{"message":{"content":"a"},"done":false}`, `{"error":"out of memory"}`}
	ch, _ = p.Chat(context.Background(), provider.ChatRequest{Model: "nope"})
	evs = collect(t, ch)
	last := evs[len(evs)-1]
	if last.Kind != provider.EventError || !strings.Contains(last.Err.Error(), "out of memory") {
		t.Fatalf("events = %+v", evs)
	}
}

func TestChatRequiresModel(t *testing.T) {
	if _, err := New("http://127.0.0.1:1", "").Chat(context.Background(), provider.ChatRequest{}); err == nil {
		t.Fatal("expected error for empty model")
	}
}

func TestUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there now
	_, err := New(url, "m").Status(context.Background())
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v", err)
	}
}

func TestStatus(t *testing.T) {
	f := newFakeServer(t)
	p := New(f.URL, "qwen3:8b")

	st, err := p.Status(context.Background())
	if err != nil || st.State != provider.StateUnloaded {
		t.Fatalf("st=%+v err=%v", st, err)
	}

	exp := time.Now().Add(30 * time.Minute).UTC().Truncate(time.Second)
	f.ps = fmt.Sprintf(`{"models":[{"name":"qwen3:8b","model":"qwen3:8b","size":6000,"size_vram":4920,`+
		`"expires_at":%q,"context_length":16384}]}`, exp.Format(time.RFC3339))
	st, err = p.Status(context.Background())
	if err != nil || st.State != provider.StateReady || st.ContextLength != 16384 || !st.ExpiresAt.Equal(exp) {
		t.Fatalf("st=%+v err=%v", st, err)
	}
	if g := st.GPUFraction(); g < 0.81 || g > 0.83 {
		t.Errorf("gpu fraction = %v", g)
	}

	p.SetModel("other:latest")
	st, _ = p.Status(context.Background())
	if st.State != provider.StateUnloaded || st.Model != "other:latest" {
		t.Errorf("after SetModel: %+v", st)
	}
}

func TestSameModel(t *testing.T) {
	if !sameModel("llama3", "llama3:latest") || sameModel("llama3:8b", "llama3:latest") {
		t.Error("sameModel")
	}
}

func TestCancelStopsStream(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"message":{"content":"a"},"done":false}`+"\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := New(srv.URL, "m").Chat(ctx, provider.ChatRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	<-ch // first delta
	cancel()
	// The channel must close promptly, and a user cancel is not an error.
	for _, ev := range collect(t, ch) {
		if ev.Kind == provider.EventError {
			t.Errorf("cancel produced an error event: %v", ev.Err)
		}
	}
}
