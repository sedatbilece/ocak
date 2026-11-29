package tools

import (
	"regexp"
	"strings"
)

// Small models rarely copy old text exactly: they add or drop blank lines,
// change indentation (tab vs spaces) or keep the line numbers from read
// output. When the exact text is not found, edit tries these looser matches,
// in order, and applies the change only if exactly one region of the file
// matches. Ambiguous matches are still an error.

// lineNumberRe matches the "12\t" prefix read adds to each line.
var lineNumberRe = regexp.MustCompile(`^\s*\d+\t`)

// stripLineNumbers removes read's line number prefixes if every non-empty
// line has one.
func stripLineNumbers(s string) (string, bool) {
	lines := strings.Split(s, "\n")
	any := false
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if !lineNumberRe.MatchString(l) {
			return s, false
		}
		any = true
	}
	if !any {
		return s, false
	}
	for i, l := range lines {
		lines[i] = lineNumberRe.ReplaceAllString(l, "")
	}
	return strings.Join(lines, "\n"), true
}

// fuzzyMatch finds old in text ignoring indentation, trailing whitespace and
// blank lines. It returns the byte range of the matched lines (whole lines),
// an indentation map from old's lines to the matched file lines, and how
// many regions matched.
func fuzzyMatch(text, old string) (start, end int, indents map[string]string, matches int) {
	norm := func(l string) string { return strings.TrimSpace(l) }

	var want, wantIndent []string
	for _, l := range strings.Split(old, "\n") {
		if n := norm(l); n != "" {
			want = append(want, n)
			wantIndent = append(wantIndent, leadingSpace(l))
		}
	}
	if len(want) == 0 {
		return 0, 0, nil, 0
	}

	// Non-empty file lines with their byte offsets.
	type line struct {
		text       string
		start, end int // end excludes the newline
	}
	var lines []line
	off := 0
	for _, l := range strings.SplitAfter(text, "\n") {
		body := strings.TrimSuffix(l, "\n")
		if norm(body) != "" {
			lines = append(lines, line{body, off, off + len(body)})
		}
		off += len(l)
	}

	for i := 0; i+len(want) <= len(lines); i++ {
		ok := true
		for j, w := range want {
			if norm(lines[i+j].text) != w {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		matches++
		if matches == 1 {
			first, last := lines[i], lines[i+len(want)-1]
			start, end = first.start, last.end
			indents = map[string]string{}
			for j := range want {
				if _, seen := indents[wantIndent[j]]; !seen {
					indents[wantIndent[j]] = leadingSpace(lines[i+j].text)
				}
			}
		}
	}
	return start, end, indents, matches
}

func leadingSpace(l string) string { return l[:len(l)-len(strings.TrimLeft(l, " \t"))] }

// reindent converts repl's indentation from the model's style to the file's.
// Indents that appeared in old map to the file's indent on the matching line;
// other indents are converted by the space-per-tab ratio seen in that map
// (for new, deeper lines).
func reindent(repl string, indents map[string]string) string {
	unit := 0 // spaces the model used per file tab
	for m, f := range indents {
		if m != "" && strings.Trim(m, " ") == "" && f != "" && strings.Trim(f, "\t") == "" && len(m)%len(f) == 0 {
			unit = len(m) / len(f)
			break
		}
	}
	lines := strings.Split(repl, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ind := leadingSpace(l)
		if f, ok := indents[ind]; ok {
			lines[i] = f + l[len(ind):]
		} else if unit > 0 && strings.Trim(ind, " ") == "" {
			lines[i] = strings.Repeat("\t", len(ind)/unit) + strings.Repeat(" ", len(ind)%unit) + l[len(ind):]
		}
	}
	return strings.Join(lines, "\n")
}
