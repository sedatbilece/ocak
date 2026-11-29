// Package provider defines the interface every model backend implements.
// The agent loop only talks to this interface, never to Ollama or OpenRouter directly.
package provider

import (
	"context"
	"time"
)

// Provider is a model backend (Ollama, OpenRouter, fake).
type Provider interface {
	// Name is a short identifier such as "ollama", "openrouter" or "fake".
	Name() string
	ListModels(ctx context.Context) ([]ModelInfo, error)
	ModelDetails(ctx context.Context, id string) (ModelInfo, error)
	// Chat starts a streaming completion. The channel is closed after a Done or
	// Error event, or when ctx is cancelled.
	Chat(ctx context.Context, req ChatRequest) (<-chan ChatEvent, error)
	Status(ctx context.Context) (Status, error)
}

// ModelInfo describes a model. Fields a backend cannot fill stay zero.
type ModelInfo struct {
	ID             string
	DisplayName    string
	ContextLength  int
	MaxOutput      int
	SupportsTools  bool
	SupportsThink  bool
	SupportsVision bool

	// Local only.
	SizeBytes    int64
	Quantization string
	Arch         ArchInfo

	// Cloud only, USD per 1M tokens. PriceVaries marks router models
	// (openrouter/auto) whose price depends on the model they pick; their
	// prices are 0 but they are not free.
	PricePromptPerM     float64
	PriceCompletionPerM float64
	PriceVaries         bool
}

// ArchInfo holds the architecture numbers needed to estimate KV-cache size.
type ArchInfo struct {
	Layers  int
	KVHeads int
	HeadDim int
	// KVLayers is how many layers keep a KV cache. Hybrid models (Qwen3.5:
	// attention every 4th layer, recurrent layers between) have fewer than
	// Layers; 0 means "all layers".
	KVLayers int
	// KeyLen and ValueLen are per-head sizes when they differ from HeadDim.
	KeyLen, ValueLen int
}

// CacheLayers returns the number of layers with a KV cache.
func (a ArchInfo) CacheLayers() int {
	if a.KVLayers > 0 {
		return a.KVLayers
	}
	return a.Layers
}

// KVElementsPerToken returns the KV-cache elements one context token needs.
func (a ArchInfo) KVElementsPerToken() int {
	k, v := a.KeyLen, a.ValueLen
	if k == 0 {
		k = a.HeadDim
	}
	if v == 0 {
		v = a.HeadDim
	}
	return a.CacheLayers() * a.KVHeads * (k + v)
}

// Role is a chat message role.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one entry in the conversation history.
type Message struct {
	Role       Role
	Content    string
	Thinking   string // never re-sent to local models
	ToolCalls  []ToolCall
	ToolCallID string // set on RoleTool messages
	ToolName   string
	// Synthetic marks user-role messages the harness wrote (text-mode tool
	// results, reminders, summaries). They do not start a new turn.
	Synthetic bool
}

// ToolSpec describes a tool offered to the model.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any // JSON Schema object
}

// ToolCall is a tool invocation requested by the model.
type ToolCall struct {
	ID        string
	Name      string
	Arguments map[string]any
}

// ChatRequest is a provider-neutral completion request.
// Pointer fields are optional: nil means "provider default".
type ChatRequest struct {
	Model       string
	Messages    []Message
	Tools       []ToolSpec
	MaxTokens   int
	Temperature *float64
	Think       *bool
	NumCtx      int    // Ollama only
	KeepAlive   string // Ollama only
	// Reasoning is the cloud reasoning effort: "off", "low", "medium",
	// "high" or "" (provider default). Sent only to models that support it.
	Reasoning string
	// Fallbacks are models tried in order when Model fails (OpenRouter only).
	Fallbacks []string
}

// EventKind identifies a ChatEvent.
type EventKind int

const (
	EventTextDelta EventKind = iota
	EventThinkingDelta
	EventToolCall
	EventUsage
	EventDone
	EventError
)

// ChatEvent is one item of a streaming response.
type ChatEvent struct {
	Kind     EventKind
	Text     string
	ToolCall *ToolCall
	Usage    *Usage
	Err      error
}

// Usage reports token counts and cost for one request.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	CostUSD          float64
	Duration         time.Duration // generation time, used for tok/s
	// StopReason is why generation ended, e.g. "stop" or "length" (hit the output limit).
	StopReason string
}

// TokensPerSecond returns completion throughput, or 0 if unknown.
func (u Usage) TokensPerSecond() float64 {
	if u.Duration <= 0 || u.CompletionTokens == 0 {
		return 0
	}
	return float64(u.CompletionTokens) / u.Duration.Seconds()
}

// ModelState is the load state of the active model.
type ModelState string

const (
	StateUnknown  ModelState = "unknown"
	StateReady    ModelState = "ready"
	StateLoading  ModelState = "loading"
	StateUnloaded ModelState = "unloaded"
	StateError    ModelState = "error"
)

// Status is a snapshot of backend state for the status bar.
type Status struct {
	Model string
	State ModelState

	// Local.
	ContextLength int   // context the model is loaded with
	SizeBytes     int64 // total model size in memory
	SizeVRAM      int64 // portion in GPU memory
	ExpiresAt     time.Time

	// Cloud.
	CreditRemainingUSD float64
	CreditKnown        bool

	Detail string // human-readable extra info or error
}

// GPUFraction returns the share of the model in VRAM (0..1), or -1 if unknown.
func (s Status) GPUFraction() float64 {
	if s.SizeBytes <= 0 {
		return -1
	}
	return float64(s.SizeVRAM) / float64(s.SizeBytes)
}
