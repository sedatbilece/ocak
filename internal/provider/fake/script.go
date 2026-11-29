package fake

import (
	"context"
	"fmt"
	"sync"

	"github.com/sedatbilece/ocak/internal/provider"
)

// Step is one scripted model reply: text and/or tool calls.
type Step struct {
	Text  string
	Calls []provider.ToolCall
}

// Script is a provider that plays back fixed replies in order, for agent-loop
// tests. Every request is recorded. After the last step it replies "done".
type Script struct {
	Steps []Step

	mu       sync.Mutex
	next     int
	Requests []provider.ChatRequest
}

func (s *Script) Name() string { return "script" }

func (s *Script) ListModels(context.Context) ([]provider.ModelInfo, error) {
	return []provider.ModelInfo{{ID: "script"}}, nil
}

func (s *Script) ModelDetails(context.Context, string) (provider.ModelInfo, error) {
	return provider.ModelInfo{ID: "script", ContextLength: 16384, SupportsTools: true}, nil
}

func (s *Script) Status(context.Context) (provider.Status, error) {
	return provider.Status{Model: "script", State: provider.StateReady, ContextLength: 16384}, nil
}

// Calls returns how many requests were made.
func (s *Script) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Requests)
}

func (s *Script) Chat(ctx context.Context, req provider.ChatRequest) (<-chan provider.ChatEvent, error) {
	s.mu.Lock()
	s.Requests = append(s.Requests, req)
	step := Step{Text: "done"}
	if s.next < len(s.Steps) {
		step = s.Steps[s.next]
	}
	s.next++
	s.mu.Unlock()

	out := make(chan provider.ChatEvent)
	go func() {
		defer close(out)
		send := func(ev provider.ChatEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}
		if step.Text != "" && !send(provider.ChatEvent{Kind: provider.EventTextDelta, Text: step.Text}) {
			return
		}
		for i := range step.Calls {
			c := step.Calls[i]
			if c.ID == "" {
				c.ID = fmt.Sprintf("call_%d", i+1)
			}
			if !send(provider.ChatEvent{Kind: provider.EventToolCall, ToolCall: &c}) {
				return
			}
		}
		if !send(provider.ChatEvent{Kind: provider.EventUsage, Usage: &provider.Usage{PromptTokens: 100, CompletionTokens: 10}}) {
			return
		}
		send(provider.ChatEvent{Kind: provider.EventDone})
	}()
	return out, nil
}
