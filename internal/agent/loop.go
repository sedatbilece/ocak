// Package agent runs the model → tool → model loop (PLAN.md 3.3).
//
// Run streams Events to the UI. History changes are reported as EventMessage
// so the UI's copy of the conversation stays in sync even if the turn is
// cancelled half way. Permission questions are sent as EventPermission with a
// reply channel; the loop waits for the answer.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/tools"
)

// Defaults from PLAN.md 3.3.
const (
	DefaultMaxSteps = 25
	maxRepeats      = 3
	maxNudges       = 2 // retries after an empty or announce-only reply, per turn
)

// announcedNudge is sent when a reply promises an action but calls no tool.
const announcedNudge = "You said what you would do but made no tool call, so nothing changed. " +
	"Make the tool call now, or say that the task is finished."

// announceRe matches a reply that ends by announcing an action
// ("Let me fix that.", "I will now update the file:", "I need to edit
// store.go."). A dot followed by a non-space (store.go, all=true) does not
// end the sentence.
var announceRe = regexp.MustCompile(`(?i)\b(let me|i will|i'll|i am going to|i'm going to|now i|i need to|i have to|i still need to)\b(?:[^.!?\n]|\.\S)*[.:!]?\s*$`)

// AnnouncesAction reports whether text ends by announcing an action.
func AnnouncesAction(text string) bool {
	m := announceRe.FindString(strings.TrimSpace(text))
	if m == "" {
		return false
	}
	// Polite closings are not actions.
	low := strings.ToLower(m)
	return !strings.HasPrefix(low, "let me know") && !strings.HasPrefix(low, "i'll be happy") && !strings.HasPrefix(low, "i will be happy")
}

// emptyReplyNudge is sent after an empty reply. It names the usual cause.
const emptyReplyNudge = "Your last reply was empty, so your tool call was lost. It was probably invalid JSON: " +
	`inside JSON strings write a tab as \t and a newline as \n. Make the call again.`

// EventKind identifies an Event.
type EventKind int

const (
	EventTextDelta EventKind = iota
	EventThinkingDelta
	EventMessage    // Message was appended to the conversation
	EventToolStart  // a tool call is about to run (after permission)
	EventToolResult // a tool call finished
	EventPermission // the user must answer Permission.Reply
	EventUsage
	EventError      // a fatal error; the turn ends
	EventNote       // something the user should know; the turn continues
	EventWarning    // a problem the user should see (e.g. the prompt was truncated)
	EventCompacted  // the history was compacted; History replaces it
	EventToolOutput // live output of the running tool (Text is the new piece)
)

// Event is one item of a turn.
type Event struct {
	Kind       EventKind
	Text       string
	Message    *provider.Message
	Call       *provider.ToolCall
	Describe   string // one-line description of Call
	Result     *tools.Result
	Usage      *provider.Usage
	Permission *PermissionRequest
	Err        error
	// History is the conversation after compaction, without the system
	// prompt (EventCompacted).
	History []provider.Message
}

// Answer is the user's reply to a permission question.
type Answer int

const (
	AnswerNo Answer = iota
	AnswerYes
	AnswerAlways
	AnswerStop // deny and end the turn
)

// PermissionRequest asks the user to approve one tool call.
type PermissionRequest struct {
	Tool     string
	Describe string
	Reason   string // e.g. "writes outside the working directory"
	Preview  string // diff for edit/write, the command for bash
	Always   string // what "always" allows, e.g. "`go test` commands"
	Reply    chan Answer
}

