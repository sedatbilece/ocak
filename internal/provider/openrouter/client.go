// Package openrouter talks to OpenRouter's OpenAI-compatible API
// (/chat/completions, /models, /key, /credits). The API key comes from the
// OPENROUTER_API_KEY environment variable and is never written anywhere.
package openrouter

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is OpenRouter's API root.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// KeyEnv is the environment variable holding the API key.
const KeyEnv = "OPENROUTER_API_KEY"

// ErrNoKey is returned when no API key is set.
var ErrNoKey = errors.New("no OpenRouter API key: enter it with /key (or set " + KeyEnv + ")")

// Client is a thin HTTP client for the OpenRouter API.
type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
	// Retries is how many times a request is retried after 429/5xx or a
	// connection error, before any reply data arrived (PLAN.md C4).
	Retries int
	// Backoff is the first retry delay; it doubles each time.
	Backoff time.Duration
}

// NewClient returns a client. The HTTP client has no overall timeout because
// chat streams can run long; short calls use context deadlines.
func NewClient(baseURL, key string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Key: key, HTTP: &http.Client{}, Retries: 3, Backoff: time.Second}
}

// APIError is an error reply from OpenRouter.
type APIError struct {
	Status  int
	Code    any
	Message string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	switch e.Status {
	case http.StatusUnauthorized:
		return "openrouter: the API key was rejected (401): " + msg
	case http.StatusPaymentRequired:
		return "openrouter: not enough credit (402): " + msg
	case http.StatusTooManyRequests:
		return "openrouter: rate limited (429): " + msg
	}
	return fmt.Sprintf("openrouter: %d: %s", e.Status, msg)
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

// errorBody is OpenRouter's error envelope.
type errorBody struct {
	Error struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func readAPIError(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var eb errorBody
	if json.Unmarshal(data, &eb) == nil && eb.Error.Message != "" {
		return &APIError{Status: resp.StatusCode, Code: eb.Error.Code, Message: eb.Error.Message}
	}
	return &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(data))}
}

// do sends a request with retries. needKey is false for public endpoints
// (the model list). The caller closes the body of a successful response.
func (c *Client) do(ctx context.Context, method, path string, body any, needKey bool) (*http.Response, error) {
	if needKey && c.Key == "" {
		return nil, ErrNoKey
	}
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	delay := c.Backoff
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
		// App attribution headers (optional on OpenRouter). No user data.
		req.Header.Set("X-Title", "ocak")
		req.Header.Set("HTTP-Referer", "https://github.com/sedatbilece/ocak")

		resp, err := c.HTTP.Do(req)
		var apiErr error
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			apiErr = fmt.Errorf("openrouter is not reachable: %w", err)
		case resp.StatusCode/100 == 2:
			return resp, nil
		default:
			wait := retryAfter(resp)
			apiErr = readAPIError(resp)
			resp.Body.Close()
			if !retryable(resp.StatusCode) {
				return nil, apiErr
			}
			if wait > delay {
				delay = wait
			}
		}
		if attempt >= c.Retries {
			return nil, apiErr
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		delay *= 2
	}
}

// retryAfter reads a Retry-After header in seconds (capped at 30 s).
func retryAfter(resp *http.Response) time.Duration {
	s, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
	if err != nil || s <= 0 {
		return 0
	}
	return time.Duration(min(s, 30)) * time.Second
}

