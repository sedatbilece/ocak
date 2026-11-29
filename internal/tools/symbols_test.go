package tools

import (
	"fmt"
	"strings"
	"testing"
)

func TestGoSymbols(t *testing.T) {
	src := `package p

import "fmt"

const Max = 3

const (
	A = iota
	B
)

var errX = fmt.Errorf("x")

type Store[T any] struct{ items []T }

type Getter interface {
	Get(key string) (string, error)
}

type ID = string

func (s *Store[T]) Add(item T) {
	s.items = append(s.items, item)
}

func New(n int,
	name string) *Store[int] {
	return nil
}
`
	got := goSymbols(src)
	want := []string{
		"5 const Max", "7 const (A, B)", "12 var errX", "14 type Store[T any] struct",
		"16 type Getter interface", "17   Get(key string) (string, error)", "20 type ID = string",
		"22 func (s *Store[T]) Add(item T)", "26 func New(n int, name string) *Store[int]",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d symbols:\n%+v", len(got), got)
	}
	for i, w := range want {
		if g := fmt.Sprintf("%d %s", got[i].Line, got[i].Text); g != w {
			t.Errorf("symbol %d = %q, want %q", i, g, w)
		}
	}
	// A broken file still gives what parsed.
	if syms := goSymbols("package p\nfunc Good() {}\nfunc Bad( {\n"); len(syms) == 0 || syms[0].Name != "Good" {
		t.Errorf("broken file: %+v", syms)
	}
}

func TestRegexSymbols(t *testing.T) {
	cases := []struct {
		lang, src string
		want      []string // names in order
	}{
		{"js", `export async function load(a) {
/* function hidden() {}
   still comment */
// function commented() {}
export default class Shop extends Base {
  constructor(x) {
  }
  async total(items: Item[]): number {
    if (x) {
    for (const i of items) {
  }
}
export interface Item { id: string }
type Alias = string
const add = (a, b) => a + b
export const fetchIt = async (url: string): Promise<void> => {}
const notFn = 5
`, []string{"load", "Shop", "constructor", "total", "Item", "Alias", "add", "fetchIt"}},
		{"py", "class Shop(Base):\n    def __init__(self):\n        pass\n    async def total(self, items):\n        # def hidden():\n        return 1\ndef main():\n    pass\n",
			[]string{"Shop", "__init__", "total", "main"}},
		{"cs", `namespace App {
    [Serializable]
    public sealed class Order : IOrder {
        public Order(int id) { }
        public async Task<List<Item>> LoadAsync(string key) {
            if (key == null) {
            foreach (var x in items) {
        }
        private static int Count() => 1;
    }
    internal record struct Point(int X, int Y);
    public interface IOrder { }
}`, []string{"Order", "Order", "LoadAsync", "Count", "Point", "IOrder"}},
		{"java", `public class Shop {
    private final Map<String, Integer> stock = new HashMap<>();
    public Shop() {
    }
    void restock(String item, int n) throws IOException {
        while (n > 0) {
    }
    public static <T> List<T> copy(List<T> in) {
    }
}
enum Color { RED }
`, []string{"Shop", "Shop", "restock", "copy", "Color"}},
		{"rs", `pub struct Shop {
    items: Vec<Item>,
}
impl<T: Clone> Display for Shop {
    pub(crate) async fn total(&self) -> u32 {
    }
}
pub trait Priced {}
macro_rules! log { () => {} }
fn main() {}
`, []string{"Shop", "Display for Shop", "total", "Priced", "log", "main"}},
	}
	for _, c := range cases {
		var names []string
		for _, s := range regexSymbols(c.lang, c.src) {
			names = append(names, s.Name)
		}
		if strings.Join(names, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v\nwant %v", c.lang, names, c.want)
		}
	}
	// Methods stay indented under their class.
	syms := regexSymbols("py", "class A:\n    def m(self):\n        pass\n")
	if len(syms) != 2 || syms[1].Text != "  def m(self):" {
		t.Errorf("indent: %+v", syms)
	}
}

func TestSymbolsTool(t *testing.T) {
	env := newEnv(t)
	writeFile(t, env, "pkg/store.go", "package pkg\n\nfunc NewStore() {}\n\nfunc helper() {}\n")
	writeFile(t, env, "web/app.ts", "export function newStoreView() {}\n")
	writeFile(t, env, "node_modules/x/index.js", "function NewStoreHidden() {}\n")
	writeFile(t, env, "README.md", "func NotCode() {}\n")

	r := run(t, env, "symbols", map[string]any{"name": "newstore"})
	want := "pkg/store.go\n  3: func NewStore()\nweb/app.ts\n  1: export function newStoreView()"
	if r.IsError || r.Output != want || r.Summary != "2 symbols in 2 files" {
		t.Errorf("result = %+v\nwant:\n%s", r, want)
	}
	r = run(t, env, "symbols", map[string]any{"path": "pkg/store.go"})
	if r.Output != "3: func NewStore()\n5: func helper()" {
		t.Errorf("file: %q", r.Output)
	}
	if r := run(t, env, "symbols", map[string]any{"path": "README.md"}); !r.IsError {
		t.Errorf("unsupported file: %+v", r)
	}
	if r := run(t, env, "symbols", map[string]any{"name": "nothing"}); r.Output != "no symbols found" {
		t.Errorf("no match: %q", r.Output)
	}
	if d := (symbolsTool{}).Describe(map[string]any{"path": "pkg", "name": "X"}); d != "symbols pkg (X)" {
		t.Errorf("describe = %q", d)
	}
}
