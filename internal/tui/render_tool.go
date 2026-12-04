package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Tool blocks, live output and thinking (docs/ARAYUZ-EKSIKLER.md #5–#10).
// Collapsed, a tool shows its line and summary, a bash command its last few
// output lines and a file tool up to chatDiffLines of its diff. Ctrl+O shows
// every tool's full output, diff and the model's thinking.

const (
	// bashTailLines is how much of a finished command's output is shown collapsed.
	bashTailLines = 4
	// liveTailLines is how much of a running command's output is shown.
	liveTailLines = 5
	// errorLines limits a failed call's message when collapsed.
	errorLines = 6
	// liveKeep caps the live output kept per tool (only the tail is shown).
	liveKeep = 16 << 10
)

func (m Model) expandWord() string {
	if m.expanded {
		return "collapse"
	}
	return "expand"
}

// linesBelow is how many conversation lines are below the view (0 at the bottom).
func (m Model) linesBelow() int {
	n := m.vp.TotalLineCount() - m.vp.YOffset - m.vp.Height
	if n < 0 {
		return 0
	}
	return n
}

// Transcript is the conversation as shown, for printing after the TUI exits
// so it stays in the terminal's scrollback (#2).
func (m Model) Transcript() string {
	m.streaming = false
	return strings.TrimRight(m.renderEntries(), "\n")
}

// cleanOutput normalises tool output for display.
func cleanOutput(s string) string {
	s = strings.ToValidUTF8(s, "?")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\t", "    ")
}

// toolBody is the part of a tool's output worth showing: bash loses its
// "exit code N" header and "(no output)", errors their "Error: " prefix.
func toolBody(e entry) string {
	out := cleanOutput(e.output)
	if e.tool == "bash" {
		if strings.HasPrefix(out, "exit code ") {
			if i := strings.IndexByte(out, '\n'); i >= 0 {
				out = out[i+1:]
			} else {
				out = ""
			}
		}
		if strings.TrimSpace(out) == "(no output)" {
			out = ""
		}
	}
	out = strings.TrimPrefix(out, "Error: ")
	// Blank lines around the output (PowerShell ends errors with them).
	return strings.TrimRight(strings.TrimLeft(out, "\n"), " \t\n")
}

func splitNonEmpty(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// renderTool draws a tool entry: its line, then output and diff by state.
func (m Model) renderTool(e entry, w int) string {
	style := styleTool
	if e.kind == entryToolError {
		style = styleToolError
	}
	if e.superseded && !m.expanded {
		return style.Width(w).Render(firstLineOf(e.text))
	}
	var b strings.Builder
	b.WriteString(style.Width(w).Render(e.text))

	running := e.output == "" && e.live != ""
	switch {
	case running:
		live := strings.TrimRight(strings.TrimLeft(cleanOutput(e.live), "\n"), " \t\n")
		b.WriteString("\n" + outputBlock(tailLines(splitNonEmpty(live), liveTailLines, ""), w))
	case e.output != "":
		lines := splitNonEmpty(toolBody(e))
		// A failed call's message is already its summary (showToolResult),
		// up to errorLines lines.
		errShown := e.kind == entryToolError && e.tool != "bash"
		switch {
		case m.expanded && (!errShown || len(lines) > errorLines):
			b.WriteString(optionalBlock(lines, w))
		case m.expanded:
		case e.tool == "bash":
			b.WriteString(optionalBlock(tailLines(lines, bashTailLines, " (ctrl+o to expand)"), w))
		}
	}
	if e.diff != "" {
		max := chatDiffLines
		if m.expanded {
			max = 1 << 30
		}
		b.WriteString("\n" + renderDiff(e.diff, w, max))
	}
	return b.String()
}

func optionalBlock(lines []string, w int) string {
	if len(lines) == 0 {
		return ""
	}
	return "\n" + outputBlock(lines, w)
}

// tailLines keeps the last n lines, with a note on what was left out.
func tailLines(lines []string, n int, hint string) []string {
	if len(lines) <= n {
		return lines
	}
	more := len(lines) - n
	return append([]string{fmt.Sprintf("… +%d lines%s", more, hint)}, lines[len(lines)-n:]...)
}

// headLines keeps the first n lines, with a note on what was left out.
func headLines(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	more := len(lines) - n
	return append(lines[:n:n], fmt.Sprintf("… +%d lines (ctrl+o to expand)", more))
}

// outputBlock indents output under a tool line; long lines wrap.
func outputBlock(lines []string, w int) string {
	return lipgloss.NewStyle().PaddingLeft(4).Width(w).Foreground(colMuted).Render(strings.Join(lines, "\n"))
}

// renderThinking is one line, or the whole reasoning when expanded.
func (m Model) renderThinking(e entry, w int) string {
	text := strings.TrimSpace(cleanOutput(e.text))
	if !m.expanded {
		n := len(strings.Fields(text))
		return styleNote.Width(w).Render(fmt.Sprintf("∴ thinking · %d words (ctrl+o to show)", n))
	}
	return styleNote.Width(w).Render("∴ thinking\n" + text)
}

// appendLive adds a running tool's new output, keeping only the tail.
func (m *Model) appendLive(text string) {
	n := len(m.entries)
	if n == 0 || m.entries[n-1].kind != entryTool || !m.toolRunning {
		return
	}
	e := &m.entries[n-1]
	e.live += text
	if len(e.live) > liveKeep {
		e.live = e.live[len(e.live)-liveKeep:]
	}
}

// appendThinking adds streamed reasoning, starting a new block after other entries.
func (m *Model) appendThinking(s string) {
	if n := len(m.entries); n > 0 && m.entries[n-1].kind == entryThinking {
		m.entries[n-1].text += s
		return
	}
	m.entries = append(m.entries, entry{kind: entryThinking, text: s})
}
