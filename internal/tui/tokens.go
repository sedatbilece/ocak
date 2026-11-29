package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sedatbilece/ocak/internal/agent"
	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/tools"
)

// tokensReport renders /tokens: what the last request (or, before the first
// one, the next request) is made of, item by item (PLAN.md 7.4).
func (m *Model) tokensReport() string {
	cm := m.ctxm
	req := cm.LastRequest()
	title := "Last request"
	actual := cm.Last().Actual
	if len(req.Messages) == 0 {
		ag := m.newAgent()
		req = m.buildRequest(ag)
		if !ag.TextTools {
			req.Tools = tools.Specs(ag.Tools)
		}
		title, actual = "Next request (estimate, nothing sent yet)", 0
	}
	b := cm.Estimate(req)

	var w strings.Builder
	fmt.Fprintf(&w, "%s · %s · %d messages\n", title, req.Model, len(req.Messages))
	row := func(label string, n int) {
		v := "—"
		if n > 0 {
			v = formatTokens(n)
		}
		fmt.Fprintf(&w, "  %-18s %7s\n", label, v)
	}
	row("system prompt", b.System)
	row("tool definitions", b.Tools)
	row("summary", b.Summary)
	row("user messages", b.User)
	row("assistant", b.Assistant)
	row("tool results", b.ToolResults)
	fmt.Fprintf(&w, "  %-18s %7s", "estimated total", formatTokens(b.Total))
	if actual > 0 {
		fmt.Fprintf(&w, "   actual %s (prompt_eval_count)", formatTokens(actual))
	}
	w.WriteString("\n")

	// The largest single items, so it is clear what to trim.
	type item struct {
		label string
		n     int
	}
	var items []item
	for _, t := range req.Tools {
		items = append(items, item{"tool definition: " + t.Name, cm.ToolTokens(t)})
	}
	for i, msg := range req.Messages {
		items = append(items, item{describeMessage(i, msg), cm.MessageTokens(msg)})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].n > items[j].n })
	if len(items) > 6 {
		items = items[:6]
	}
	w.WriteString("\nLargest items\n")
	for _, it := range items {
		fmt.Fprintf(&w, "  %7s  %s\n", formatTokens(it.n), it.label)
	}

	if m.cfg.General.Side == config.SideCloud {
		w.WriteString("\nCloud side: context limits arrive with the OpenRouter provider (stage 6).")
	} else {
		fmt.Fprintf(&w, "\nnum_ctx %s · compaction at %s · hard limit %s (num_ctx − num_predict − 512)\n",
			formatCtx(cm.NumCtx), formatTokens(cm.Threshold()), formatTokens(cm.Budget()))
		fmt.Fprintf(&w, "estimate: %.2f tokens per character, calibrated from real counts", b.Factor)
	}
	return w.String()
}

// describeMessage names a message for the /tokens list.
func describeMessage(i int, m provider.Message) string {
	preview := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		if r := []rune(s); len(r) > 50 {
			s = string(r[:50]) + "…"
		}
		return s
	}
	switch {
	case i == 0 && m.Role == provider.RoleSystem:
		return "system prompt"
	case m.Synthetic && strings.HasPrefix(m.Content, agent.SummaryPrefix):
		return "summary of earlier turns"
	case m.Role == provider.RoleTool:
		return fmt.Sprintf("#%d %s result: %s", i, m.ToolName, preview(m.Content))
	case m.Synthetic:
		return fmt.Sprintf("#%d %s", i, preview(m.Content))
	case m.Role == provider.RoleAssistant && len(m.ToolCalls) > 0 && strings.TrimSpace(m.Content) == "":
		return fmt.Sprintf("#%d assistant: calls %s", i, m.ToolCalls[0].Name)
	default:
		return fmt.Sprintf("#%d %s: %s", i, m.Role, preview(agent.StripToolMarkup(m.Content)))
	}
}
