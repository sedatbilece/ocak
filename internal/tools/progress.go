package tools

import (
	"context"
	"sync"
	"time"
)

// Live output (docs/ARAYUZ-EKSIKLER.md #8): a tool that runs a command
// reports what it prints while it runs, so the UI can show the last lines.

type progressKey struct{}

// WithProgress returns a context whose tool calls report live output to fn.
// fn gets text in pieces, in order; it is called from the tool's goroutine.
func WithProgress(ctx context.Context, fn func(text string)) context.Context {
	return context.WithValue(ctx, progressKey{}, fn)
}

func progressFrom(ctx context.Context) func(string) {
	fn, _ := ctx.Value(progressKey{}).(func(string))
	return fn
}

// progressInterval limits how often live output is reported.
const progressInterval = 150 * time.Millisecond

// progressWriter passes written text to fn at most every progressInterval;
// Flush sends what is left.
type progressWriter struct {
	mu      sync.Mutex
	fn      func(string)
	pending []byte
	last    time.Time
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = append(w.pending, p...)
	if time.Since(w.last) >= progressInterval {
		w.flushLocked()
	}
	return len(p), nil
}

func (w *progressWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
}

func (w *progressWriter) flushLocked() {
	if len(w.pending) == 0 {
		return
	}
	text := string(w.pending)
	w.pending = nil
	w.last = time.Now()
	w.fn(text)
}
