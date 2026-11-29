package permission

import (
	"path/filepath"
	"strings"
)

// Read-only shell commands (listing, reading, searching, git status …) do not
// change anything, so they run without asking. The check is conservative:
// every part of a pipeline or command list must be a known read-only
// command, nothing may be written with > or >>, and anything the parser does
// not understand (subexpressions, script blocks, call operators) asks.

// readOnlyCommands are commands that only read. Keys are lower case,
// without a path or .exe.
var readOnlyCommands = map[string]bool{
	// PowerShell cmdlets and their common aliases.
	"get-childitem": true, "gci": true, "ls": true, "dir": true,
	"get-content": true, "gc": true, "cat": true, "type": true,
	"get-item": true, "gi": true, "get-itemproperty": true, "gp": true,
	"test-path": true, "resolve-path": true, "get-location": true, "gl": true, "pwd": true,
	"select-string": true, "sls": true, "measure-object": true, "measure": true,
	"sort-object": true, "select-object": true, "select": true, "where-object": true, "where": true, "?": true,
	"format-table": true, "ft": true, "format-list": true, "fl": true, "format-wide": true, "fw": true,
	"out-string": true, "group-object": true, "group": true, "compare-object": true, "diff": true,
	"get-date": true, "get-command": true, "gcm": true, "get-help": true, "help": true,
	"get-process": true, "ps": true, "get-filehash": true, "get-acl": true,
	"get-psdrive": true, "get-host": true, "get-culture": true, "get-uptime": true,
	"write-output": true, "echo": true, "write-host": true, "convertto-json": true, "convertfrom-json": true,
	"split-path": true, "join-path": true,
	// Windows and Unix programs.
	"findstr": true, "where.exe": true, "which": true, "whoami": true, "hostname": true,
	"tree": true, "head": true, "tail": true, "wc": true, "grep": true, "rg": true, "file": true,
	"du": true, "df": true, "stat": true, "uname": true, "date": true, "env": true, "printenv": true,
	"systeminfo": true, "ver": true, "nvidia-smi": true,
}

// gitReadOnly are git subcommands that only read.
var gitReadOnly = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "rev-parse": true, "ls-files": true,
	"ls-tree": true, "blame": true, "describe": true, "shortlog": true, "cat-file": true, "grep": true,
	"whatchanged": true, "show-ref": true, "merge-base": true, "count-objects": true, "version": true,
}

