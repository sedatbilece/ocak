package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/sedatbilece/ocak/internal/provider"
)

// Context management (PLAN.md L3, L4). Before every model request the
// ContextManager estimates the prompt size. Above the compaction threshold
// it shrinks the history, cheapest step first:
//
//  1. old tool outputs (all but the newest few) are replaced by a one-line note;
//  2. turns before the last KeepTurns are summarized by the model itself into
//     one message, together with the files those turns touched;
//  3. if the prompt still does not fit the hard budget, the oldest remaining
//     turns are dropped.
//
// Token counts are estimated from characters with a tokens-per-character
// factor that is calibrated against Ollama's real prompt_eval_count after
// every response.

// SummaryPrefix starts the message that replaces compacted turns.
const SummaryPrefix = "[Summary of the earlier conversation]"

// Defaults from PLAN.md.
const (
	DefaultCompactAt   = 0.75
	DefaultKeepTurns   = 4
	DefaultKeepResults = 3   // newest tool outputs kept in full
	safetyMargin       = 512 // tokens kept free besides num_predict
	summaryMaxTokens   = 600
	initialFactor      = 0.35 // tokens per character before calibration (pessimistic for code)
	summaryReserve     = 450  // tokens planned for a summary when choosing what to keep
	messageOverhead    = 4    // template tokens per message
)

// ContextManager keeps the prompt inside the model's context window. One
// instance lives for the whole session so its calibration carries over.
type ContextManager struct {
	Provider    provider.Provider
	NumCtx      int     // context window; 0 disables management
	NumPredict  int     // reserved for the reply
	CompactAt   float64 // compact above this share of NumCtx
	KeepTurns   int
	KeepResults int
	// Todos returns the model's current step list (todo tool). When
	// compaction removes the newest todo result, the list is attached to the
	// summary as it is, so the remaining steps are never paraphrased away.
	Todos func() string

	mu      sync.Mutex
	factor  float64
	last    Breakdown
	lastReq provider.ChatRequest
}

// LastRequest returns the most recent request sent to the model.
func (c *ContextManager) LastRequest() provider.ChatRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastReq
}

// MessageTokens estimates the tokens of one message.
func (c *ContextManager) MessageTokens(m provider.Message) int {
	return c.tokens(messageText(m))
}

// ToolTokens estimates the tokens of one tool definition.
func (c *ContextManager) ToolTokens(t provider.ToolSpec) int {
	data, _ := json.Marshal(t)
	return c.tokens(string(data))
}

// Breakdown is an estimated token breakdown of one request (/tokens).
type Breakdown struct {
	System, Tools, Summary, User, Assistant, ToolResults int
	Total                                                int // estimated prompt tokens
	Messages                                             int
	Actual                                               int  // prompt_eval_count of that request, 0 until known
	Anchored                                             bool // Total builds on the previous request's real count
	Factor                                               float64
	NumCtx, Threshold, Budget                            int
}

// Compaction describes what Prepare changed.
type Compaction struct {
	Before, After  int // estimated tokens
	ShrunkOutputs  int
	SummarizedMsgs int
	DroppedMsgs    int
	TrimmedMsgs    int   // large messages shortened in the middle
	SummaryErr     error // summarizing failed; older turns were dropped instead
	// SummaryUsage is what the summary request cost (tokens, and USD on the
	// cloud side), so the session total includes it.
	SummaryUsage *provider.Usage
}

func (c Compaction) String() string {
	var parts []string
	if c.ShrunkOutputs > 0 {
		parts = append(parts, fmt.Sprintf("%d old tool outputs shortened", c.ShrunkOutputs))
	}
	if c.SummarizedMsgs > 0 {
		parts = append(parts, fmt.Sprintf("%d messages summarized", c.SummarizedMsgs))
	}
	if c.DroppedMsgs > 0 {
		parts = append(parts, fmt.Sprintf("%d oldest messages dropped", c.DroppedMsgs))
	}
	if c.TrimmedMsgs > 0 {
		parts = append(parts, fmt.Sprintf("%d large messages shortened", c.TrimmedMsgs))
	}
	s := fmt.Sprintf("context compacted: ~%s → ~%s tokens (%s)", fmtK(c.Before), fmtK(c.After), strings.Join(parts, ", "))
	if c.SummaryErr != nil {
		s += "; summary failed: " + c.SummaryErr.Error()
	}
	return s
}

