package permission

import (
	"path/filepath"
	"strings"

	"github.com/sedatbilece/ocak/internal/tools"
)

// "Always" for a bash command used to allow every later command. Now it
// allows the same program: "always" for `go test ./...` lets later
// `go test …` runs through, not `go run`, Remove-Item or a pipeline that
// ends in a write. A grant also stops covering a command once it names a
// path outside the working directory.

// subcommandTools are keyed by program and subcommand ("git status" is not
// "git push"); "npm run build" also keeps the script name.
var subcommandTools = map[string]bool{
	"git": true, "go": true, "npm": true, "pnpm": true, "yarn": true, "npx": true, "bun": true, "deno": true,
	"dotnet": true, "cargo": true, "docker": true, "kubectl": true, "pip": true, "pip3": true, "uv": true,
	"python": true, "python3": true, "py": true, "node": true, "make": true, "gh": true,
	"winget": true, "choco": true, "scoop": true, "mvn": true, "gradle": true,
}

// exactOnly are programs "always" never extends beyond the exact command
// line: they delete, create links, run other shells or code given inline,
// change permissions, or send data out.
var exactOnly = map[string]bool{
	"remove-item": true, "rm": true, "ri": true, "del": true, "erase": true, "rd": true, "rmdir": true,
	"rimraf": true, "format": true, "format-volume": true, "clear-disk": true, "clear-content": true, "clc": true,
	"new-item": true, "ni": true, "mklink": true, "ln": true, "fsutil": true,
	"cmd": true, "powershell": true, "pwsh": true, "sh": true, "bash": true, "wsl": true,
	"invoke-expression": true, "iex": true, "invoke-command": true, "icm": true,
	"start-process": true, "saps": true, "start": true,
	"reg": true, "takeown": true, "icacls": true, "set-acl": true, "set-executionpolicy": true,
	"curl": true, "wget": true, "invoke-webrequest": true, "iwr": true, "invoke-restmethod": true, "irm": true,
	"scp": true, "ssh": true, "ftp": true,
}

// exactOnlySub are subcommands that discard work or rewrite history.
var exactOnlySub = map[string]bool{"git clean": true, "git reset": true, "git rm": true, "git checkout": true, "git restore": true}

// bashGrantKey is the "always" key for a command line. A single command,
// optionally piped into read-only filters, is keyed by its program (and
// subcommand); anything else only by the exact command line.
func bashGrantKey(cmd string) string {
	exact := "bash=" + strings.Join(strings.Fields(cmd), " ")
	parts, ok := splitCommandLine(cmd)
	if !ok || len(parts) == 0 || len(parts[0]) == 0 {
		return exact
	}
	for _, p := range parts[1:] {
		if len(p) == 0 || !readOnlyPart(p) {
			return exact // a second command that is not a read-only filter
		}
	}
	words := parts[0]
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(words[0])), ".exe")
	args := words[1:]
	if exactOnly[name] {
		return exact
	}
	key := name
	if subcommandTools[name] && len(args) > 0 {
		if strings.HasPrefix(args[0], "-") {
			return exact // python -c, node -e, git -C dir …
		}
		sub := strings.ToLower(args[0])
		key += " " + sub
		if exactOnlySub[key] {
			return exact
		}
		if (sub == "run" || sub == "exec") && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			key += " " + strings.ToLower(args[1])
		}
	}
	return "bash:" + key
}

// bashKey is bashGrantKey for a command inside the working directory, and
// the exact line for one that names paths outside.
func bashKey(cmd string, inside bool) string {
	if !inside {
		return "bash=" + strings.Join(strings.Fields(cmd), " ")
	}
	return bashGrantKey(cmd)
}

// pathsInside reports whether every path-like word of a command line stays
// inside the working directory, through links too (Env.Inside). Words whose
// location cannot be known (~, $env:, %VAR%, $HOME) count as outside.
func pathsInside(line string, env *tools.Env) bool {
	for _, w := range shellWords(line) {
		low := strings.ToLower(w)
		if strings.HasPrefix(w, "~") || strings.Contains(low, "$env:") || strings.Contains(low, "$home") ||
			strings.Contains(w, "%") || strings.HasPrefix(low, "env:") {
			return false
		}
		if i := strings.LastIndexByte(w, '='); i >= 0 {
			w = w[i+1:] // --output=path
		}
		// Go package patterns: ./... names the tree, not a ".." step.
		w = strings.TrimSuffix(strings.TrimSuffix(w, "/..."), `\...`)
		if w == "..." {
			continue
		}
		if strings.ContainsAny(w, `/\`) || w == ".." || (len(w) >= 2 && w[1] == ':') {
			if !env.Inside(env.Resolve(w)) {
				return false
			}
		}
	}
	return true
}

// shellWords splits a command line into words on spaces and shell
// operators, honoring quotes. Unlike splitCommandLine it accepts anything:
// it only looks for paths.
func shellWords(line string) []string {
	var words []string
	var cur strings.Builder
	quote := rune(0)
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, c := range line {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '"' || c == '\'':
			quote = c
		case strings.ContainsRune(" \t\r\n;|&<>(){},", c):
			flush()
		default:
			cur.WriteRune(c)
		}
	}
	flush()
	return words
}
