package openrouter

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/secret"
)

// TestRealOpenRouter runs against the real API and spends a little credit
// (well under a cent with a cheap model). It is skipped unless
// OCAK_OPENROUTER_REAL=1. The key comes from OPENROUTER_API_KEY or the file
// saved with /key; it is never printed.
//
//	$env:OCAK_OPENROUTER_REAL = "1"; go test ./internal/provider/openrouter -run Real -v
//
// OCAK_OPENROUTER_MODEL picks the model (default deepseek/deepseek-v4-flash).
func TestRealOpenRouter(t *testing.T) {
	if os.Getenv("OCAK_OPENROUTER_REAL") != "1" {
		t.Skip("set OCAK_OPENROUTER_REAL=1 to run against the real OpenRouter API (costs a little credit)")
	}
	key := os.Getenv(KeyEnv)
	if key == "" {
		path, err := config.DefaultPath()
		if err == nil {
			key, err = secret.Load(secret.Path(path))
		}
		if key == "" {
			t.Fatalf("no key: set %s or save one with /key (%v)", KeyEnv, err)
		}
	}
	model := os.Getenv("OCAK_OPENROUTER_MODEL")
	if model == "" {
		model = "deepseek/deepseek-v4-flash"
	}
	p := New(Options{Key: key, Model: model, CacheDir: DefaultCacheDir()})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	total := 0.0

	// A wrong key is rejected with a clear message (no credit spent).
	bad := New(Options{Key: "sk-or-v1-invalid-key-for-testing", Model: model})
	bad.Client().Retries = 0
	if _, err := bad.Status(ctx); err == nil {
		t.Error("a wrong key was accepted")
	} else {
		var apiErr *APIError
		t.Logf("wrong key: %v (APIError: %v)", err, errors.As(err, &apiErr))
	}

	st, err := p.Status(ctx)
	if err != nil || !st.CreditKnown {
		t.Fatalf("status: %+v, %v", st, err)
	}
	t.Logf("status: state=%s credit known (%.2f USD)", st.State, st.CreditRemainingUSD)

	mi, err := p.ModelDetails(ctx, model)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("model %s: ctx=%d maxOut=%d tools=%v think=%v price $%.3g/$%.3g per 1M",
		mi.ID, mi.ContextLength, mi.MaxOutput, mi.SupportsTools, mi.SupportsThink, mi.PricePromptPerM, mi.PriceCompletionPerM)

	chat := func(name string, req provider.ChatRequest) (string, string, []provider.ToolCall, *provider.Usage) {
		t.Helper()
		req.Model = model
		if req.MaxTokens == 0 {
			req.MaxTokens = 300
		}
		ch, err := p.Chat(ctx, req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var text, thinking strings.Builder
		var calls []provider.ToolCall
		var u *provider.Usage
		for ev := range ch {
			switch ev.Kind {
			case provider.EventTextDelta:
				text.WriteString(ev.Text)
			case provider.EventThinkingDelta:
				thinking.WriteString(ev.Text)
			case provider.EventToolCall:
				calls = append(calls, *ev.ToolCall)
			case provider.EventUsage:
				u = ev.Usage
			case provider.EventError:
				t.Errorf("%s: %v", name, ev.Err)
			}
		}
		if u == nil {
			t.Errorf("%s: no usage reported", name)
			u = &provider.Usage{}
		}
		total += u.CostUSD
		t.Logf("%s: prompt=%d completion=%d cached=%d cost=$%.6f %s stop=%q thinking=%d chars text=%q calls=%v",
			name, u.PromptTokens, u.CompletionTokens, u.CachedTokens, u.CostUSD, u.Duration.Round(time.Millisecond),
			u.StopReason, thinking.Len(), firstChars(text.String(), 120), calls)
		return text.String(), thinking.String(), calls, u
	}

	sys := provider.Message{Role: provider.RoleSystem, Content: "You are a terse assistant used in an automated test."}
	user := func(s string) provider.Message { return provider.Message{Role: provider.RoleUser, Content: s} }

	// 1. Plain text, reasoning off: the request must be accepted.
	text, _, _, u := chat("plain/off", provider.ChatRequest{Reasoning: "off",
		Messages: []provider.Message{sys, user("Reply with exactly the word: pong")}})
	if !strings.Contains(strings.ToLower(text), "pong") {
		t.Errorf("plain reply = %q", text)
	}
	if u.CostUSD <= 0 && mi.PricePromptPerM > 0 {
		t.Error("usage.cost missing for a paid model")
	}

	// 2. Reasoning low: accepted, thinking may stream.
	chat("plain/low", provider.ChatRequest{Reasoning: "low", MaxTokens: 600,
		Messages: []provider.Message{sys, user("What is 17*23? Answer with the number only.")}})

	// 3. A tool call, then its result sent back with an Ollama-style id that
	// the conversion must renumber.
	readSpec := provider.ToolSpec{Name: "read", Description: "Read a text file with line numbers.",
		Parameters: map[string]any{"type": "object", "required": []string{"path"},
			"properties": map[string]any{"path": map[string]any{"type": "string", "description": "File path"}}}}
	q := user("Use the read tool to read main.go, then tell me what the main function prints.")
	_, _, calls, _ := chat("tool/call", provider.ChatRequest{Reasoning: "off", Tools: []provider.ToolSpec{readSpec},
		Messages: []provider.Message{sys, q}})
	if len(calls) == 0 || calls[0].Name != "read" || !strings.Contains(fmtArgs(calls[0].Arguments), "main.go") {
		t.Fatalf("expected a read call for main.go, got %+v", calls)
	}
	hist := []provider.Message{sys, q,
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "call_1", Name: "read", Arguments: calls[0].Arguments}}},
		{Role: provider.RoleTool, ToolCallID: "call_1", ToolName: "read",
			Content: "1\tpackage main\n2\n3\timport \"fmt\"\n4\n5\tfunc main() {\n6\t\tfmt.Println(\"merhaba ocak\")\n7\t}"},
	}
	text, _, _, _ = chat("tool/result", provider.ChatRequest{Reasoning: "off", Tools: []provider.ToolSpec{readSpec}, Messages: hist})
	if !strings.Contains(strings.ToLower(text), "merhaba ocak") {
		t.Errorf("answer after the tool result = %q", text)
	}

	// 4. The same long prompt twice: providers with prompt caching report
	// cached tokens on the second request.
	long := strings.Repeat("ocak is a terminal coding agent for local and cloud models. ", 320)
	cacheMsgs := []provider.Message{{Role: provider.RoleSystem, Content: long}, user("Reply with: ok")}
	chat("cache/1", provider.ChatRequest{Reasoning: "off", MaxTokens: 20, Messages: cacheMsgs})
	_, _, _, u2 := chat("cache/2", provider.ChatRequest{Reasoning: "off", MaxTokens: 20, Messages: cacheMsgs})
	t.Logf("cache: second request cached %d of %d prompt tokens", u2.CachedTokens, u2.PromptTokens)

	// The credit is re-read after requests.
	st2, err := p.Status(ctx)
	if err != nil {
		t.Error(err)
	}
	t.Logf("total cost of this test: $%.6f · credit before %.4f, after %.4f", total, st.CreditRemainingUSD, st2.CreditRemainingUSD)
}

func firstChars(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func fmtArgs(m map[string]any) string {
	var b strings.Builder
	for k, v := range m {
		b.WriteString(k + "=")
		if s, ok := v.(string); ok {
			b.WriteString(s)
		}
		b.WriteString(" ")
	}
	return b.String()
}
