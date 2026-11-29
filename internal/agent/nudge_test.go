package agent

import (
	"testing"

	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
)

func TestAnnouncesAction(t *testing.T) {
	yes := []string{
		"The bug is in IsEven. Let me make the correction.",
		"I will now update the file:",
		"I'll fix the typo",
		"Now I change the constant.",
		// From the 32-turn session test: the turn ended here, rename half done.
		"I need to set all=true for the store.go edit to replace all occurrences of MaxItems.",
		"I still need to update main.go.",
		"Let me fix the typo in greet.go.",
	}
	no := []string{
		"I changed MaxUsers to 50 in config.go.",
		"Let me know if you need anything else!",
		"Done. The greeting now says Hello.",
		"I need to know which file you mean?",
		"Which port do I need to use?",
		"",
	}
	for _, s := range yes {
		if !AnnouncesAction(s) {
			t.Errorf("not detected: %q", s)
		}
	}
	for _, s := range no {
		if AnnouncesAction(s) {
			t.Errorf("false positive: %q", s)
		}
	}
}

func TestAnnounceOnlyReplyIsNudged(t *testing.T) {
	s := newSetup(t,
		fake.Step{Text: "The text has a typo. Let me fix it."},
		fake.Step{Calls: []provider.ToolCall{call("edit", map[string]any{"path": "a.txt", "old": "world", "new": "there"})}},
		fake.Step{Text: "Fixed."},
	)
	evs := runTurn(t, s, AnswerYes)
	if s.prov.Calls() != 3 || count(evs, EventNote) != 1 {
		t.Fatalf("requests=%d notes=%d", s.prov.Calls(), count(evs, EventNote))
	}
}
