// Package fake is a demo provider that streams canned replies without a network.
// It is used for the stage 0 skeleton and for UI and agent-loop tests.
package fake

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sedatbilece/ocak/internal/provider"
)

// ModelID is the single model the fake provider exposes.
const ModelID = "fake/echo-1"

// Provider streams a deterministic reply word by word.
type Provider struct {
	// Delay between streamed chunks. Zero streams as fast as possible.
	Delay time.Duration
	// ContextLength reported for the fake model.
	ContextLength int
}

// New returns a fake provider with a human-visible streaming speed.
func New() *Provider {
	return &Provider{Delay: 25 * time.Millisecond, ContextLength: 16384}
}

func (p *Provider) Name() string { return "fake" }

func (p *Provider) info() provider.ModelInfo {
	return provider.ModelInfo{
		ID:            ModelID,
		DisplayName:   "Fake Echo",
		ContextLength: p.ContextLength,
		MaxOutput:     2048,
	}
}

func (p *Provider) ListModels(context.Context) ([]provider.ModelInfo, error) {
	return []provider.ModelInfo{p.info()}, nil
}

func (p *Provider) ModelDetails(_ context.Context, id string) (provider.ModelInfo, error) {
	if id != "" && id != ModelID {
		return provider.ModelInfo{}, fmt.Errorf("fake: unknown model %q", id)
	}
	return p.info(), nil
}

func (p *Provider) Status(context.Context) (provider.Status, error) {
	return provider.Status{
		Model:         ModelID,
		State:         provider.StateReady,
		ContextLength: p.ContextLength,
		Detail:        "demo provider, no model is called",
	}, nil
}

// Chat replies with a short message that quotes the last user message.
func (p *Provider) Chat(ctx context.Context, req provider.ChatRequest) (<-chan provider.ChatEvent, error) {
	reply := Reply(req.Messages)
	promptTokens := EstimateTokens(req.Messages)
	out := make(chan provider.ChatEvent)

	go func() {
		defer close(out)
		start := time.Now()
		send := func(ev provider.ChatEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}
		chunks := splitKeepSpace(reply)
		for _, c := range chunks {
			if p.Delay > 0 {
				select {
				case <-time.After(p.Delay):
				case <-ctx.Done():
					return
				}
			}
			if !send(provider.ChatEvent{Kind: provider.EventTextDelta, Text: c}) {
				return
			}
		}
		usage := &provider.Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: len(chunks),
			Duration:         time.Since(start),
		}
		if !send(provider.ChatEvent{Kind: provider.EventUsage, Usage: usage}) {
			return
		}
		send(provider.ChatEvent{Kind: provider.EventDone})
	}()
	return out, nil
}

// Reply builds the canned answer for a conversation.
func Reply(msgs []provider.Message) string {
	last := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == provider.RoleUser {
			last = strings.TrimSpace(msgs[i].Content)
			break
		}
	}
	if last == "" {
		return "Hello from the fake provider."
	}
	return fmt.Sprintf(
		"This is the **fake provider** (stage 0). You said: %q. "+
			"No model was called; the reply is streamed word by word so the chat view, "+
			"cancellation and the status bar can be tested.", last)
}

// EstimateTokens is a rough chars/4 estimate used only by the fake provider.
func EstimateTokens(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		n += utf8.RuneCountInString(m.Content)/4 + 4
	}
	return n
}

// splitKeepSpace splits s into words, keeping the trailing space on each word.
func splitKeepSpace(s string) []string {
	var out []string
	start := 0
	for i, r := range s {
		if r == ' ' {
			out = append(out, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
