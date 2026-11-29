package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// AdaptHistory prepares a history for a side whose tool set differs from
// the one that produced it (PLAN.md 4.3): calls to tools the target does not
// offer (e.g. webfetch after switching to local) become plain notes, and
// their results become notes too, so the model neither sees a call to an
// unknown tool nor tries to repeat it. available holds the target's tool
// names. The input is not modified.
func AdaptHistory(msgs []provider.Message, available map[string]bool) []provider.Message {
	out := make([]provider.Message, 0, len(msgs))
	dropped := map[string]string{} // call id -> tool name, for calls turned into notes
	for _, m := range msgs {
		switch {
		case m.Role == provider.RoleAssistant && len(m.ToolCalls) > 0:
			var keep []provider.ToolCall
			var notes []string
			for _, tc := range m.ToolCalls {
				if available[tc.Name] {
					keep = append(keep, tc)
					continue
				}
				args, _ := json.Marshal(tc.Arguments)
				notes = append(notes, fmt.Sprintf("[called %s %s; that tool is not available now]", tc.Name, clip(string(args), 200)))
				dropped[tc.ID] = tc.Name
			}
			if len(notes) == 0 {
				out = append(out, m)
				continue
			}
			m.ToolCalls = keep
			m.Content = strings.TrimSpace(m.Content + "\n" + strings.Join(notes, "\n"))
			out = append(out, m)
		case m.Role == provider.RoleTool && (!available[m.ToolName] && m.ToolName != ""):
			out = append(out, provider.Message{Role: provider.RoleUser, Synthetic: true,
				Content: fmt.Sprintf("[%s result, from a tool not available now]\n%s", m.ToolName, clip(m.Content, 2000))})
		default:
			out = append(out, m)
		}
	}
	return out
}
