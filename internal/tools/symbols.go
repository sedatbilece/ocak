package tools

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// symbols lists the definitions in a file or folder with line numbers
// (ARAC-ADAYLARI.md D), so "where is X defined" needs no full-file read.
// Go is parsed with go/ast; TS/JS, Python, C#, Java and Rust use line
// regexes, which find most definitions but can miss unusual layouts.

const (
	symbolsMaxLines = 400
	symbolLineChars = 160
)

// Symbol is one definition.
type Symbol struct {
	Line int
	Name string
	Text string // the signature, one line
}

type symbolsTool struct{}

func (symbolsTool) Name() string   { return "symbols" }
func (symbolsTool) ReadOnly() bool { return true }

func (symbolsTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "symbols",
		Description: "List functions, types and classes with line numbers in a file or folder. Use name to find where something is defined.",
		Parameters: schema(nil, map[string][2]string{
			"path": {"string", "File or folder, default ."},
			"name": {"string", "Only names containing this"},
		}),
	}
}

func (symbolsTool) Describe(args map[string]any) string {
	p := str(args, "path")
	if p == "" {
		p = "."
	}
	d := "symbols " + p
	if n := str(args, "name"); n != "" {
		d += " (" + n + ")"
	}
	return d
}

func (symbolsTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	root := env.Resolve(str(args, "path"))
	st, err := os.Stat(root)
	if err != nil {
		return errorf("%s does not exist. Use glob or ls to find the right path.", env.Rel(root))
	}
	filter := strings.ToLower(strings.TrimSpace(str(args, "name")))

	if !st.IsDir() {
		if symbolLang(root) == "" {
			return errorf("%s: symbols supports Go, TS/JS, Python, C#, Java and Rust files; use read or grep for others.", env.Rel(root))
		}
		syms, err := fileSymbols(root, filter)
		if err != nil {
			return errorf("%v", err)
		}
		if len(syms) == 0 {
			return Result{Output: "no symbols found", Summary: "no symbols"}
		}
		var b strings.Builder
		for _, s := range syms {
			fmt.Fprintf(&b, "%d: %s\n", s.Line, s.Text)
		}
		out := env.Truncate(strings.TrimSuffix(b.String(), "\n"), "use name to filter")
		return Result{Output: out, Summary: plural(len(syms), "symbol")}
	}

	var b strings.Builder
	lines, files, total := 0, 0, 0
	full := false
	err = walkFiles(ctx, root, func(p string, d fs.DirEntry) error {
		if symbolLang(p) == "" {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > grepMaxFile {
			return nil
		}
		syms, err := fileSymbols(p, filter)
		if err != nil || len(syms) == 0 {
			return nil
		}
		files++
		total += len(syms)
		if full {
			return nil // keep counting
		}
		b.WriteString(env.Rel(p) + "\n")
		lines++
		for _, s := range syms {
			if lines >= symbolsMaxLines {
				full = true
				break
			}
			fmt.Fprintf(&b, "  %d: %s\n", s.Line, s.Text)
			lines++
		}
		return nil
	})
	if err != nil {
		return errorf("%v", err)
	}
	if total == 0 {
		return Result{Output: "no symbols found", Summary: "no symbols"}
	}
	out := strings.TrimSuffix(b.String(), "\n")
	if full {
		out += fmt.Sprintf("\n[%d symbols in %d files; not all shown. Use a smaller path or name]", total, files)
	}
	return Result{
		Output:  env.Truncate(out, "use a smaller path or name"),
		Summary: fmt.Sprintf("%s in %s", plural(total, "symbol"), plural(files, "file")),
	}
}

// symbolLang returns the language of a file by extension, or "".
func symbolLang(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".go":
		return "go"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts":
		return "js"
	case ".py":
		return "py"
	case ".cs":
		return "cs"
	case ".java":
		return "java"
	case ".rs":
		return "rs"
	}
	return ""
}

// fileSymbols returns the definitions in one file; filter (lower case)
// keeps those whose name contains it.
func fileSymbols(p, filter string) ([]Symbol, error) {
	text, _, isText, err := readText(p)
	if err != nil {
		return nil, err
	}
	if !isText {
		return nil, nil
	}
	var syms []Symbol
	if symbolLang(p) == "go" {
		syms = goSymbols(text)
	} else {
		syms = regexSymbols(symbolLang(p), text)
	}
	if filter == "" {
		return syms, nil
	}
	var out []Symbol
	for _, s := range syms {
		if strings.Contains(strings.ToLower(s.Name), filter) {
			out = append(out, s)
		}
	}
	return out, nil
}

// --- Go ---------------------------------------------------------------------

// goSymbols lists top-level funcs, methods, types, consts and vars. A file
// with syntax errors still yields what the parser recovered.
func goSymbols(src string) []Symbol {
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if f == nil {
		return nil
	}
	var out []Symbol
	add := func(pos token.Pos, name, text string) {
		out = append(out, Symbol{Line: fset.Position(pos).Line, Name: name, Text: leadingSpace(text) + oneLine(text)})
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			sig := *d
			sig.Body, sig.Doc = nil, nil
			add(d.Pos(), d.Name.Name, render(fset, &sig))
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					add(s.Pos(), s.Name.Name, "type "+s.Name.Name+typeKind(fset, s))
					if it, ok := s.Type.(*ast.InterfaceType); ok {
						for _, m := range it.Methods.List {
							if len(m.Names) > 0 {
								add(m.Pos(), m.Names[0].Name, "  "+m.Names[0].Name+strings.TrimPrefix(render(fset, m.Type), "func"))
							}
						}
					}
				case *ast.ValueSpec:
					if d.Lparen.IsValid() {
						continue // grouped: one line for the block, below
					}
					for _, n := range s.Names {
						if n.Name != "_" {
							add(n.Pos(), n.Name, d.Tok.String()+" "+n.Name)
						}
					}
				}
			}
			if (d.Tok == token.CONST || d.Tok == token.VAR) && d.Lparen.IsValid() {
				var names []string
				for _, spec := range d.Specs {
					for _, n := range spec.(*ast.ValueSpec).Names {
						if n.Name != "_" {
							names = append(names, n.Name)
						}
					}
				}
				if len(names) > 0 {
					// Name holds all names so a filter finds the block.
					add(d.Pos(), strings.Join(names, " "), d.Tok.String()+" ("+strings.Join(names, ", ")+")")
				}
			}
		}
	}
	return out
}

// typeKind describes a type's form briefly: " struct", " interface",
// " = other" or the underlying type when it is short.
func typeKind(fset *token.FileSet, s *ast.TypeSpec) string {
	params := ""
	if s.TypeParams != nil {
		var ps []string
		for _, f := range s.TypeParams.List {
			var names []string
			for _, n := range f.Names {
				names = append(names, n.Name)
			}
			ps = append(ps, strings.Join(names, ", ")+" "+render(fset, f.Type))
		}
		params = "[" + strings.Join(ps, ", ") + "]"
	}
	eq := " "
	if s.Assign.IsValid() {
		eq = " = "
	}
	switch s.Type.(type) {
	case *ast.StructType:
		return params + " struct"
	case *ast.InterfaceType:
		return params + " interface"
	}
	t := render(fset, s.Type)
	if len(t) > 60 {
		t = t[:60] + "…"
	}
	return params + eq + t
}

func render(fset *token.FileSet, node any) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, fset, node); err != nil {
		return ""
	}
	return b.String()
}

var spaceRe = regexp.MustCompile(`\s+`)

func oneLine(s string) string {
	s = strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
	if len(s) > symbolLineChars {
		s = s[:symbolLineChars] + "…"
	}
	return s
}
