package tools

import "strings"

// Windows PowerShell 5.1 has no && and ||: "a && b" is a parse error. Small
// models write it anyway, whatever the prompt says (PROMPT-ANALIZ.md 6:
// 0 of 8 runs avoided it), then retry with ';', which runs b even when a
// failed. So bash rewrites each statement's chain before running it:
//
//	a && b && c  →  a; if ($?) { b; if ($?) { c } }
//	a || b       →  a; if (-not $?) { b }
//
// Statements are split at top-level ';' and newlines first, so "a && b; c"
// still runs c either way, as in sh. Only operators outside quotes, (), {}
// and [] count. A statement that mixes && and || is left alone: nesting
// would change its meaning.

// psChain rewrites the && and || chains of a command line for Windows
// PowerShell 5.1. A command without them comes back unchanged.
func psChain(command string) string {
	if !strings.Contains(command, "&&") && !strings.Contains(command, "||") {
		return command
	}
	var b strings.Builder
	start := 0
	scanTop(command, func(i int, r rune) {
		if r == ';' || r == '\n' {
			b.WriteString(chainStatement(command[start:i]))
			b.WriteRune(r)
			start = i + 1
		}
	})
	b.WriteString(chainStatement(command[start:]))
	return b.String()
}

// chainStatement rewrites one statement's chain, keeping its surrounding
// whitespace.
func chainStatement(stmt string) string {
	var parts []string
	op, start, mixed := "", 0, false
	scanTop(stmt, func(i int, r rune) {
		if (r == '&' || r == '|') && i+1 < len(stmt) && rune(stmt[i+1]) == r && (i == 0 || rune(stmt[i-1]) != r) {
			o := string([]rune{r, r})
			if op != "" && op != o {
				mixed = true
			}
			op = o
			parts = append(parts, stmt[start:i])
			start = i + 2
		}
	})
	if op == "" || mixed {
		return stmt
	}
	parts = append(parts, stmt[start:])
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			return stmt
		}
	}
	cond := "$?"
	if op == "||" {
		cond = "-not $?"
	}
	out := strings.TrimSpace(parts[len(parts)-1])
	for i := len(parts) - 2; i >= 0; i-- {
		out = strings.TrimSpace(parts[i]) + "; if (" + cond + ") { " + out + " }"
	}
	lead := stmt[:len(stmt)-len(strings.TrimLeft(stmt, " \t\r"))]
	trail := stmt[len(strings.TrimRight(stmt, " \t\r")):]
	return lead + out + trail
}

// scanTop calls fn for each byte of s that is outside quotes, (), {} and [],
// skipping characters escaped with PowerShell's backtick.
func scanTop(s string, fn func(i int, r rune)) {
	var quote byte
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '`' && quote == '"' {
				i++
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '`':
			i++
		case c == '(' || c == '{' || c == '[':
			depth++
		case c == ')' || c == '}' || c == ']':
			depth--
		case depth == 0:
			fn(i, rune(c))
		}
	}
}
