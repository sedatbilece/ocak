package fake

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

var _ provider.Provider = (*Provider)(nil)

func collect(t *testing.T, ch <-chan provider.ChatEvent) (text string, usage *provider.Usage, done bool) {
	t.Helper()
	var b strings.Builder
	for ev := range ch {
		switch ev.Kind {
		case provider.EventTextDelta:
			b.WriteString(ev.Text)
		case provider.EventUsage:
			usage = ev.Usage
		case provider.EventDone:
			done = true
		case provider.EventError:
			t.Fatalf("unexpected error event: %v", ev.Err)
		}
	}
	return b.String(), usage, done
}

func TestChatStreamsFullReply(t *testing.T) {
	p := &Provider{ContextLength: 16384}
	msgs := []provider.Message{{Role: provider.RoleUser, Content: "merhaba"}}
	ch, err := p.Chat(context.Background(), provider.ChatRequest{Messages: msgs})
	if err != nil {
		t.Fatal(err)
	}
	text, usage, done := collect(t, ch)
	if text != Reply(msgs) {
		t.Errorf("streamed text = %q, want %q", text, Reply(msgs))
	}
	if !strings.Contains(text, `"merhaba"`) {
		t.Errorf("reply does not quote the user: %q", text)
	}
	if !done {
		t.Error("no Done event")
	}
	if usage == nil || usage.PromptTokens == 0 || usage.CompletionTokens == 0 {
		t.Errorf("bad usage: %+v", usage)
	}
}

func TestChatStopsOnCancel(t *testing.T) {
	p := &Provider{Delay: 50 * time.Millisecond, ContextLength: 16384}
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := p.Chat(ctx, provider.ChatRequest{Messages: []provider.Message{{Role: provider.RoleUser, Content: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	<-ch // first chunk
	cancel()
	timeout := time.After(time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return // closed: good
			}
		case <-timeout:
			t.Fatal("channel not closed after cancel")
		}
	}
}

func TestSplitKeepSpace(t *testing.T) {
	got := strings.Join(splitKeepSpace("a bc  d"), "|")
	if got != "a |bc | |d" {
		t.Fatalf("got %q", got)
	}
}