// Agent holds what one turn needs. It is cheap to build per turn.
type Agent struct {
	Provider provider.Provider
	Tools    []tools.Tool
	// Known lists every tool name, so a call to an existing tool that is not
	// enabled (e.g. edit in plan mode) gets a clear error.
	Known map[string]tools.Tool
	Env   *tools.Env
	Perm  *permission.Checker
	// TextTools describes tools in the system prompt and parses calls from the
	// reply text, for models without native tool calling (PLAN.md L6).
	TextTools bool
	// PlanMode only explains refusals; Tools must already be read-only.
	PlanMode bool
	// Bypass runs calls that would ask without asking. Deny decisions
	// (bash_deny, outside the working directory, a tool set to deny) stand.
	Bypass   bool
	MaxSteps int
	// Ctx keeps the prompt inside the context window; nil disables it.
	Ctx *ContextManager
}

// Run starts a turn. req.Messages must hold the system prompt and history;
// req.Tools is filled by the agent. The channel closes when the turn ends.
func (a *Agent) Run(ctx context.Context, req provider.ChatRequest) <-chan Event {
	out := make(chan Event)
	go func() {
		defer close(out)
		a.loop(ctx, req, out)
	}()
	return out
}

type turn struct {
	ctx     context.Context
	out     chan<- Event
	repeats map[string]int
}

func (t *turn) send(ev Event) bool {
	select {
	case t.out <- ev:
		return true
	case <-t.ctx.Done():
		return false
	}
}

func (a *Agent) loop(ctx context.Context, req provider.ChatRequest, out chan<- Event) {
	t := &turn{ctx: ctx, out: out, repeats: map[string]int{}}
	maxSteps := a.MaxSteps
	if maxSteps <= 0 {
		maxSteps = DefaultMaxSteps
	}
	names := make(map[string]bool, len(a.Tools))
	for _, tl := range a.Tools {
		names[tl.Name()] = true
	}
	if !a.TextTools {
		req.Tools = tools.Specs(a.Tools)
	} else {
		req.Tools = nil
	}

	nudges := 0
	for step := 0; step < maxSteps; step++ {
		if a.Ctx != nil {
			r, rep := a.Ctx.Prepare(ctx, req)
			if ctx.Err() != nil {
				return
			}
			if rep != nil {
				req = r
				hist := append([]provider.Message(nil), req.Messages[1:]...)
				if !t.send(Event{Kind: EventCompacted, Text: rep.String(), History: hist, Usage: rep.SummaryUsage}) {
					return
				}
			}
		}
		text, calls, ok := a.stream(t, req)
		if !ok {
			return
		}
		if len(calls) == 0 && len(a.Tools) > 0 {
			calls = ParseToolCalls(text, names)
		}
		if strings.TrimSpace(text) == "" && len(calls) == 0 && len(a.Tools) > 0 && nudges < maxNudges {
			// An empty reply usually means Ollama dropped a tool call it could
			// not parse (e.g. a raw tab in a JSON string). Ask again once.
			nudges++
			nudge := provider.Message{Role: provider.RoleUser, Content: emptyReplyNudge, Synthetic: true}
			req.Messages = append(req.Messages, nudge)
			if !t.send(Event{Kind: EventNote, Text: "the model's reply was empty (its tool call could not be parsed); asking again"}) ||
				!t.send(Event{Kind: EventMessage, Message: &nudge}) {
				return
			}
			continue
		}
		assistant := provider.Message{Role: provider.RoleAssistant, Content: text, ToolCalls: calls}
		req.Messages = append(req.Messages, assistant)
		if !t.send(Event{Kind: EventMessage, Message: &assistant}) {
			return
		}
		if len(calls) == 0 && len(a.Tools) > 0 && nudges < maxNudges && AnnouncesAction(text) {
			// "Let me fix that." with no tool call: small models often stop here.
			nudges++
			nudge := provider.Message{Role: provider.RoleUser, Content: announcedNudge, Synthetic: true}
			req.Messages = append(req.Messages, nudge)
			if !t.send(Event{Kind: EventNote, Text: "the model said it would act but made no tool call; asking it to continue"}) ||
				!t.send(Event{Kind: EventMessage, Message: &nudge}) {
				return
			}
			continue
		}
		if len(calls) == 0 {
			return // the model answered without tools: the turn is done
		}

		stop := false
		for i := range calls {
			call := calls[i]
			res, end := a.runCall(t, call)
			if ctx.Err() != nil {
				return
			}
			msg := a.resultMessage(call, res)
			req.Messages = append(req.Messages, msg)
			if !t.send(Event{Kind: EventMessage, Message: &msg}) {
				return
			}
			if end {
				stop = true
				// Remaining calls get a result too, so every call is answered.
				for _, rest := range calls[i+1:] {
					m := a.resultMessage(rest, tools.Result{Output: "Error: not run; the turn was stopped.", IsError: true})
					req.Messages = append(req.Messages, m)
					if !t.send(Event{Kind: EventMessage, Message: &m}) {
						return
					}
				}
				break
			}
		}
		if stop {
			return
		}
	}
	t.send(Event{Kind: EventNote, Text: fmt.Sprintf("stopped after %d steps (limit); send a message to continue", maxSteps)})
}

