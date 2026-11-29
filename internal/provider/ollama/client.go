// Package ollama talks to a local Ollama server through its native API
// (/api/chat, /api/tags, /api/show, /api/ps), never the OpenAI-compatible /v1.
// The native API lets the harness send num_ctx, num_predict, think and
// keep_alive on every request and read exact prompt_eval_count/eval_count.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a thin HTTP client for the Ollama native API.
type Client struct {
	Host string
	HTTP *http.Client
}

// NewClient returns a client for host (e.g. http://127.0.0.1:11434).
// The HTTP client has no overall timeout because chat streams can run long;
// short calls use their own context deadlines.
func NewClient(host string) *Client {
	return &Client{Host: strings.TrimRight(host, "/"), HTTP: &http.Client{}}
}

// --- wire types -------------------------------------------------------------

type wireToolFunction struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type wireToolCall struct {
	Function wireToolFunction `json:"function"`
}

type wireMessage struct {
	Role      string         `json:"role"`
	Content   string         `json:"content"`
	Thinking  string         `json:"thinking,omitempty"`
	ToolCalls []wireToolCall `json:"tool_calls,omitempty"`
	ToolName  string         `json:"tool_name,omitempty"`
}

type wireTool struct {
	Type     string      `json:"type"`
	Function wireToolDef `json:"function"`
}

type wireToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type chatOptions struct {
	NumCtx      int      `json:"num_ctx,omitempty"`
	NumPredict  int      `json:"num_predict,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
}

type chatRequest struct {
	Model     string        `json:"model"`
	Messages  []wireMessage `json:"messages"`
	Tools     []wireTool    `json:"tools,omitempty"`
	Stream    bool          `json:"stream"`
	Think     *bool         `json:"think,omitempty"`
	KeepAlive string        `json:"keep_alive,omitempty"`
	Options   chatOptions   `json:"options"`
}

type chatChunk struct {
	Model           string      `json:"model"`
	Message         wireMessage `json:"message"`
	Done            bool        `json:"done"`
	DoneReason      string      `json:"done_reason"`
	TotalDuration   int64       `json:"total_duration"`
	LoadDuration    int64       `json:"load_duration"`
	PromptEvalCount int         `json:"prompt_eval_count"`
	EvalCount       int         `json:"eval_count"`
	EvalDuration    int64       `json:"eval_duration"`
	Error           string      `json:"error"`
}

type tagModel struct {
	Name    string     `json:"name"`
	Model   string     `json:"model"`
	Size    int64      `json:"size"`
	Details tagDetails `json:"details"`
}

type tagDetails struct {
	Family            string `json:"family"`
	ParameterSize     string `json:"parameter_size"`
	QuantizationLevel string `json:"quantization_level"`
}

type tagsResponse struct {
	Models []tagModel `json:"models"`
}

type showResponse struct {
	Details      tagDetails     `json:"details"`
	ModelInfo    map[string]any `json:"model_info"`
	Capabilities []string       `json:"capabilities"`
}

type psModel struct {
	Name          string    `json:"name"`
	Model         string    `json:"model"`
	Size          int64     `json:"size"`
	SizeVRAM      int64     `json:"size_vram"`
	ExpiresAt     time.Time `json:"expires_at"`
	ContextLength int       `json:"context_length"`
}

type psResponse struct {
	Models []psModel `json:"models"`
}

type versionResponse struct {
	Version string `json:"version"`
}

// --- calls ------------------------------------------------------------------

// ErrUnreachable wraps connection failures so the UI can explain them.
var ErrUnreachable = errors.New("ollama is not reachable")

func (c *Client) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Host+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w at %s (is `ollama serve` running?): %v", ErrUnreachable, c.Host, err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, apiError(path, resp)
	}
	return resp, nil
}

// apiError turns a non-2xx response into an error, using Ollama's {"error": "..."} body when present.
func apiError(path string, resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var e struct {
		Error string `json:"error"`
	}
	msg := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &e) == nil && e.Error != "" {
		msg = e.Error
	}
	if msg == "" {
		msg = resp.Status
	}
	return fmt.Errorf("ollama %s: %s", path, msg)
}

func (c *Client) getJSON(ctx context.Context, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := c.do(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("ollama %s: decode response: %w", path, err)
	}
	return nil
}

// Version returns the server version.
func (c *Client) Version(ctx context.Context) (string, error) {
	var v versionResponse
	err := c.getJSON(ctx, http.MethodGet, "/api/version", nil, &v)
	return v.Version, err
}

// Tags lists installed models.
func (c *Client) Tags(ctx context.Context) ([]tagModel, error) {
	var t tagsResponse
	err := c.getJSON(ctx, http.MethodGet, "/api/tags", nil, &t)
	return t.Models, err
}

// Show returns details for one model.
func (c *Client) Show(ctx context.Context, model string) (showResponse, error) {
	var s showResponse
	err := c.getJSON(ctx, http.MethodPost, "/api/show", map[string]string{"model": model}, &s)
	return s, err
}

// PS lists models currently loaded in memory.
func (c *Client) PS(ctx context.Context) ([]psModel, error) {
	var p psResponse
	err := c.getJSON(ctx, http.MethodGet, "/api/ps", nil, &p)
	return p.Models, err
}

// ChatStream posts a streaming chat request and calls fn for every NDJSON chunk.
// It returns when the stream ends, fn returns an error, or ctx is cancelled.
func (c *Client) ChatStream(ctx context.Context, req chatRequest, fn func(chatChunk) error) error {
	req.Stream = true
	resp, err := c.do(ctx, http.MethodPost, "/api/chat", req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	dec := json.NewDecoder(resp.Body)
	for {
		var ch chatChunk
		if err := dec.Decode(&ch); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("ollama /api/chat: read stream: %w", err)
		}
		if ch.Error != "" {
			return fmt.Errorf("ollama /api/chat: %s", ch.Error)
		}
		if err := fn(ch); err != nil {
			return err
		}
		if ch.Done {
			return nil
		}
	}
}
