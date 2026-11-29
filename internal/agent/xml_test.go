package agent

import "testing"

func TestParseXMLToolCalls(t *testing.T) {
	known := map[string]bool{"edit": true, "read": true}
	text := "I'll fix it.\n<tool_call>\n<function=edit>\n<parameter=path>\nmathx.go\n</parameter>\n" +
		"<parameter=old>\n\treturn n%2 == 1\n</parameter>\n<parameter=new>\n\treturn n%2 == 0\n</parameter>\n" +
		"</function>\n</tool_call>"
	calls := ParseToolCalls(text, known)
	if len(calls) != 1 || calls[0].Name != "edit" {
		t.Fatalf("calls = %+v", calls)
	}
	a := calls[0].Arguments
	if a["path"] != "mathx.go" || a["old"] != "\treturn n%2 == 1" || a["new"] != "\treturn n%2 == 0" {
		t.Errorf("args = %#v", a)
	}

	// Without the <tool_call> wrapper, and two calls in one reply.
	text = "<function=read>\n<parameter=path>\na.go\n</parameter>\n</function>\n" +
		"<function=read>\n<parameter=path>\nb.go\n</parameter>\n<parameter=offset>\n20\n</parameter>\n</function>"
	calls = ParseToolCalls(text, known)
	if len(calls) != 2 || calls[1].Arguments["path"] != "b.go" || calls[1].Arguments["offset"] != "20" {
		t.Fatalf("calls = %+v", calls)
	}

	if got := StripToolMarkup("Reading.\n<tool_call>\n<function=read>\n<parameter=path>\na\n</parameter>\n</function>\n</tool_call>"); got != "Reading.\n" {
		t.Errorf("strip = %q", got)
	}
	if got := StripToolMarkup("Reading. <function=read>\n<parameter=pa"); got != "Reading. " {
		t.Errorf("strip partial = %q", got)
	}
}
