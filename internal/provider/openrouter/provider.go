package openrouter

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

// creditTTL is how long a credit reading is reused (PLAN.md C3: every 60 s
// and after each request).
const creditTTL = 60 * time.Second

// Options configure a Provider.
type Options struct {
	BaseURL  string // default DefaultBaseURL
	Key      string // API key; NewFromEnv reads OPENROUTER_API_KEY
	Model    string // active model id
	CacheDir string // catalog cache folder; "" disables the disk cache
}

// Provider implements provider.Provider for OpenRouter.
type Provider struct {
	c        *Client
	cacheDir string

	mu       sync.Mutex
	model    string
	models   []wireModel
	fetched  time.Time
	credit   float64
	creditAt time.Time // zero: not read yet, or stale after a request
}

// New returns a provider.
func New(o Options) *Provider {
	return &Provider{c: NewClient(o.BaseURL, o.Key), cacheDir: o.CacheDir, model: o.Model}
}

// NewFromEnv returns a provider using OPENROUTER_API_KEY and the default
// cache folder.
func NewFromEnv(model string) *Provider {
	return New(Options{Key: os.Getenv(KeyEnv), Model: model, CacheDir: DefaultCacheDir()})
}

// Client returns the API client (tests set retry timing through it).
func (p *Provider) Client() *Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.c
}

// HasKey reports whether an API key is set.
func (p *Provider) HasKey() bool { return p.Client().Key != "" }

// KeyTail shows the key's last four characters ("…ab12"), or "" without a key.
func (p *Provider) KeyTail() string {
	k := []rune(p.Client().Key)
	if len(k) == 0 {
		return ""
	}
	if len(k) <= 4 {
		return "…"
	}
	return "…" + string(k[len(k)-4:])
}

// SetKey replaces the API key (entered with /key). Requests already running
// keep the old key; the next one uses the new key. The credit reading is
// dropped since it belongs to the old key.
func (p *Provider) SetKey(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	old := p.c
	c := NewClient(old.BaseURL, key)
	c.Retries, c.Backoff, c.HTTP = old.Retries, old.Backoff, old.HTTP
	p.c = c
	p.creditAt = time.Time{}
}

func (p *Provider) Name() string { return "openrouter" }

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

// ModelDetails returns the catalog entry for id.
func (p *Provider) ModelDetails(ctx context.Context, id string) (provider.ModelInfo, error) {
	if id == "" {
		return provider.ModelInfo{}, fmt.Errorf("no cloud model selected — use /model on the cloud side")
	}
	ms, err := p.catalog(ctx)
	if err != nil {
		return provider.ModelInfo{}, err
	}
	for _, w := range ms {
		if w.ID == id {
			return info(w), nil
		}
	}
	return provider.ModelInfo{}, fmt.Errorf("openrouter has no model %q — use /model to pick one", id)
}

// Status reports the active model and the remaining credit.
func (p *Provider) Status(ctx context.Context) (provider.Status, error) {
	st := provider.Status{Model: p.activeModel(), State: provider.StateReady}
	if !p.HasKey() {
		st.State = provider.StateError
		st.Detail = ErrNoKey.Error()
		return st, nil
	}
	if st.Model == "" {
		st.State = provider.StateUnknown
		st.Detail = "no model selected"
	}
	p.mu.Lock()
	fresh := !p.creditAt.IsZero() && time.Since(p.creditAt) < creditTTL
	credit := p.credit
	p.mu.Unlock()
	if !fresh {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		c, err := p.Client().Credit(cctx)
		cancel()
		if err != nil {
			st.State = provider.StateError
			return st, err
		}
		credit = c
		p.mu.Lock()
		p.credit, p.creditAt = c, time.Now()
		p.mu.Unlock()
	}
	st.CreditRemainingUSD, st.CreditKnown = credit, true
	return st, nil
}