func fmtK(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fK", float64(n)/1000)
	}
	return fmt.Sprint(n)
}

func (c *ContextManager) getFactor() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.factor == 0 {
		c.factor = initialFactor
	}
	return c.factor
}

// Budget is the hard limit for the prompt: the reply and a safety margin
// must always fit (PLAN.md L4).
func (c *ContextManager) Budget() int {
	return c.NumCtx - c.NumPredict - safetyMargin
}

// Threshold is where compaction starts.
func (c *ContextManager) Threshold() int {
	at := c.CompactAt
	if at <= 0 || at >= 1 {
		at = DefaultCompactAt
	}
	t := int(at * float64(c.NumCtx))
	if b := c.Budget(); b < t {
		t = b
	}
	return t
}

func (c *ContextManager) keepTurns() int {
	if c.KeepTurns > 0 {
		return c.KeepTurns
	}
	return DefaultKeepTurns
}

func (c *ContextManager) keepResults() int {
	if c.KeepResults > 0 {
		return c.KeepResults
	}
	return DefaultKeepResults
}

// tokens estimates the tokens of a text.
func (c *ContextManager) tokens(s string) int {
	return int(float64(utf8.RuneCountInString(s))*c.getFactor()) + messageOverhead
}

func messageText(m provider.Message) string {
	s := m.Content
	for _, tc := range m.ToolCalls {
		args, _ := json.Marshal(tc.Arguments)
		s += tc.Name + string(args)
	}
	return s // Thinking is never sent, so it is never counted
}

// Estimate returns the token breakdown of a request. When the request
// extends the last one sent (same messages plus new ones), Total is anchored
// on the real prompt_eval_count of that request and only the new messages
// are estimated. Code tokenizes very differently from prose, so this is far
// more accurate than a characters-based estimate alone.
func (c *ContextManager) Estimate(req provider.ChatRequest) Breakdown {
	b := c.estimateParts(req)
	c.mu.Lock()
	last, actual := c.lastReq, c.last.Actual
	c.mu.Unlock()
	if actual > 0 && len(last.Tools) == len(req.Tools) && isPrefix(last.Messages, req.Messages) {
		n := 0
		for _, m := range req.Messages[len(last.Messages):] {
			n += c.tokens(messageText(m))
		}
		b.Total, b.Anchored = actual+n, true
	}
	return b
}

// isPrefix reports whether a is the start of b.
func isPrefix(a, b []provider.Message) bool {
	if len(a) == 0 || len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i].Role != b[i].Role || a[i].Content != b[i].Content || len(a[i].ToolCalls) != len(b[i].ToolCalls) {
			return false
		}
	}
	return true
}

// estimateParts estimates every part of a request from its characters.
func (c *ContextManager) estimateParts(req provider.ChatRequest) Breakdown {
	b := Breakdown{Factor: c.getFactor(), NumCtx: c.NumCtx, Threshold: c.Threshold(), Budget: c.Budget(), Messages: len(req.Messages)}
	if len(req.Tools) > 0 {
		specs, _ := json.Marshal(req.Tools)
		b.Tools = c.tokens(string(specs))
	}
	for i, m := range req.Messages {
		n := c.tokens(messageText(m))
		switch {
		case i == 0 && m.Role == provider.RoleSystem:
			b.System += n
		case m.Role == provider.RoleTool || (m.Synthetic && strings.HasSuffix(firstLineOf(m.Content), " result]")):
			b.ToolResults += n
		case m.Synthetic && strings.HasPrefix(m.Content, SummaryPrefix):
			b.Summary += n
		case m.Role == provider.RoleAssistant:
			b.Assistant += n
		default:
			b.User += n
		}
	}
	b.Total = b.System + b.Tools + b.Summary + b.User + b.Assistant + b.ToolResults
	return b
}