// stream runs one model request and forwards deltas and usage.
func (a *Agent) stream(t *turn, req provider.ChatRequest) (text string, calls []provider.ToolCall, ok bool) {
	ch, err := a.Provider.Chat(t.ctx, req)
	if err != nil {
		t.send(Event{Kind: EventError, Err: err})
		return "", nil, false
	}
	var b strings.Builder
	failed := false
	for ev := range ch {
		switch ev.Kind {
		case provider.EventTextDelta:
			b.WriteString(ev.Text)
			if !t.send(Event{Kind: EventTextDelta, Text: ev.Text}) {
				return "", nil, false
			}
		case provider.EventThinkingDelta:
			if !t.send(Event{Kind: EventThinkingDelta, Text: ev.Text}) {
				return "", nil, false
			}
		case provider.EventToolCall:
			if ev.ToolCall != nil {
				calls = append(calls, *ev.ToolCall)
			}
		case provider.EventUsage:
			if a.Ctx != nil && ev.Usage != nil && a.Ctx.Observe(req, ev.Usage.PromptTokens) {
				if !t.send(Event{Kind: EventWarning, Text: fmt.Sprintf(
					"the prompt (~%d tokens) did not fit num_ctx %d: the server cut it, so the oldest messages did not reach the model",
					a.Ctx.Estimate(req).Total, a.Ctx.NumCtx)}) {
					return "", nil, false
				}
			}
			if !t.send(Event{Kind: EventUsage, Usage: ev.Usage}) {
				return "", nil, false
			}
		case provider.EventError:
			failed = true
			t.send(Event{Kind: EventError, Err: ev.Err})
		}
	}
	if failed || t.ctx.Err() != nil {
		return "", nil, false
	}
	return b.String(), calls, true
}