// Chat streams a completion. Tool calls arrive in pieces (id and name first,
// then argument fragments) and are sent as events once the stream ends.
func (p *Provider) Chat(ctx context.Context, req provider.ChatRequest) (<-chan provider.ChatEvent, error) {
	if req.Model == "" {
		return nil, fmt.Errorf("no cloud model selected — use /model on the cloud side")
	}
	if !p.HasKey() {
		return nil, ErrNoKey
	}
	wire := chatRequest{
		Model:       req.Model,
		Messages:    toWireMessages(req.Messages),
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	if needsCacheControl(req.Model) {
		addCacheBreakpoints(wire.Messages)
	}
	if len(req.Fallbacks) > 0 {
		wire.Models = append([]string{req.Model}, req.Fallbacks...)
	}
	for _, t := range req.Tools {
		wire.Tools = append(wire.Tools, wireTool{Type: "function", Function: wireToolDef{
			Name: t.Name, Description: t.Description, Parameters: t.Parameters,
		}})
	}
	if req.Reasoning != "" {
		if mi, err := p.ModelDetails(ctx, req.Model); err == nil && mi.SupportsThink {
			if req.Reasoning == "off" {
				f := false
				wire.Reasoning = &wireReasoning{Enabled: &f}
			} else {
				wire.Reasoning = &wireReasoning{Effort: req.Reasoning}
			}
		}
	}

	out := make(chan provider.ChatEvent)
	go func() {
		defer close(out)
		defer p.staleCredit() // the request spent credit
		send := func(ev provider.ChatEvent) error {
			select {
			case out <- ev:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		calls := map[int]*wireToolCall{}
		last := -1
		var usage *wireUsage
		finish := ""
		var first time.Time
		start := time.Now()
		err := p.Client().ChatStream(ctx, wire, func(ch chatChunk) error {
			if ch.Usage != nil {
				usage = ch.Usage
			}
			for _, c := range ch.Choices {
				if c.FinishReason != nil && *c.FinishReason != "" {
					finish = *c.FinishReason
				}
				d := c.Delta
				if (d.Content != "" || d.Reasoning != "" || len(d.ToolCalls) > 0) && first.IsZero() {
					first = time.Now()
				}
				if d.Reasoning != "" {
					if err := send(provider.ChatEvent{Kind: provider.EventThinkingDelta, Text: d.Reasoning}); err != nil {
						return err
					}
				}
				if d.Content != "" {
					if err := send(provider.ChatEvent{Kind: provider.EventTextDelta, Text: d.Content}); err != nil {
						return err
					}
				}
				for _, tc := range d.ToolCalls {
					idx := last
					switch {
					case tc.Index != nil:
						idx = *tc.Index
					case tc.ID != "" || idx < 0:
						idx = len(calls) // no index: a new id starts a new call
					}
					cur := calls[idx]
					if cur == nil {
						cur = &wireToolCall{}
						calls[idx] = cur
					}
					if tc.ID != "" {
						cur.ID = tc.ID
					}
					if tc.Function.Name != "" {
						cur.Function.Name = tc.Function.Name
					}
					cur.Function.Arguments += tc.Function.Arguments
					last = idx
				}
			}
			return nil
		})
		if err != nil {
			if ctx.Err() == nil {
				_ = send(provider.ChatEvent{Kind: provider.EventError, Err: err})
			}
			return
		}
		idxs := make([]int, 0, len(calls))
		for i := range calls {
			idxs = append(idxs, i)
		}
		sort.Ints(idxs)
		for n, i := range idxs {
			c := calls[i]
			id := c.ID
			if id == "" {
				id = fmt.Sprintf("call_%d", n+1)
			}
			call := &provider.ToolCall{ID: id, Name: c.Function.Name, Arguments: parseArguments(c.Function.Arguments)}
			if err := send(provider.ChatEvent{Kind: provider.EventToolCall, ToolCall: call}); err != nil {
				return
			}
		}
		// Duration covers the whole request: cloud replies often arrive in
		// bursts, so timing from the first token overstates the speed.
		u := &provider.Usage{StopReason: finish}
		if !first.IsZero() {
			u.Duration = time.Since(start)
		}
		if usage != nil {
			u.PromptTokens = usage.PromptTokens
			u.CompletionTokens = usage.CompletionTokens
			u.CachedTokens = usage.PromptTokensDetails.CachedTokens
			u.CostUSD = usage.Cost
		}
		if send(provider.ChatEvent{Kind: provider.EventUsage, Usage: u}) == nil {
			_ = send(provider.ChatEvent{Kind: provider.EventDone})
		}
	}()
	return out, nil
}

func (p *Provider) staleCredit() {
	p.mu.Lock()
	p.creditAt = time.Time{}
	p.mu.Unlock()
}
