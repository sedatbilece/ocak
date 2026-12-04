package tui

// Input history (docs/ARAYUZ-EKSIKLER.md #11): ↑ on the input's first line
// brings back earlier messages and commands, ↓ on its last line goes forward
// and finally restores what was being typed. Kept for the session only.

// maxInputHistory caps the remembered inputs.
const maxInputHistory = 200

type inputHistory struct {
	items []string
	pos   int    // index of the shown item; len(items) when not browsing
	draft string // the text typed before browsing started
}

// add records a sent input; a repeat of the last one is not stored twice.
func (h *inputHistory) add(s string) {
	if n := len(h.items); n == 0 || h.items[n-1] != s {
		h.items = append(h.items, s)
		if len(h.items) > maxInputHistory {
			h.items = h.items[len(h.items)-maxInputHistory:]
		}
	}
	h.pos, h.draft = len(h.items), ""
}

// prev returns the earlier item; ok is false at the oldest one.
func (h *inputHistory) prev(current string) (string, bool) {
	if h.pos > len(h.items) {
		h.pos = len(h.items)
	}
	if h.pos == 0 {
		return "", false
	}
	if h.pos == len(h.items) {
		h.draft = current
	}
	h.pos--
	return h.items[h.pos], true
}

// next returns the later item, or the draft after the newest; ok is false
// when not browsing.
func (h *inputHistory) next() (string, bool) {
	if h.pos >= len(h.items) {
		return "", false
	}
	h.pos++
	if h.pos == len(h.items) {
		return h.draft, true
	}
	return h.items[h.pos], true
}

// recallInput handles ↑/↓ for the history. It acts only when the cursor is
// on the input's first (↑) or last (↓) line, so moving between the lines of
// a multi-line message still works.
func (m *Model) recallInput(up bool) bool {
	var s string
	var ok bool
	if up {
		if m.ta.Line() != 0 {
			return false
		}
		s, ok = m.inputs.prev(m.ta.Value())
	} else {
		if m.ta.Line() != m.ta.LineCount()-1 {
			return false
		}
		s, ok = m.inputs.next()
	}
	if !ok {
		return false
	}
	m.ta.SetValue(s)
	m.ta.CursorEnd()
	// A recalled command does not open the "/" menu, so ↑/↓ keep browsing.
	m.slashInput, m.slashDismissed, m.slashSel = s, s, 0
	return true
}
