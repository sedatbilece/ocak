package tools

import (
	"fmt"
	"strings"
)

const (
	diffContext  = 2
	diffMaxLines = 40
	// resultDiffMaxLines limits Result.Diff, which the UI shows in full on
	// request (Ctrl+O); the permission preview keeps diffMaxLines.
	resultDiffMaxLines = 400
)

// changedRegion trims the common leading and trailing lines of a and b and
// returns the index where they differ and the differing middles.
func changedRegion(a, b []string) (start int, oldMid, newMid []string) {
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	ea, eb := len(a), len(b)
	for ea > start && eb > start && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	return start, a[start:ea], b[start:eb]
}

// lineDelta returns how many lines were added and removed in the changed region.
func lineDelta(before, after string) (added, removed int) {
	_, o, n := changedRegion(splitLines(before), splitLines(after))
	return len(n), len(o)
}

// diffPreview renders a compact diff of the changed region with a little
// context, for the permission dialog. It is not a full LCS diff: one edit
// changes one region, which is what edit and most writes do.
func diffPreview(before, after string) string { return diffLimited(before, after, diffMaxLines) }

// diffLimited is diffPreview with its own line limit.
func diffLimited(before, after string, maxLines int) string {
	a, b := splitLines(before), splitLines(after)
	start, oldMid, newMid := changedRegion(a, b)
	if len(oldMid) == 0 && len(newMid) == 0 {
		return "(no changes)"
	}
	var lines []string
	from := start - diffContext
	if from < 0 {
		from = 0
	}
	for i := from; i < start; i++ {
		lines = append(lines, "  "+a[i])
	}
	for _, l := range oldMid {
		lines = append(lines, "- "+l)
	}
	for _, l := range newMid {
		lines = append(lines, "+ "+l)
	}
	tail := start + len(oldMid)
	for i := tail; i < len(a) && i < tail+diffContext; i++ {
		lines = append(lines, "  "+a[i])
	}
	header := fmt.Sprintf("@@ line %d @@", start+1)
	if len(lines) > maxLines {
		more := len(lines) - maxLines
		lines = append(lines[:maxLines], fmt.Sprintf("… %d more lines", more))
	}
	return header + "\n" + strings.Join(lines, "\n")
}
