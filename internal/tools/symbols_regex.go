package tools

import (
	"regexp"
	"strings"
)

// Line-based definition patterns for languages without a parser here. Each
// pattern has a "name" group. They match the first line of a definition, so
// signatures split over several lines show only their first line.

var symbolPatterns = map[string][]*regexp.Regexp{
	"js": compileAll(
		`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*(?P<name>[\w$]+)`,
		`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+(?P<name>[\w$]+)`,
		`^\s*(?:export\s+)?(?:declare\s+)?(?:interface|type|enum|namespace)\s+(?P<name>[\w$]+)`,
		`^\s*(?:export\s+)?(?:const|let|var)\s+(?P<name>[\w$]+)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*(?::[^=]+)?=>|[\w$]+\s*=>)`,
		// Class methods: indented name(...) { with optional modifiers.
		`^\s+(?:(?:public|private|protected|static|readonly|abstract|override|async|get|set)\s+)*(?P<name>[\w$]+)\s*(?:<[^>]*>)?\s*\([^)]*\)\s*(?::\s*[^{;=]+)?\{\s*$`,
	),
	"py": compileAll(
		`^\s*(?:async\s+)?def\s+(?P<name>\w+)`,
		`^\s*class\s+(?P<name>\w+)`,
	),
	"cs": compileAll(cTypes, cMethods, cCtors),
	"java": compileAll(cTypes, cMethods, cCtors,
		// Java methods often have no modifier (package-private).
		`^\s+(?:<[^>]+>\s+)?[\w<>\[\],.?]+\s+(?P<name>\w+)\s*\([^;]*\)\s*(?:throws\s+[\w., ]+)?\{\s*$`,
	),
	"rs": compileAll(
		`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:async\s+)?(?:unsafe\s+)?(?:extern\s+"[^"]*"\s+)?fn\s+(?P<name>\w+)`,
		`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|type|mod|union)\s+(?P<name>\w+)`,
		`^\s*macro_rules!\s*(?P<name>\w+)`,
		`^\s*(?:unsafe\s+)?impl\b(?:<[^>]*>)?\s+(?P<name>[\w:]+(?:<[^>]*>)?(?:\s+for\s+[\w:]+)?)`,
	),
}

const (
	cMods    = `(?:public|private|protected|internal|static|virtual|override|abstract|async|final|synchronized|extern|unsafe|new|sealed|native|default|partial|readonly)`
	cTypes   = `^\s*(?:\[[^\]]*\]\s*)*(?:` + cMods + `\s+)*(?:class|interface|enum|struct|record(?:\s+struct|\s+class)?|@interface)\s+(?P<name>\w+)`
	cMethods = `^\s*(?:\[[^\]]*\]\s*)*(?:` + cMods + `\s+)+(?:<[^>]+>\s+)?[\w<>\[\],.?]+\s+(?P<name>\w+)\s*(?:<[^>]*>)?\s*\(`
	cCtors   = `^\s*(?:public|private|protected|internal)\s+(?P<name>[A-Z]\w*)\s*\(`
)

// notNames are words the method patterns can catch that are statements.
var notNames = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true, "return": true,
	"function": true, "else": true, "do": true, "with": true, "new": true, "throw": true,
	"foreach": true, "using": true, "lock": true, "fixed": true, "synchronized": true,
	"try": true, "await": true, "yield": true, "typeof": true, "sizeof": true, "nameof": true,
}

func compileAll(pats ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(pats))
	for i, p := range pats {
		out[i] = regexp.MustCompile(p)
	}
	return out
}

// regexSymbols scans text line by line. Indentation is kept (tabs as two
// spaces, four spaces as two) so methods show under their class.
func regexSymbols(lang, text string) []Symbol {
	pats := symbolPatterns[lang]
	var out []Symbol
	inBlock := false // inside /* ... */
	for i, line := range splitLines(text) {
		trim := strings.TrimSpace(line)
		if lang != "py" {
			if inBlock {
				if strings.Contains(trim, "*/") {
					inBlock = false
				}
				continue
			}
			if strings.HasPrefix(trim, "/*") && !strings.Contains(trim, "*/") {
				inBlock = true
				continue
			}
		}
		if trim == "" || strings.HasPrefix(trim, "//") || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "*") {
			continue
		}
		for _, re := range pats {
			m := re.FindStringSubmatchIndex(line)
			if m == nil {
				continue
			}
			gi := re.SubexpIndex("name")
			name := line[m[2*gi]:m[2*gi+1]]
			if notNames[name] {
				continue
			}
			ind := leadingSpace(line)
			ind = strings.ReplaceAll(strings.ReplaceAll(ind, "\t", "  "), "    ", "  ")
			// Drop a body on the same line: everything from the first {
			// after the name ("function f() {}", "interface I { id: string }").
			sig := line
			if lang != "py" {
				if i := strings.IndexByte(line[m[2*gi+1]:], '{'); i >= 0 {
					sig = line[:m[2*gi+1]+i]
				}
			}
			sig = strings.TrimSpace(sig)
			out = append(out, Symbol{Line: i + 1, Name: name, Text: ind + oneLine(sig)})
			break
		}
	}
	return out
}
