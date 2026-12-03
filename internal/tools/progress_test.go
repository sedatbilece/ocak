package tools

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestBashReportsLiveOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	env := newEnv(t)
	cmd := "echo one; echo two"
	if runtime.GOOS == "windows" {
		cmd = "Write-Output one; Write-Output two"
	}
	var mu sync.Mutex
	var live strings.Builder
	ctx := WithProgress(context.Background(), func(s string) {
		mu.Lock()
		live.WriteString(s)
		mu.Unlock()
	})
	r := All()["bash"].Run(ctx, env, map[string]any{"command": cmd})
	if r.IsError {
		t.Fatalf("bash failed: %q", r.Output)
	}
	got := strings.ReplaceAll(live.String(), "\r\n", "\n")
	if !strings.Contains(got, "one\ntwo") {
		t.Errorf("live output = %q, want both lines", got)
	}
	if !strings.Contains(r.Output, "one") || !strings.Contains(r.Output, "two") {
		t.Errorf("result lost output: %q", r.Output)
	}
}

func TestProgressWriterThrottlesAndFlushes(t *testing.T) {
	var got []string
	w := &progressWriter{fn: func(s string) { got = append(got, s) }}
	w.Write([]byte("a")) // first write is sent at once
	w.Write([]byte("b")) // within the interval: held back
	w.Write([]byte("c"))
	if len(got) != 1 || got[0] != "a" {
		t.Fatalf("before flush: %q", got)
	}
	w.Flush()
	if len(got) != 2 || got[1] != "bc" {
		t.Fatalf("after flush: %q", got)
	}
}

func TestResultDiffKeepsMoreThanPreview(t *testing.T) {
	before := strings.Repeat("x\n", 100)
	after := strings.Repeat("y\n", 100)
	if n := strings.Count(diffPreview(before, after), "\n"); n > diffMaxLines+2 {
		t.Errorf("preview has %d lines", n)
	}
	if full := diffLimited(before, after, resultDiffMaxLines); strings.Contains(full, "more lines") {
		t.Errorf("result diff was cut:\n%s", full)
	}
}