// runCall checks permission and runs one call. end reports that the turn
// must stop (the user chose stop, or the model is looping).
func (a *Agent) runCall(t *turn, call provider.ToolCall) (res tools.Result, end bool) {
	tl, enabled := a.lookup(call.Name)
	if tl == nil {
		return a.fail(t, call, "", fmt.Sprintf("unknown tool %q. Available tools: %s.", call.Name, a.toolList())), false
	}
	desc := tl.Describe(call.Arguments)
	if !enabled {
		why := fmt.Sprintf("%s is not available now. Available tools: %s.", call.Name, a.toolList())
		if a.PlanMode {
			why = fmt.Sprintf("%s is not available in plan mode (read-only). Describe the change instead; the user can switch to build mode.", call.Name)
		}
		return a.fail(t, call, desc, why), false
	}

	key := call.Name + " " + canonicalArgs(call.Arguments)
	if !tools.IsJobQuery(call.Name, call.Arguments) { // polling a job's output is not a loop
		t.repeats[key]++
	}
	if t.repeats[key] >= maxRepeats {
		// The call's line first, then the note that explains the stop.
		res := a.fail(t, call, desc, "the same call was repeated 3 times; stopping.")
		t.send(Event{Kind: EventNote, Text: fmt.Sprintf("stopped: the model repeated the same call %d times (%s)", maxRepeats, desc)})
		return res, true
	}

	decision, reason := a.Perm.Check(tl, a.Env, call.Arguments)
	if decision == permission.Ask && a.Bypass {
		decision = permission.Allow
	}
	switch decision {
	case permission.Deny:
		return a.fail(t, call, desc, "not allowed: "+reason+"."), false
	case permission.Ask:
		preview := ""
		if p, ok := tl.(tools.Previewer); ok {
			preview = p.Preview(a.Env, call.Arguments)
		}
		if call.Name == "bash" {
			preview = fmt.Sprint(call.Arguments["command"])
		}
		grant := a.Perm.GrantKey(tl, a.Env, call.Arguments)
		req := &PermissionRequest{Tool: call.Name, Describe: desc, Reason: reason, Preview: preview,
			Always: permission.GrantLabel(grant), Reply: make(chan Answer, 1)}
		if !t.send(Event{Kind: EventPermission, Permission: req}) {
			return tools.Result{}, true
		}
		var ans Answer
		select {
		case ans = <-req.Reply:
		case <-t.ctx.Done():
			return tools.Result{}, true
		}
		switch ans {
		case AnswerNo:
			return a.fail(t, call, desc, "the user denied this call. Ask what they want instead, or try another way."), false
		case AnswerStop:
			return a.fail(t, call, desc, "the user denied this call and stopped the turn."), true
		case AnswerAlways:
			a.Perm.AllowAlways(grant)
		}
	}

	c := call
	if !t.send(Event{Kind: EventToolStart, Call: &c, Describe: desc}) {
		return tools.Result{}, true
	}
	live := tools.WithProgress(t.ctx, func(text string) { t.send(Event{Kind: EventToolOutput, Text: text}) })
	res = tl.Run(live, a.Env, call.Arguments)
	t.send(Event{Kind: EventToolResult, Call: &c, Describe: desc, Result: &res})
	return res, false
}

// fail reports a call that did not run, to the UI and (via the result) the model.
func (a *Agent) fail(t *turn, call provider.ToolCall, desc, msg string) tools.Result {
	if desc == "" {
		desc = call.Name
	}
	res := tools.Result{Output: "Error: " + msg, IsError: true, Summary: msg}
	c := call
	t.send(Event{Kind: EventToolResult, Call: &c, Describe: desc, Result: &res})
	return res
}

func (a *Agent) lookup(name string) (tl tools.Tool, enabled bool) {
	for _, x := range a.Tools {
		if x.Name() == name {
			return x, true
		}
	}
	if a.Known != nil {
		if x, ok := a.Known[name]; ok {
			return x, false
		}
	}
	return nil, false
}

func (a *Agent) toolList() string {
	var n []string
	for _, x := range a.Tools {
		n = append(n, x.Name())
	}
	if len(n) == 0 {
		return "none"
	}
	return strings.Join(n, ", ")
}

// resultMessage turns a tool result into a history message. Models without
// native tool calling get it as a user message, since their chat template may
// drop the tool role.
func (a *Agent) resultMessage(call provider.ToolCall, res tools.Result) provider.Message {
	if a.TextTools {
		return provider.Message{Role: provider.RoleUser, Content: fmt.Sprintf("[%s result]\n%s", call.Name, res.Output), Synthetic: true}
	}
	return provider.Message{Role: provider.RoleTool, Content: res.Output, ToolCallID: call.ID, ToolName: call.Name}
}

// canonicalArgs renders arguments with sorted keys, for repeat detection.
func canonicalArgs(args map[string]any) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v, _ := json.Marshal(args[k])
		b.WriteString(k + "=" + string(v) + ";")
	}
	return b.String()
}
