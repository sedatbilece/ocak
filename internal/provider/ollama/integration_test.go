package ollama

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/tools"
	"github.com/sedatbilece/ocak/prompts"
)

// TestRealOllama runs against a real server. It is skipped unless
// OCAK_OLLAMA_MODEL is set, e.g.:
//
//	OCAK_OLLAMA_MODEL=huihui_ai/qwen3-abliterated:8b go test ./internal/provider/ollama -run Real -v
//
// It checks the stage 1 criteria: "merhaba" with the system prompt and all
// local tools costs <= 2,000 prompt tokens, the
// server loads the model with exactly the num_ctx we send, and the second
// turn's prompt_eval_count covers the whole conversation (the context
// indicator is exact, not just the newly evaluated tokens).
func TestRealOllama(t *testing.T) {
	model := os.Getenv("OCAK_OLLAMA_MODEL")
	if model == "" {
		t.Skip("set OCAK_OLLAMA_MODEL to run against a real Ollama server")
	}
	host := os.Getenv("OCAK_OLLAMA_HOST")
	if host == "" {
		host = "http://127.0.0.1:11434"
	}
	const numCtx = 8192
	p := New(host, model)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	think := false
	// The full local tool set: the 2,000-token budget covers prompt + tools.
	specs := tools.Specs(tools.Select([]string{"read", "write", "edit", "bash", "grep", "glob", "ls", "symbols", "todo", "multiedit"}, false))
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: prompts.System("local", "build", `C:\work`)},
		{Role: provider.RoleUser, Content: "merhaba"},
	}
	chat := func() (string, provider.Usage) {
		ch, err := p.Chat(ctx, provider.ChatRequest{
			Model: model, Messages: msgs, NumCtx: numCtx, MaxTokens: 256, Think: &think, KeepAlive: "5m",
			Tools: specs,
		})
		if err != nil {
			t.Fatal(err)
		}
		var text string
		var u provider.Usage
		for ev := range ch {
			switch ev.Kind {
			case provider.EventTextDelta:
				text += ev.Text
			case provider.EventUsage:
				u = *ev.Usage
			case provider.EventError:
				t.Fatal(ev.Err)
			}
		}
		return text, u
	}

	reply, u1 := chat()
	t.Logf("turn 1: prompt=%d completion=%d %.0f tok/s stop=%s reply=%q",
		u1.PromptTokens, u1.CompletionTokens, u1.TokensPerSecond(), u1.StopReason, reply)
	if u1.PromptTokens == 0 || u1.PromptTokens > 2000 {
		t.Errorf("merhaba prompt = %d tokens, want 1..2000", u1.PromptTokens)
	}

	st, err := p.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("status: %s ctx=%d vram=%d/%d", st.State, st.ContextLength, st.SizeVRAM, st.SizeBytes)
	if st.State != provider.StateReady {
		t.Errorf("model not loaded after chat: %+v", st)
	}
	if st.ContextLength != 0 && st.ContextLength != numCtx {
		t.Errorf("server context = %d, sent num_ctx = %d", st.ContextLength, numCtx)
	}

	msgs = append(msgs,
		provider.Message{Role: provider.RoleAssistant, Content: reply},
		provider.Message{Role: provider.RoleUser, Content: "Bir kelimeyle: Go mu Rust mı?"})
	_, u2 := chat()
	t.Logf("turn 2: prompt=%d completion=%d", u2.PromptTokens, u2.CompletionTokens)
	// The second prompt contains the whole first turn, so it must be at least
	// as large as turn 1's prompt + reply, even if the prefix was cached.
	if u2.PromptTokens < u1.PromptTokens+u1.CompletionTokens {
		t.Errorf("turn 2 prompt_eval_count %d < turn 1 total %d: counts exclude the cached prefix",
			u2.PromptTokens, u1.PromptTokens+u1.CompletionTokens)
	}
}
