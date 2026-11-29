package tools

import (
	"os"
	"strings"
	"testing"
)

func TestEditTolerantMatching(t *testing.T) {
	cases := []struct {
		name, file, old, new, want string
		fail                       string
		all                        bool
	}{
		{
			name: "extra blank lines in old",
			file: "package model\n\ntype User struct {\n\tID   int\n\tName string\n}\n",
			old:  "package model\n\n\ntype User struct {\n\tID   int\n\tName string\n}",
			new:  "package model\n\ntype User struct {\n\tID   int\n\tName string\n\tEmail string\n}",
			want: "package model\n\ntype User struct {\n\tID   int\n\tName string\n\tEmail string\n}\n",
		},
		{
			name: "spaces instead of tabs",
			file: "func f() {\n\tif x {\n\t\treturn 1\n\t}\n}\n",
			old:  "    if x {\n        return 1\n    }",
			new:  "    if x {\n        return 2\n    }",
			want: "func f() {\n\tif x {\n\t\treturn 2\n\t}\n}\n",
		},
		{
			name: "line numbers copied from read",
			file: "a\nb\nc\n",
			old:  "2\tb",
			new:  "2\tB",
			want: "a\nB\nc\n",
		},
		{
			name: "remove a line, blank lines differ",
			file: "import os\n\nDEBUG = True\n\ndef main():\n    print(\"hi\")\n",
			old:  "import os\n\n\nDEBUG = True\n\n\ndef main():",
			new:  "import os\n\n\ndef main():",
			want: "import os\n\n\ndef main():\n    print(\"hi\")\n",
		},
		{
			name: "old ends with newline",
			file: "a\n  b\nc\n",
			old:  "b\n",
			new:  "B\n",
			want: "a\n  B\nc\n",
		},
		{
			// Seen from qwen3 8B: all=true plus one indent level too many.
			name: "all=true with a single loose match",
			file: "package main\n\nfunc add(a, b int) int {\n\treturn a + b\n}\n",
			old:  "func add(a, b int) int {\n\t\treturn a + b\n\t}",
			new:  "func sum(a, b int) int {\n\t\treturn a + b\n\t}",
			all:  true,
			want: "package main\n\nfunc sum(a, b int) int {\n\treturn a + b\n}\n",
		},
		{
			name: "ambiguous loose match",
			file: "x {\n\treturn 1\n}\ny {\n\treturn 1\n}\n",
			old:  "  return 1",
			new:  "  return 2",
			fail: "matches 2 places",
		},
		{
			name: "really missing",
			file: "a\nb\n",
			old:  "c",
			new:  "d",
			fail: "not found",
		},
	}
	for _, c := range cases {
		env := newEnv(t)
		p := writeFile(t, env, "f.txt", c.file)
		r := run(t, env, "edit", map[string]any{"path": "f.txt", "old": c.old, "new": c.new, "all": c.all})
		if c.fail != "" {
			if !r.IsError || !strings.Contains(r.Output, c.fail) {
				t.Errorf("%s: %+v", c.name, r)
			}
			continue
		}
		if r.IsError {
			t.Errorf("%s: %s", c.name, r.Output)
			continue
		}
		if data, _ := os.ReadFile(p); string(data) != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, data, c.want)
		}
	}
}
