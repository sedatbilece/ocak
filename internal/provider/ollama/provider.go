package ollama

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

// Provider implements provider.Provider for a local Ollama server.
type Provider struct {
	c *Client

	mu      sync.Mutex
	model   string                        // active model, reported by Status
	details map[string]provider.ModelInfo // ModelDetails cache
}

// New returns a provider for the server at host with model as the active model.
func New(host, model string) *Provider {
	return &Provider{c: NewClient(host), model: model, details: map[string]provider.ModelInfo{}}
}

// Client returns the current API client (version checks, tests).
func (p *Provider) Client() *Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.c
}

// SetHost points the provider at another server. Cached model details are
// dropped, since the new server may have other models.
func (p *Provider) SetHost(host string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.c = NewClient(host)
	p.details = map[string]provider.ModelInfo{}
}

func (p *Provider) Name() string { return "ollama" }

// SetModel changes the model Status reports on.
func (p *Provider) SetModel(id string) {
	p.mu.Lock()
	p.model = id
	p.mu.Unlock()
}

func (p *Provider) activeModel() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.model
}

// ListModels returns installed models (from /api/tags). Architecture and
// capabilities are not filled; call ModelDetails for those.
func (p *Provider) ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	tags, err := p.Client().Tags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.ModelInfo, 0, len(tags))
	for _, t := range tags {
		out = append(out, provider.ModelInfo{
			ID:           t.Name,
			DisplayName:  displayName(t),
			SizeBytes:    t.Size,
			Quantization: t.Details.QuantizationLevel,
		})
	}
	return out, nil
}

func displayName(t tagModel) string {
	if t.Details.ParameterSize == "" {
		return t.Name
	}
	return fmt.Sprintf("%s (%s)", t.Name, t.Details.ParameterSize)
}

// ModelDetails returns full information for one model, from /api/show plus
// the size from /api/tags. Results are cached per model.
func (p *Provider) ModelDetails(ctx context.Context, id string) (provider.ModelInfo, error) {
	if id == "" {
		return provider.ModelInfo{}, fmt.Errorf("ollama: no model selected")
	}
	p.mu.Lock()
	if mi, ok := p.details[id]; ok {
		p.mu.Unlock()
		return mi, nil
	}
	p.mu.Unlock()

	show, err := p.Client().Show(ctx, id)
	if err != nil {
		return provider.ModelInfo{}, err
	}
	mi := infoFromShow(id, show)
	if tags, err := p.Client().Tags(ctx); err == nil {
		for _, t := range tags {
			if sameModel(t.Name, id) {
				mi.SizeBytes = t.Size
				mi.DisplayName = displayName(t)
			}
		}
	}

	p.mu.Lock()
	p.details[id] = mi
	p.mu.Unlock()
	return mi, nil
}

// infoFromShow maps an /api/show response to ModelInfo.
func infoFromShow(id string, s showResponse) provider.ModelInfo {
	mi := provider.ModelInfo{ID: id, DisplayName: id, Quantization: s.Details.QuantizationLevel}
	for _, c := range s.Capabilities {
		switch c {
		case "tools":
			mi.SupportsTools = true
		case "thinking":
			mi.SupportsThink = true
		case "vision":
			mi.SupportsVision = true
		}
	}
	arch, _ := s.ModelInfo["general.architecture"].(string)
	if arch == "" {
		return mi
	}
	get := func(key string) int { return intValue(s.ModelInfo[arch+"."+key]) }
	mi.ContextLength = get("context_length")
	mi.Arch.Layers = get("block_count")
	mi.Arch.KVHeads = get("attention.head_count_kv")
	mi.Arch.HeadDim = get("attention.key_length")
	if mi.Arch.HeadDim == 0 {
		if heads := get("attention.head_count"); heads > 0 {
			mi.Arch.HeadDim = get("embedding_length") / heads
		}
	}
	if mi.Arch.KVHeads == 0 {
		mi.Arch.KVHeads = get("attention.head_count")
	}
	mi.Arch.KeyLen = get("attention.key_length")
	mi.Arch.ValueLen = get("attention.value_length")
	// Hybrid models: only some layers are attention layers with a KV cache.
	if rec, ok := s.ModelInfo[arch+".attention.recurrent_layers"].([]any); ok && len(rec) > 0 {
		n := 0
		for _, v := range rec {
			if b, ok := v.(bool); ok && !b {
				n++
			}
		}
		mi.Arch.KVLayers = n
	} else if every := get("full_attention_interval"); every > 1 && mi.Arch.Layers > 0 {
		mi.Arch.KVLayers = mi.Arch.Layers / every
	}
	return mi
}

