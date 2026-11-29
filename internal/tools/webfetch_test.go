package tools

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebfetchHTMLToText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/doc", http.StatusFound)
		case "/doc":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><head><title>strings &amp; more</title>
				<style>body{color:red}</style><script>alert("x")</script></head>
				<body><nav>Home</nav><h1>Package strings</h1><!-- hidden -->
				<p>Functions to manipulate <b>UTF-8</b> strings.<br>Second line.</p>
				<ul><li>Contains</li><li>Fields&nbsp;splits</li></ul>
				<table><tr><td>a</td><td>b</td></tr></table></body></html>`)
		case "/data.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok": true}`)
		case "/img.png":
			w.Header().Set("Content-Type", "image/png")
			fmt.Fprint(w, "\x89PNG")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	env := newEnv(t)

	r := run(t, env, "webfetch", map[string]any{"url": srv.URL + "/old"})
	if r.IsError {
		t.Fatal(r.Output)
	}
	for _, want := range []string{"URL: " + srv.URL + "/doc", "Title: strings & more", "# Package strings",
		"Functions to manipulate UTF-8 strings.\nSecond line.", "- Contains", "- Fields splits", "a | b"} {
		if !strings.Contains(r.Output, want) {
			t.Errorf("missing %q in:\n%s", want, r.Output)
		}
	}
	for _, gone := range []string{"alert", "color:red", "hidden", "<"} {
		if strings.Contains(r.Output, gone) {
			t.Errorf("%q should be gone:\n%s", gone, r.Output)
		}
	}

	if r := run(t, env, "webfetch", map[string]any{"url": srv.URL + "/data.json"}); !strings.Contains(r.Output, `{"ok": true}`) {
		t.Errorf("json: %q", r.Output)
	}
	for _, c := range []struct{ url, want string }{
		{srv.URL + "/img.png", "not a text page"},
		{srv.URL + "/missing", "404"},
		{"file:///etc/passwd", "http or https"},
		{"example.com", "http or https"},
	} {
		if r := run(t, env, "webfetch", map[string]any{"url": c.url}); !r.IsError || !strings.Contains(r.Output, c.want) {
			t.Errorf("%s: %+v", c.url, r)
		}
	}
}

func TestWebfetchAsksAndIsCloudOnly(t *testing.T) {
	wf := All()["webfetch"]
	if wf.ReadOnly() {
		t.Error("webfetch must ask before each fetch")
	}
	if got := Select([]string{"read", "webfetch"}, true); len(got) != 1 {
		t.Error("webfetch offered in plan mode")
	}
}
