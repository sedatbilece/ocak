package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// multiedit applies several edits to one file in one call, all or nothing
// (ARAC-ADAYLARI.md B). Each edit uses edit's matching (exact, then without
// line numbers, then loose whitespace) on the text as left by the edits
// before it. It needs the same permission as edit.

// maxMultiEdits keeps one call reviewable in the permission dialog.
const maxMultiEdits = 20

type oneEdit struct {
	Old, New string
	All      bool
}

type multiEditTool struct{}

func (multiEditTool) Name() string   { return "multiedit" }
func (multiEditTool) ReadOnly() bool { return false }

func (multiEditTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "multiedit",
		Description: `Several edits to one file at once, in order; if one fails, nothing changes. edits: [{old, new, all?}], each like edit.`,
		Parameters: map[string]any{
			"type":     "object",
			"required": []string{"path", "edits"},
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "File path"},
				"edits": map[string]any{
					"type":        "array",
					"description": "Edits in order",
					"items": map[string]any{
						"type":     "object",
						"required": []string{"old", "new"},
						"properties": map[string]any{
							"old": map[string]any{"type": "string"},
							"new": map[string]any{"type": "string"},
							"all": map[string]any{"type": "boolean"},
						},
					},
				},
			},
		},
	}
}

// parseEdits reads the edits argument. Small models sometimes send the array
// as a JSON string, or a single object instead of an array.
func parseEdits(v any) ([]oneEdit, error) {
	if s, ok := v.(string); ok {
		var decoded any
		s = strings.TrimSpace(s)
		if err := json.Unmarshal([]byte(s), &decoded); err != nil {
			// Models copy tab-indented code into the string as raw tabs and
			// newlines, which JSON does not allow inside strings.
			if err := json.Unmarshal([]byte(escapeRawControls(s)), &decoded); err != nil {
				return nil, fmt.Errorf(`edits must be a list like [{"old": "a", "new": "b"}]`)
			}
		}
		v = decoded
	}
	if m, ok := v.(map[string]any); ok {
		v = []any{m}
	}
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf(`edits must be a non-empty list like [{"old": "a", "new": "b"}]`)
	}
	out := make([]oneEdit, 0, len(list))
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf(`edit %d is not an object; each edit is {"old": "...", "new": "..."}`, i+1)
		}
		if _, has := m["new"]; !has {
			return nil, fmt.Errorf("edit %d has no new text", i+1)
		}
		out = append(out, oneEdit{Old: str(m, "old"), New: str(m, "new"), All: boolArg(m, "all")})
	}
	return out, nil
}

func (multiEditTool) Describe(args map[string]any) string {
	d := "multiedit " + str(args, "path")
	if edits, err := parseEdits(args["edits"]); err == nil {
		d += " (" + plural(len(edits), "edit") + ")"
	}
	return d
}

// apply runs every edit in memory. steps holds the text before each edit and
// after the last, for the preview.
func (multiEditTool) apply(env *Env, args map[string]any) (path string, steps []string, res *Result) {
	p, text, res := loadEditable(env, args, "multiedit")
	if res != nil {
		return p, nil, res
	}
	edits, err := parseEdits(args["edits"])
	if err != nil {
		r := errorf("%v", err)
		return p, nil, &r
	}
	if len(edits) > maxMultiEdits {
		r := errorf("%d edits in one call; send at most %d and continue with another call", len(edits), maxMultiEdits)
		return p, nil, &r
	}
	steps = []string{text}
	for i, e := range edits {
		next, r := replaceIn(text, e.Old, e.New, e.All, env.Rel(p))
		if r != nil {
			msg := strings.TrimPrefix(r.Output, "Error: ")
			if len(edits) > 1 {
				msg += fmt.Sprintf(" The file was not changed; fix edit %d and send all %d edits again.", i+1, len(edits))
			}
			fr := errorf("edit %d of %d: %s", i+1, len(edits), msg)
			return p, nil, &fr
		}
		text = next
		steps = append(steps, text)
	}
	return p, steps, nil
}

// Preview shows each edit's hunk in order, as one diff.
func (t multiEditTool) Preview(env *Env, args map[string]any) string {
	_, steps, res := t.apply(env, args)
	if res != nil {
		return ""
	}
	return stepsDiff(steps, diffMaxLines)
}

// stepsDiff is one diff of every edit's hunk, in order.
func stepsDiff(steps []string, maxLines int) string {
	var hunks []string
	for i := 1; i < len(steps); i++ {
		hunks = append(hunks, diffLimited(steps[i-1], steps[i], maxLines))
	}
	lines := strings.Split(strings.Join(hunks, "\n"), "\n")
	if len(lines) > maxLines {
		more := len(lines) - maxLines
		lines = append(lines[:maxLines], fmt.Sprintf("… %d more lines", more))
	}
	return strings.Join(lines, "\n")
}

func (t multiEditTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p, steps, res := t.apply(env, args)
	if res != nil {
		return *res
	}
	before, after := steps[0], steps[len(steps)-1]
	if before == after {
		return errorf("the edits cancel out, so %s would not change.", env.Rel(p))
	}
	if r := writeVerified(env, p, after); r != nil {
		return *r
	}
	// Counted like edit: the region from the first to the last change.
	added, removed := lineDelta(before, after)
	n := len(steps) - 1
	var pairs []string
	if edits, err := parseEdits(args["edits"]); err == nil {
		for _, e := range edits {
			pairs = append(pairs, e.Old, e.New)
		}
	}
	return env.afterEdit(ctx, p, Result{
		Output: fmt.Sprintf("edited %s: %s applied (+%d -%d lines)", env.Rel(p), plural(n, "edit"), added, removed) +
			leftoverNote(after, env.Rel(p), pairs...),
		Summary: fmt.Sprintf("%s, +%d -%d", plural(n, "edit"), added, removed),
		Diff:    stepsDiff(steps, resultDiffMaxLines),
	})
}

// escapeRawControls escapes raw control characters inside JSON strings
// (the same repair the agent applies to text-mode tool calls).
func escapeRawControls(s string) string {
	var b strings.Builder
	inString, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			escaped = false
		case inString && r == '\\':
			escaped = true
		case r == '"':
			inString = !inString
		case inString && r < 0x20:
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
