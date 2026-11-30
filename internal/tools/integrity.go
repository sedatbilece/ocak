package tools

import (
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// After a foreground bash command, the files the session works on are
// checked for changes the command did not mean to make (PLAN.md 7.1).
// Windows PowerShell 5.1's Set-Content and Out-File write CRLF line endings
// and, with the bash prefix's utf8 default (which keeps them from writing
// UTF-16), a UTF-8 byte order mark. So even a correct content change
// rewrites the whole file's format. ocak puts the old encoding and line
// endings back and reports how many lines each changed file has now, so a
// command that cut a file short is noticed in the same turn.

const (
	snapMaxFiles = 64
	snapMaxBytes = 1 << 20
	snapReport   = 5
)

type eolStyle int

const (
	eolNone eolStyle = iota
	eolLF
	eolCRLF
	eolMixed
)

func eolOf(s string) eolStyle {
	lf, crlf := strings.Count(s, "\n"), strings.Count(s, "\r\n")
	switch {
	case lf == 0:
		return eolNone
	case crlf == 0:
		return eolLF
	case crlf == lf:
		return eolCRLF
	}
	return eolMixed
}

// fileSnap is a file's state before a command. missing marks a file the
// command names that did not exist yet (it may create it).
type fileSnap struct {
	missing bool
	path    string
	size    int64
	mod     time.Time
	sum     [32]byte
	enc     textEncoding
	eol     eolStyle
	lines   int
}

func snapFile(p string) (fileSnap, bool) {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > snapMaxBytes {
		return fileSnap{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return fileSnap{}, false
	}
	text, enc := decodeText(b)
	if strings.ContainsRune(text, 0) {
		return fileSnap{}, false
	}
	return fileSnap{path: p, size: fi.Size(), mod: fi.ModTime(), sum: sha256.Sum256(b), enc: enc,
		eol: eolOf(text), lines: lineCount(text)}, true
}

func lineCount(text string) int {
	return len(splitLines(strings.ReplaceAll(text, "\r\n", "\n")))
}

var pathSep = regexp.MustCompile("[\\s\"'()|;,{}<>=&`]+")

// commandPaths returns the words of a command line that may be file paths.
func commandPaths(command string) []string {
	var out []string
	for _, w := range pathSep.Split(command, -1) {
		if w == "" || len(w) > 260 || strings.HasPrefix(w, "-") || strings.HasPrefix(w, "$") {
			continue
		}
		out = append(out, w)
	}
	return out
}

// snapshotFiles records the existing files a command names, the files read
// or written this session, and the files the command names that do not exist
// yet (words with a dot or a path separator inside the working directory).
func (e *Env) snapshotFiles(command string) []fileSnap {
	seen := map[string]bool{}
	var snap []fileSnap
	add := func(p string) {
		key := strings.ToLower(p)
		if seen[key] || len(snap) >= snapMaxFiles {
			return
		}
		seen[key] = true
		if s, ok := snapFile(p); ok {
			snap = append(snap, s)
		}
	}
	for _, w := range commandPaths(command) {
		p := e.Resolve(w)
		add(p)
		key := strings.ToLower(p)
		if _, err := os.Stat(p); os.IsNotExist(err) && !seen[key+"\x00new"] && len(snap) < snapMaxFiles &&
			strings.ContainsAny(w, `./\`) && e.Inside(p) {
			seen[key+"\x00new"] = true
			snap = append(snap, fileSnap{missing: true, path: p})
		}
	}
	read := e.readFiles()
	sort.Strings(read)
	for _, p := range read {
		add(p)
	}
	return snap
}

var (
	// A command that names another encoding or a BOM means to change it;
	// "-Encoding utf8" alone does not (PowerShell 5.1 adds a BOM to it).
	encIntent = regexp.MustCompile(`(?i)utf-?16|utf-?32|unicode|ascii|\boem\b|\bbom\b|latin|1252|windows-12`)
	eolIntent = regexp.MustCompile("(?i)crlf|\\\\r\\\\n|`r`n|unix2dos|dos2unix|line.?ending|\\beol\\b")
)

func encName(enc textEncoding) string {
	switch enc {
	case encUTF8BOM:
		return "UTF-8 with BOM"
	case encUTF16LE, encUTF16BE:
		return "UTF-16"
	}
	return "UTF-8 without BOM"
}

// checkChanges compares the files in snap with their state after command
// ran. Changed files get their old encoding and line endings back unless
// the command asks for that change. note is "" when nothing changed.
func (e *Env) checkChanges(snap []fileSnap, command string) (note, summary string) {
	var lines []string
	changed, lost := 0, ""
	for _, s := range snap {
		rel := e.Rel(s.path)
		if s.missing {
			if line := e.checkCreated(s.path, command); line != "" {
				changed++
				lines = append(lines, line)
			}
			continue
		}
		fi, err := os.Stat(s.path)
		if os.IsNotExist(err) {
			changed++
			lines = append(lines, fmt.Sprintf("- %s: deleted (it had %s)", rel, plural(s.lines, "line")))
			continue
		}
		if err != nil || (fi.Size() == s.size && fi.ModTime().Equal(s.mod)) {
			continue
		}
		b, err := os.ReadFile(s.path)
		if err != nil || sha256.Sum256(b) == s.sum {
			continue
		}
		text, enc := decodeText(b)
		if strings.ContainsRune(text, 0) {
			changed++
			lines = append(lines, fmt.Sprintf("- %s: no longer a text file", rel))
			continue
		}
		var fixes []string
		outEnc := enc
		if enc != s.enc && !encIntent.MatchString(command) {
			outEnc = s.enc
			fixes = append(fixes, encName(s.enc))
		}
		if now := eolOf(text); (s.eol == eolLF || s.eol == eolCRLF) && now != eolNone && now != s.eol &&
			!eolIntent.MatchString(command) {
			text = strings.ReplaceAll(text, "\r\n", "\n")
			name := "LF"
			if s.eol == eolCRLF {
				text, name = strings.ReplaceAll(text, "\n", "\r\n"), "CRLF"
			}
			fixes = append(fixes, name+" line endings")
		}
		if len(fixes) > 0 {
			fixed := encodeText(text, outEnc)
			if err := os.WriteFile(s.path, fixed, fi.Mode().Perm()); err != nil {
				fixes = nil
			} else if sha256.Sum256(fixed) == s.sum {
				continue // the command only rewrote the format
			}
		}
		changed++
		n := lineCount(text)
		line := fmt.Sprintf("- %s: %d → %s", rel, s.lines, plural(n, "line"))
		if len(fixes) > 0 {
			line += "; ocak restored its " + strings.Join(fixes, " and ")
		}
		if s.lines >= 10 && n*2 < s.lines {
			line += fmt.Sprintf(". Most of the file is gone: if that was not intended, restore it "+
				"(git checkout -- %s if it is tracked) instead of rewriting it from memory", rel)
			if lost == "" {
				lost = fmt.Sprintf("%s %d→%d lines", rel, s.lines, n)
			}
		}
		lines = append(lines, line)
	}
	if changed == 0 {
		return "", ""
	}
	if len(lines) > snapReport {
		lines = append(lines[:snapReport], fmt.Sprintf("- … %d more", len(lines)-snapReport))
	}
	summary = " · " + plural(changed, "file") + " changed"
	if lost != "" {
		summary = " · " + lost
	}
	return "\nFiles the command changed:\n" + strings.Join(lines, "\n"), summary
}

// checkCreated reports a file the command created. PowerShell 5.1 writes new
// files as UTF-8 with a byte order mark (the bash prefix's utf8 default);
// ocak removes it, as write creates files without one, unless the command
// asks for an encoding. It returns "" when the file was not created.
func (e *Env) checkCreated(p, command string) string {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > snapMaxBytes {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	text, enc := decodeText(b)
	if strings.ContainsRune(text, 0) {
		return ""
	}
	line := fmt.Sprintf("- %s: created (%s)", e.Rel(p), plural(lineCount(text), "line"))
	if enc == encUTF8BOM && !encIntent.MatchString(command) {
		if os.WriteFile(p, []byte(text), fi.Mode().Perm()) == nil {
			line += "; ocak removed the UTF-8 byte order mark PowerShell added"
		}
	}
	return line
}
