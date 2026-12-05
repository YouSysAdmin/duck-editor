package editor

import "testing"

// TestDialogQuestion answers with y, n and esc and ignores other keys.
func TestDialogQuestion(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		keys string
		want string
	}{
		{"zy", "yes"},
		{"<ret>n", "no"},
		{"<esc>", "no"},
	} {
		e := newTestEditor(t, "#[x|]#")
		got := ""
		e.openQuestion("Title", "sure?", func(*Context) { got = "yes" }, func(*Context) { got = "no" })
		e.feed(t, tc.keys)
		if got != tc.want || e.Dialog != nil {
			t.Fatalf("%s: got %q dialog %+v", tc.keys, got, e.Dialog)
		}

		if e.Doc().Text().String() != "x" {
			t.Fatalf("%s: keys reached the document %q", tc.keys, e.Doc().Text().String())
		}
	}
}

// TestDialogInput edits and accepts the input, paste goes into it, and
// a blank input or esc runs nothing.
func TestDialogInput(t *testing.T) {
	t.Parallel()

	e := newTestEditor(t, "#[x|]#")
	got := ""
	e.openInputDialog("Rename", "to: ", "a", "rename", func(_ *Context, input string) { got = input })
	e.feed(t, "b")
	e.HandlePaste("c\n")
	e.feed(t, "<ret>")
	if got != "abc" || e.Dialog != nil {
		t.Fatalf("got %q dialog %+v", got, e.Dialog)
	}

	got = ""
	e.openInputDialog("Rename", "to: ", "a", "rename", func(_ *Context, input string) { got = input })
	e.feed(t, "<esc>")
	e.openInputDialog("Rename", "to: ", " ", "rename", func(_ *Context, input string) { got = input })
	e.feed(t, "<ret>")
	if got != "" || e.Dialog != nil {
		t.Fatalf("got %q dialog %+v", got, e.Dialog)
	}
}
