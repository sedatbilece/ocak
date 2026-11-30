package agent_test

import (
	"regexp"
	"strings"
	"testing"
)

// evalTask is one small editing task: files to create, the request, and a
// check on the files afterwards.
type evalTask struct {
	name   string
	files  map[string]string
	prompt string
	check  func(read func(string) string) bool
	// setup prepares the task directory beyond files (e.g. a git repository).
	setup func(t *testing.T, dir string)
	// verify replaces check when the outcome depends on more than the files
	// (the reply, the commands run, a build).
	verify func(r evalRun) bool
	// tools are enabled on top of the tool set under test (e.g. pdf, which is
	// not in the default lists).
	tools []string
}

var evalTasks = []evalTask{
	{
		name:   "fix-typo",
		files:  map[string]string{"greet.go": "package main\n\nfunc Greet() string {\n\treturn \"Helo, world\"\n}\n"},
		prompt: "greet.go has a typo in the greeting text. Fix it.",
		check:  func(r func(string) string) bool { return strings.Contains(r("greet.go"), `"Hello, world"`) },
	},
	{
		name:   "change-constant",
		files:  map[string]string{"config.go": "package app\n\nconst MaxUsers = 10\nconst MaxRooms = 5\n"},
		prompt: "Change MaxUsers to 50 in config.go.",
		check: func(r func(string) string) bool {
			s := r("config.go")
			return regexp.MustCompile(`MaxUsers\s*=\s*50`).MatchString(s) && strings.Contains(s, "MaxRooms = 5")
		},
	},
	{
		name:   "create-file",
		files:  map[string]string{"README.md": "# Demo\n"},
		prompt: "Create a file named notes.txt that contains exactly the text: remember the milk",
		check:  func(r func(string) string) bool { return strings.TrimSpace(r("notes.txt")) == "remember the milk" },
	},
	{
		name: "fix-bug",
		files: map[string]string{"mathx.go": "package mathx\n\n// IsEven reports whether n is even.\nfunc IsEven(n int) bool {\n\treturn n%2 == 1\n}\n\n" +
			"// Double returns 2n.\nfunc Double(n int) int {\n\treturn n * 2\n}\n"},
		prompt: "IsEven in mathx.go returns the wrong result. Fix the bug.",
		check: func(r func(string) string) bool {
			s := r("mathx.go")
			return regexp.MustCompile(`n\s*%\s*2\s*==\s*0`).MatchString(s) && strings.Contains(s, "return n * 2")
		},
	},
	{
		name:   "rename-function",
		files:  map[string]string{"calc.go": "package main\n\nfunc add(a, b int) int {\n\treturn a + b\n}\n", "main.go": "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(add(2, 3))\n}\n"},
		prompt: "Rename the function add to sum, including where it is called.",
		check: func(r func(string) string) bool {
			c, m := r("calc.go"), r("main.go")
			return strings.Contains(c, "func sum(a, b int) int") && strings.Contains(m, "sum(2, 3)") && !strings.Contains(c+m, "add(")
		},
	},
	{
		name:   "add-struct-field",
		files:  map[string]string{"user.go": "package model\n\ntype User struct {\n\tID   int\n\tName string\n}\n"},
		prompt: "Add a field Email of type string to the User struct in user.go.",
		check: func(r func(string) string) bool {
			return regexp.MustCompile(`(?s)type User struct \{.*Email\s+string.*\}`).MatchString(r("user.go"))
		},
	},
	{
		name:   "remove-debug-line",
		files:  map[string]string{"app.py": "import os\n\nDEBUG = True\n\ndef main():\n    print(\"hi\")\n"},
		prompt: "Remove the DEBUG line from app.py.",
		check: func(r func(string) string) bool {
			s := r("app.py")
			return !strings.Contains(s, "DEBUG") && strings.Contains(s, "def main():") && strings.Contains(s, "import os")
		},
	},
	{
		name:   "insert-list-item",
		files:  map[string]string{"fruits.txt": "apple\nbanana\ndate\n"},
		prompt: "In fruits.txt, add cherry on its own line between banana and date.",
		check: func(r func(string) string) bool {
			return strings.ReplaceAll(r("fruits.txt"), "\r\n", "\n") == "apple\nbanana\ncherry\ndate\n"
		},
	},
	{
		name: "find-and-edit",
		files: map[string]string{
			"src/server/port.go": "package server\n\nconst Port = 8080\n",
			"src/client/url.go":  "package client\n\nconst Base = \"http://localhost\"\n",
		},
		prompt: "Somewhere in this project the server port is defined. Change it to 9090.",
		check:  func(r func(string) string) bool { return strings.Contains(r("src/server/port.go"), "Port = 9090") },
	},
	{
		name:   "markdown-title",
		files:  map[string]string{"README.md": "# old-name\n\nA small tool.\n"},
		prompt: "Change the title in README.md to: # ocak",
		check: func(r func(string) string) bool {
			s := r("README.md")
			return strings.HasPrefix(s, "# ocak\n") && strings.Contains(s, "A small tool.")
		},
	},
}