// readsOnlyInside reports whether every path-like word of a read-only
// command stays inside the working directory. Reading elsewhere (home
// folder, SSH keys, other projects) still asks: on the cloud side the output
// leaves the machine.
func readsOnlyInside(line string, inside func(string) (bool, bool)) bool {
	parts, ok := splitCommandLine(line)
	if !ok {
		return false
	}
	for _, words := range parts {
		for _, w := range words[min(1, len(words)):] {
			low := strings.ToLower(w)
			if strings.HasPrefix(w, "~") || strings.Contains(w, "..") || strings.Contains(low, "$env:") ||
				strings.Contains(w, "%") || strings.HasPrefix(w, "$home") || strings.HasPrefix(low, "env:") {
				return false
			}
			if strings.ContainsAny(w, `/\`) || (len(w) >= 2 && w[1] == ':') {
				if in, isPath := inside(w); isPath && !in {
					return false
				}
			}
		}
	}
	return true
}

// IsReadOnlyCommand reports whether a shell command line only reads.
func IsReadOnlyCommand(line string) bool {
	parts, ok := splitCommandLine(line)
	if !ok {
		return false
	}
	commands := 0
	for _, words := range parts {
		if len(words) == 0 {
			continue
		}
		if !readOnlyPart(words) {
			return false
		}
		commands++
	}
	return commands > 0
}

func readOnlyPart(words []string) bool {
	name := strings.ToLower(filepath.Base(words[0]))
	name = strings.TrimSuffix(name, ".exe")
	if name == "where" && len(words) > 1 && !strings.HasPrefix(words[1], "{") {
		name = "where.exe" // where.exe lookup, not the Where-Object alias
	}
	args := words[1:]
	switch name {
	case "git":
		return gitPartReadOnly(args)
	case "go":
		return len(args) > 0 && (args[0] == "version" || args[0] == "env" && len(args) == 1 || args[0] == "list" || args[0] == "doc")
	case "find":
		// Windows find.exe only searches; Unix find can delete or run commands.
		for _, a := range args {
			switch strings.ToLower(a) {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprintf", "-fls":
				return false
			}
		}
		return true
	case "sort":
		for _, a := range args { // sort -o writes a file
			if a == "-o" || strings.HasPrefix(a, "--output") {
				return false
			}
		}
		return true
	case "get-childitem", "gci", "ls", "dir", "get-content", "gc", "cat", "type", "select-string", "sls":
		return true
	}
	if len(args) == 1 && args[0] == "--version" {
		return true // "python --version", "node --version"
	}
	if !readOnlyCommands[name] {
		return false
	}
	// Script blocks ({ … }) on Where-Object / Select-Object could call
	// anything. A block is split into several words, so check all of them
	// together: only simple filters such as { $_.Length -gt 1000 } pass.
	if joined := strings.Join(args, " "); strings.Contains(joined, "{") && !scriptBlockReadOnly(joined) {
		return false
	}
	return true
}

// scriptBlockReadOnly allows simple filters such as { $_.Length -gt 1000 }.
func scriptBlockReadOnly(a string) bool {
	low := strings.ToLower(a)
	for _, bad := range []string{"(", "&", "invoke", "remove", "rm ", "del ", "set-", "new-", "start", "stop",
		"out-file", "add-content", "copy", "move", "rename", "clear-", ">", "iex", "=", "[", "|"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	return true
}

func gitPartReadOnly(args []string) bool {
	// Skip global options such as -C path or --no-pager.
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if args[0] == "-C" || args[0] == "-c" {
			if args[0] == "-c" || len(args) < 2 {
				return false // -c sets config for the command: be careful
			}
			args = args[2:]
			continue
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return false
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "branch", "tag":
		for _, a := range rest {
			if !strings.HasPrefix(a, "-") {
				return false // a name creates a branch/tag
			}
			switch a {
			case "-a", "-r", "-v", "-vv", "--all", "--remotes", "--list", "-l", "--show-current", "--merged", "--no-merged", "--contains":
			default:
				return false
			}
		}
		return true
	case "remote":
		return len(rest) == 0 || (len(rest) == 1 && rest[0] == "-v") || (len(rest) >= 1 && rest[0] == "show")
	case "stash":
		return len(rest) >= 1 && (rest[0] == "list" || rest[0] == "show")
	case "config":
		for _, a := range rest {
			if a == "--get" || a == "--list" || a == "-l" || a == "--get-all" {
				return true
			}
		}
		return false
	case "reflog":
		return len(rest) == 0 || rest[0] == "show"
	}
	return gitReadOnly[sub]
}

// splitCommandLine splits a PowerShell/sh command line into the words of
// each command, on ; | && || and new lines, honoring quotes. ok is false for
// anything that writes or that the parser cannot see through: > and >>
// (except to $null or /dev/null), $( … ), backticks, & call operators,
// and here-strings.
func splitCommandLine(line string) (parts [][]string, ok bool) {
	var words []string
	var cur strings.Builder
	inWord := false
	quote := rune(0)
	flushWord := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	flushPart := func() {
		flushWord()
		parts = append(parts, words)
		words = nil
	}
	r := []rune(line)
	for i := 0; i < len(r); i++ {
		c := r[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			} else {
				if quote == '"' && (c == '$' && i+1 < len(r) && r[i+1] == '(' || c == '`') {
					return nil, false // subexpression or escape inside a string
				}
				cur.WriteRune(c)
			}
			continue
		}
		switch {
		case c == '"' || c == '\'':
			quote, inWord = c, true
		case c == '@' && i+1 < len(r) && (r[i+1] == '"' || r[i+1] == '\''):
			return nil, false // here-string
		case c == '`' || (c == '$' && i+1 < len(r) && r[i+1] == '('):
			return nil, false
		case c == '&':
			if i+1 < len(r) && r[i+1] == '&' {
				flushPart()
				i++
			} else if i > 0 && r[i-1] == '>' {
				cur.WriteRune(c) // 2>&1
			} else {
				return nil, false // call operator or background job
			}
		case c == '|':
			if i+1 < len(r) && r[i+1] == '|' {
				i++
			}
			flushPart()
		case c == ';' || c == '\n' || c == '\r':
			flushPart()
		case c == '>':
			// Allow discarding output: >$null, 2>$null, 2>&1, >/dev/null.
			rest := strings.TrimLeft(string(r[i+1:]), " ")
			restLow := strings.ToLower(rest)
			switch {
			case strings.HasPrefix(restLow, "&1"), strings.HasPrefix(restLow, "&2"):
				cur.WriteRune(c)
			case strings.HasPrefix(restLow, "$null"), strings.HasPrefix(restLow, "/dev/null"):
				// skip the redirection target
				flushWord()
				skip := len(r[i+1:]) - len([]rune(rest))
				target := 5
				if strings.HasPrefix(restLow, "/dev/null") {
					target = 9
				}
				i += skip + target
			default:
				return nil, false // writes a file
			}
		case c == ' ' || c == '\t':
			flushWord()
		default:
			cur.WriteRune(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	flushPart()
	// Drop stray redirection words like "2" left from "2>$null".
	for pi, p := range parts {
		var clean []string
		for _, w := range p {
			if w == "2" || w == "1" || w == "2>&1" || w == ">&1" {
				continue
			}
			clean = append(clean, w)
		}
		parts[pi] = clean
	}
	return parts, true
}
