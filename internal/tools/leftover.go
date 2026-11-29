package tools

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Small models often "rename" by editing only the definition and then say
// the rename is done. When an edit removes a name (an identifier in old that
// is not in new) and that name still appears in the file afterwards, the
// result says so, so the model can finish the job in the same turn.

var identRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]{2,}`)

// leftoverNote returns a note about names the edits removed that are still
// in after, or "". pairs holds old, new, old, new … in order.
func leftoverNote(after, rel string, pairs ...string) string {
	removed := map[string]bool{}
	for i := 0; i+1 < len(pairs); i += 2 {
		inNew := map[string]bool{}
		for _, id := range identRe.FindAllString(pairs[i+1], -1) {
			inNew[id] = true
		}
		for _, id := range identRe.FindAllString(pairs[i], -1) {
			if !inNew[id] && !commonWord[strings.ToLower(id)] {
				removed[id] = true
			}
		}
	}
	var notes []string
	for id := range removed {
		n := len(regexp.MustCompile(`\b`+regexp.QuoteMeta(id)+`\b`).FindAllStringIndex(after, -1))
		if n > 0 {
			notes = append(notes, fmt.Sprintf("%s still appears %s", id, plural(n, "time")))
		}
	}
	if len(notes) == 0 {
		return ""
	}
	sort.Strings(notes)
	if len(notes) > 3 {
		notes = append(notes[:3], "…")
	}
	return fmt.Sprintf("\nNote: %s in %s. If you are renaming, change those too (all=true replaces every match).",
		strings.Join(notes, ", "), rel)
}

// commonWord skips keywords and very common names, which an edit removes
// from one line while they stay in the file for good reasons.
var commonWord = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`func return if else for range var const type struct interface package import
		nil true false err error string int bool byte int64 float64 any map chan go defer select case switch default break continue
		def class self none and not import from pass elif try except with lambda yield async await print
		function let new this null undefined export public private protected static void final throw throws
		the and for with ctx len cap make append fmt println printf sprintf`) {
		commonWord[w] = true
	}
}