// intValue reads a JSON number, or the largest element of a JSON number array
// (some architectures list head counts per layer).
func intValue(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case []any:
		max := 0
		for _, e := range x {
			if n := intValue(e); n > max {
				max = n
			}
		}
		return max
	}
	return 0
}

// sameModel compares model names, treating "name" and "name:latest" as equal.
func sameModel(a, b string) bool {
	norm := func(s string) string {
		if !strings.Contains(s, ":") {
			return s + ":latest"
		}
		return s
	}
	return strings.EqualFold(norm(a), norm(b))
}

// Status reports whether the active model is loaded, and how much of it is in VRAM.
func (p *Provider) Status(ctx context.Context) (provider.Status, error) {
	model := p.activeModel()
	st := provider.Status{Model: model, State: provider.StateUnknown}
	loaded, err := p.Client().PS(ctx)
	if err != nil {
		return st, err
	}
	if model == "" {
		st.Detail = "no model selected"
		return st, nil
	}
	st.State = provider.StateUnloaded
	for _, m := range loaded {
		if sameModel(m.Name, model) || sameModel(m.Model, model) {
			st.State = provider.StateReady
			st.SizeBytes = m.Size
			st.SizeVRAM = m.SizeVRAM
			st.ExpiresAt = m.ExpiresAt
			st.ContextLength = m.ContextLength
			break
		}
	}
	return st, nil
}

// Chat streams a reply from /api/chat. Thinking from earlier turns is never
// re-sent. Think is only forwarded to models that support it, because Ollama
// rejects think=true for other models.
func (p *Provider) Chat(ctx context.Context, req provider.ChatRequest) (<-chan provider.ChatEvent, error) {
	if req.Model == "" {
		return nil, fmt.Errorf("no local model selected — use /models and /model <name>")
	}
	wire := chatRequest{
		Model:     req.Model,
		Messages:  toWireMessages(req.Messages),
		KeepAlive: req.KeepAlive,
		Options: chatOptions{
			NumCtx:      req.NumCtx,
			NumPredict:  req.MaxTokens,
			Temperature: req.Temperature,
		},
	}
	for _, t := range req.Tools {
		wire.Tools = append(wire.Tools, wireTool{Type: "function", Function: wireToolDef{
			Name: t.Name, Description: t.Description, Parameters: t.Parameters,
		}})
	}
	if req.Think != nil {
		if mi, err := p.ModelDetails(ctx, req.Model); err == nil && mi.SupportsThink {
			wire.Think = req.Think
		}
	}

	out := make(chan provider.ChatEvent)
	go func() {
		defer close(out)
		send := func(ev provider.ChatEvent) error {
			select {
			case out <- ev:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		calls := 0
		err := p.Client().ChatStream(ctx, wire, func(ch chatChunk) error {
			if ch.Message.Thinking != "" {
				if err := send(provider.ChatEvent{Kind: provider.EventThinkingDelta, Text: ch.Message.Thinking}); err != nil {
					return err
				}
			}
			if ch.Message.Content != "" {
				if err := send(provider.ChatEvent{Kind: provider.EventTextDelta, Text: ch.Message.Content}); err != nil {
					return err
				}
			}
			for _, tc := range ch.Message.ToolCalls {
				calls++
				call := &provider.ToolCall{
					ID:        fmt.Sprintf("call_%d", calls),
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				}
				if err := send(provider.ChatEvent{Kind: provider.EventToolCall, ToolCall: call}); err != nil {
					return err
				}
			}
			if !ch.Done {
				return nil
			}
			usage := &provider.Usage{
				PromptTokens:     ch.PromptEvalCount,
				CompletionTokens: ch.EvalCount,
				Duration:         time.Duration(ch.EvalDuration),
				StopReason:       ch.DoneReason,
			}
			if err := send(provider.ChatEvent{Kind: provider.EventUsage, Usage: usage}); err != nil {
				return err
			}
			return send(provider.ChatEvent{Kind: provider.EventDone})
		})
		if err != nil && ctx.Err() == nil {
			_ = send(provider.ChatEvent{Kind: provider.EventError, Err: err})
		}
	}()
	return out, nil
}

func toWireMessages(msgs []provider.Message) []wireMessage {
	out := make([]wireMessage, 0, len(msgs))
	for _, m := range msgs {
		w := wireMessage{Role: string(m.Role), Content: m.Content}
		if m.Role == provider.RoleTool {
			w.ToolName = m.ToolName
		}
		for _, tc := range m.ToolCalls {
			args := tc.Arguments
			if args == nil {
				args = map[string]any{}
			}
			w.ToolCalls = append(w.ToolCalls, wireToolCall{Function: wireToolFunction{Name: tc.Name, Arguments: args}})
		}
		out = append(out, w)
	}
	return out
}
