package agent

import "testing"

func TestStripToolMarkup(t *testing.T) {
	cases := map[string]string{
		"Let me look.\n<tool_call>{\"name\":\"read\"}</tool_call>": "Let me look.\n",
		"a<tool_call>{}</tool_call>b<tool_call>{}</tool_call>c":    "abc",
		"Reading now <tool_call>{\"name\": \"re":                   "Reading now ",
		"Reading now <tool_c":                                      "Reading now ",
		"x < y and <b>bold</b>":                                    "x < y and <b>bold</b>",
		"plain":                                                    "plain",
	}
	for in, want := range cases {
		if got := StripToolMarkup(in); got != want {
			t.Errorf("StripToolMarkup(%q) = %q, want %q", in, got, want)
		}
	}
}