func (c *Client) getJSON(ctx context.Context, path string, needKey bool, out any) error {
	resp, err := c.do(ctx, http.MethodGet, path, nil, needKey)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

// --- wire types -------------------------------------------------------------

type wireFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

type wireToolCall struct {
	Index    *int         `json:"index,omitempty"`
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function wireFunction `json:"function"`
}

type wireMessage struct {
	Role string `json:"role"`
	// Content is a *string, or []contentPart when a cache breakpoint is set.
	Content    any            `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

// contentPart is one part of a multi-part message; parts carry the
// cache_control breakpoints of prompt caching.
type contentPart struct {
	Type         string        `json:"type"`
	Text         string        `json:"text"`
	CacheControl *cacheControl `json:"cache_control,omitempty"`
}

type cacheControl struct {
	Type string `json:"type"`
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

type wireReasoning struct {
	Effort  string `json:"effort,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type wireUsageOpt struct {
	Include bool `json:"include"`
}

type chatRequest struct {
	Model       string         `json:"model"`
	Models      []string       `json:"models,omitempty"`
	Messages    []wireMessage  `json:"messages"`
	Tools       []wireTool     `json:"tools,omitempty"`
	Stream      bool           `json:"stream"`
	MaxTokens   int            `json:"max_tokens,omitempty"`
	Temperature *float64       `json:"temperature,omitempty"`
	Reasoning   *wireReasoning `json:"reasoning,omitempty"`
	Usage       wireUsageOpt   `json:"usage"`
}

type chunkDelta struct {
	Content   string         `json:"content"`
	Reasoning string         `json:"reasoning"`
	ToolCalls []wireToolCall `json:"tool_calls"`
}

type chunkChoice struct {
	Delta        chunkDelta `json:"delta"`
	FinishReason *string    `json:"finish_reason"`
}

type wireUsage struct {
	PromptTokens        int     `json:"prompt_tokens"`
	CompletionTokens    int     `json:"completion_tokens"`
	Cost                float64 `json:"cost"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

type chatChunk struct {
	ID      string        `json:"id"`
	Model   string        `json:"model"`
	Choices []chunkChoice `json:"choices"`
	Usage   *wireUsage    `json:"usage"`
	Error   *struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// ChatStream posts a streaming chat request and calls fn for every chunk.
// Retries happen only before the stream starts, so nothing is duplicated.
func (c *Client) ChatStream(ctx context.Context, req chatRequest, fn func(chatChunk) error) error {
	req.Stream = true
	req.Usage = wireUsageOpt{Include: true}
	resp, err := c.do(ctx, http.MethodPost, "/chat/completions", req, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		// SSE comments (": OPENROUTER PROCESSING") keep the connection alive.
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			return nil
		}
		var ch chatChunk
		if err := json.Unmarshal([]byte(payload), &ch); err != nil {
			return fmt.Errorf("openrouter: bad stream data: %v", err)
		}
		if ch.Error != nil {
			return &APIError{Status: http.StatusBadGateway, Code: ch.Error.Code, Message: ch.Error.Message}
		}
		if err := fn(ch); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("openrouter: stream interrupted: %w", err)
	}
	return ctx.Err()
}

// --- models, key, credits ---------------------------------------------------

type wireModel struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"context_length"`
	Pricing       struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
	} `json:"pricing"`
	SupportedParameters []string `json:"supported_parameters"`
	TopProvider         struct {
		ContextLength       int `json:"context_length"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Architecture struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
}

type modelsResponse struct {
	Data []wireModel `json:"data"`
}

// Models fetches the public model list.
func (c *Client) Models(ctx context.Context) ([]wireModel, error) {
	var r modelsResponse
	if err := c.getJSON(ctx, "/models", false, &r); err != nil {
		return nil, err
	}
	return r.Data, nil
}

type keyResponse struct {
	Data struct {
		Label          string   `json:"label"`
		Usage          float64  `json:"usage"`
		Limit          *float64 `json:"limit"`
		LimitRemaining *float64 `json:"limit_remaining"`
		IsFreeTier     bool     `json:"is_free_tier"`
	} `json:"data"`
}

type creditsResponse struct {
	Data struct {
		TotalCredits float64 `json:"total_credits"`
		TotalUsage   float64 `json:"total_usage"`
	} `json:"data"`
}

// Credit returns the remaining credit in USD: the key's own limit when it
// has one, otherwise the account balance from /credits.
func (c *Client) Credit(ctx context.Context) (float64, error) {
	var k keyResponse
	if err := c.getJSON(ctx, "/key", true, &k); err != nil {
		return 0, err
	}
	if k.Data.LimitRemaining != nil {
		return *k.Data.LimitRemaining, nil
	}
	var cr creditsResponse
	if err := c.getJSON(ctx, "/credits", true, &cr); err != nil {
		return 0, err
	}
	return cr.Data.TotalCredits - cr.Data.TotalUsage, nil
}