// Last returns the breakdown of the most recent request.
func (c *ContextManager) Last() Breakdown {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Observe records the real prompt size of a request and recalibrates the
// estimate. truncated reports that the server most likely cut the prompt.
func (c *ContextManager) Observe(req provider.ChatRequest, promptTokens int) (truncated bool) {
	b := c.Estimate(req)
	raw := c.estimateParts(req)
	b.Actual = promptTokens
	if c.NumCtx > 0 && b.Total > c.NumCtx+c.NumCtx/20 && promptTokens <= c.NumCtx {
		truncated = true // never calibrate on a cut prompt
	} else if promptTokens > 0 && raw.Total > 0 {
		chars := float64(raw.Total) / raw.Factor // invert the estimate (approximately)
		measured := float64(promptTokens) / chars
		c.mu.Lock()
		switch r := measured / c.factor; {
		case r > 1.05:
			// Underestimating is the dangerous direction: correct at once,
			// with a little headroom.
			c.factor = clamp(measured*1.05, 0.12, 0.6)
		case r < 0.87:
			// Overestimating only wastes some context: move smoothly
			// (PLAN.md L3: adjust on a >15% difference).
			c.factor = clamp(0.5*c.factor+0.5*measured, 0.12, 0.6)
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.last, c.lastReq = b, req
	c.mu.Unlock()
	return truncated
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Prepare returns req with its history shrunk to fit, and a report when
// anything changed. req.Messages[0] must be the system prompt.
func (c *ContextManager) Prepare(ctx context.Context, req provider.ChatRequest) (provider.ChatRequest, *Compaction) {
	if c == nil || c.NumCtx <= 0 || len(req.Messages) < 2 {
		return req, nil
	}
	before := c.Estimate(req).Total
	if before <= c.Threshold() {
		return req, nil
	}
	rep := &Compaction{Before: before}
	msgs := append([]provider.Message(nil), req.Messages...)
	size := func() int { r := req; r.Messages = msgs; return c.Estimate(r).Total }

	// 1. Shorten old tool outputs.
	msgs, rep.ShrunkOutputs = shrinkToolOutputs(msgs, c.keepResults())

	// 2. Summarize everything before the most recent turns. Keep as many
	// recent turns (up to KeepTurns) as fit next to a summary; older turns,
	// including an earlier summary, are merged into one new summary. Turns
	// are never dropped unsummarized unless the summary itself fails.
	if size() > c.Threshold() {
		starts := turnStarts(msgs)
		keep := min(c.keepTurns(), len(starts))
		for keep > 1 && c.sizeWithSummary(req, msgs[0], msgs[starts[len(starts)-keep]:]) > c.Threshold() {
			keep--
		}
		if keep > 0 && len(starts) > keep {
			cut := starts[len(starts)-keep]
			old := msgs[1:cut]
			summary, usage, err := c.summarize(ctx, req, old)
			rep.SummaryUsage = usage
			if ctx.Err() != nil {
				return req, nil
			}
			if err != nil {
				rep.SummaryErr = err
				kept := []provider.Message{msgs[0]}
				if isSummary(msgs[1]) { // keep the previous summary at least
					kept = append(kept, msgs[1])
				}
				rep.DroppedMsgs += cut - len(kept)
				msgs = append(kept, msgs[cut:]...)
			} else {
				sum := provider.Message{Role: provider.RoleUser, Content: summary, Synthetic: true}
				rep.SummarizedMsgs = len(old)
				msgs = append([]provider.Message{msgs[0], sum}, msgs[cut:]...)
			}
		}
	}

	if c.Todos != nil {
		msgs = attachTodos(msgs, c.Todos())
	}

	// 3. Still over the hard budget (one huge turn): keep only the newest
	// tool output in full, then shorten the largest messages.
	if size() > c.Budget() {
		var n int
		msgs, n = shrinkToolOutputs(msgs, 1)
		rep.ShrunkOutputs += n
	}
	for i := 0; i < 20 && size() > c.Budget(); i++ {
		if !shortenLargest(msgs) {
			break
		}
		rep.TrimmedMsgs++
	}

	if rep.ShrunkOutputs == 0 && rep.SummarizedMsgs == 0 && rep.DroppedMsgs == 0 && rep.TrimmedMsgs == 0 {
		return req, nil // nothing could be done; the request goes as it is
	}
	req.Messages = msgs
	rep.After = size()
	return req, rep
}

// sizeWithSummary estimates system + a summary of summaryReserve tokens + rest.
func (c *ContextManager) sizeWithSummary(req provider.ChatRequest, sys provider.Message, rest []provider.Message) int {
	r := req
	r.Messages = append([]provider.Message{sys}, rest...)
	return c.estimateParts(r).Total + summaryReserve
}

func isSummary(m provider.Message) bool {
	return m.Synthetic && strings.HasPrefix(m.Content, SummaryPrefix)
}

// shortenLargest cuts the middle out of the largest message (never the
// system prompt or a summary). It reports false when nothing is big enough.
func shortenLargest(msgs []provider.Message) bool {
	best, size := -1, 800
	for i, m := range msgs {
		if i == 0 || isSummary(m) {
			continue
		}
		if n := utf8.RuneCountInString(m.Content); n > size {
			best, size = i, n
		}
	}
	if best < 0 {
		return false
	}
	r := []rune(msgs[best].Content)
	head, tail := len(r)*3/10, len(r)/5
	msgs[best].Content = string(r[:head]) +
		fmt.Sprintf("\n[… %d characters cut to fit the context …]\n", len(r)-head-tail) + string(r[len(r)-tail:])
	return true
}

// turnStarts returns the indexes of messages that start a turn: real user
// messages (not tool results, reminders or summaries).
func turnStarts(msgs []provider.Message) []int {
	var out []int
	for i, m := range msgs {
		if m.Role == provider.RoleUser && !m.Synthetic {
			out = append(out, i)
		}
	}
	return out
}

// shrinkToolOutputs replaces all but the newest keep tool outputs with a
// one-line note. It returns the new slice and how many were shortened.
func shrinkToolOutputs(msgs []provider.Message, keep int) ([]provider.Message, int) {
	var idx []int
	lastTodo := -1 // the current step list is small and must stay readable
	for i, m := range msgs {
		if isTodoResult(m) {
			lastTodo = i
		}
	}
	for i, m := range msgs {
		if isToolResult(m) && i != lastTodo && !strings.Contains(m.Content, removedNote) {
			idx = append(idx, i)
		}
	}
	if len(idx) <= keep {
		return msgs, 0
	}
	out := append([]provider.Message(nil), msgs...)
	n := 0
	for _, i := range idx[:len(idx)-keep] {
		m := out[i]
		head := firstLineOf(m.Content)
		if m.Role != provider.RoleTool { // text mode: "[read result]" then the output
			rest := strings.TrimPrefix(m.Content, head+"\n")
			head = head + "\n" + firstLineOf(rest)
		}
		if len(head) > 160 {
			head = head[:160] + "…"
		}
		m.Content = head + "\n" + removedNote
		out[i] = m
		n++
	}
	return out, n
}

const removedNote = "[output removed to save context; run the tool again if you need it]"

func isToolResult(m provider.Message) bool {
	return m.Role == provider.RoleTool || (m.Synthetic && strings.HasSuffix(firstLineOf(m.Content), " result]"))
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// compactPrompt asks the model for a summary it can continue from.
const compactPrompt = `You compress a coding conversation so it can continue without the full text.
Write a summary of at most 250 words in plain text, no preamble. Keep:
- facts the user told you (names, codenames, preferences) and their instructions;
- decisions made and changes done: which files, which names were renamed to what;
- work that is unfinished or was promised.
If the conversation starts with an earlier summary, carry over every fact in it
unless it was changed later. Copy names, identifiers, numbers and paths exactly.
Drop greetings, tool output details and anything already resolved.`

// summarize asks the model to compress old messages into one summary text.
func (c *ContextManager) summarize(ctx context.Context, req provider.ChatRequest, old []provider.Message) (string, *provider.Usage, error) {
	// Keep the transcript itself well inside the window.
	maxChars := int(float64(c.Budget()-summaryMaxTokens-400) / c.getFactor() * 0.8)
	transcript := renderTranscript(old, maxChars)
	think := false
	sreq := provider.ChatRequest{
		Model: req.Model,
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: compactPrompt},
			{Role: provider.RoleUser, Content: transcript},
		},
		MaxTokens: summaryMaxTokens,
		Think:     &think,
		NumCtx:    req.NumCtx,
		KeepAlive: req.KeepAlive,
	}
	ch, err := c.Provider.Chat(ctx, sreq)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	var usage *provider.Usage
	for ev := range ch {
		switch ev.Kind {
		case provider.EventTextDelta:
			b.WriteString(ev.Text)
		case provider.EventUsage:
			usage = ev.Usage
		case provider.EventError:
			err = ev.Err
		}
	}
	if err != nil {
		return "", usage, err
	}
	text := strings.TrimSpace(StripToolMarkup(b.String()))
	if text == "" {
		return "", usage, fmt.Errorf("the model returned an empty summary")
	}
	out := SummaryPrefix + "\n" + text
	if files := touchedFiles(old); len(files) > 0 {
		out += "\nFiles involved: " + strings.Join(files, ", ")
	}
	return out, usage, nil
}

// renderTranscript writes messages as plain text for the summarizer, with
// tool output shortened, newest content preferred when over maxChars.
func renderTranscript(msgs []provider.Message, maxChars int) string {
	var parts []string
	for _, m := range msgs {
		var s string
		switch {
		case m.Synthetic && strings.HasPrefix(m.Content, SummaryPrefix):
			s = "Earlier summary:\n" + strings.TrimPrefix(stripTodos(m.Content), SummaryPrefix+"\n")
		case isToolResult(m):
			s = "Tool result: " + clip(m.Content, 300)
		case m.Role == provider.RoleUser && m.Synthetic:
			continue // reminders
		case m.Role == provider.RoleUser:
			s = "User: " + clip(m.Content, 2000)
		case m.Role == provider.RoleAssistant:
			s = "Assistant: " + clip(StripToolMarkup(m.Content), 1500)
			for _, tc := range m.ToolCalls {
				args, _ := json.Marshal(tc.Arguments)
				s += fmt.Sprintf("\n  called %s %s", tc.Name, clip(string(args), 200))
			}
		default:
			continue
		}
		parts = append(parts, s)
	}
	// Over the limit: drop from the oldest end, but keep an earlier summary.
	total := 0
	for _, p := range parts {
		total += len(p) + 2
	}
	for total > maxChars && len(parts) > 1 {
		i := 0
		if strings.HasPrefix(parts[0], "Earlier summary:") {
			i = 1
		}
		if i >= len(parts)-1 {
			break
		}
		total -= len(parts[i]) + 2
		parts = append(parts[:i], parts[i+1:]...)
	}
	return "Conversation to summarize:\n\n" + strings.Join(parts, "\n\n")
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// touchedFiles lists file paths used by tool calls, in first-use order.
func touchedFiles(msgs []provider.Message) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range msgs {
		for _, tc := range m.ToolCalls {
			if p, ok := tc.Arguments["path"].(string); ok && p != "" && p != "." && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	sort.Strings(out)
	return out
}

// todoHeader starts the step list attached to a summary.
const todoHeader = "[Your current todo list, unchanged; keep working through it]"

// isTodoResult reports a successful todo tool result.
func isTodoResult(m provider.Message) bool {
	switch {
	case m.Role == provider.RoleTool:
		return m.ToolName == "todo" && !strings.HasPrefix(m.Content, "Error:")
	case m.Synthetic && strings.HasPrefix(m.Content, "[todo result]\n"):
		return !strings.HasPrefix(strings.TrimPrefix(m.Content, "[todo result]\n"), "Error:")
	}
	return false
}

// stripTodos removes an attached step list from a summary.
func stripTodos(s string) string {
	if i := strings.Index(s, "\n\n"+todoHeader); i >= 0 {
		return s[:i]
	}
	if strings.HasPrefix(s, SummaryPrefix+"\n"+todoHeader) {
		return SummaryPrefix
	}
	return s
}

// attachTodos makes sure the current step list survives compaction. If the
// newest todo result is still in msgs nothing changes; otherwise the list is
// appended to the summary (msgs[1]), or a summary message carrying only the
// list is inserted after the system prompt.
func attachTodos(msgs []provider.Message, list string) []provider.Message {
	hasSummary := len(msgs) > 1 && isSummary(msgs[1])
	if hasSummary {
		m := msgs[1]
		m.Content = stripTodos(m.Content)
		msgs[1] = m
	}
	if strings.TrimSpace(list) == "" {
		return msgs
	}
	for _, m := range msgs {
		if isTodoResult(m) && !strings.Contains(m.Content, removedNote) {
			return msgs
		}
	}
	section := todoHeader + "\n" + list
	if hasSummary {
		msgs[1].Content += "\n\n" + section
		return msgs
	}
	sum := provider.Message{Role: provider.RoleUser, Content: SummaryPrefix + "\n" + section, Synthetic: true}
	return append(msgs[:1], append([]provider.Message{sum}, msgs[1:]...)...)
}
