package editor

import "testing"

func TestMessagesHistoryAndTimeout(t *testing.T) {
	t.Parallel()

	e := newTestEditor(t, "#[a|]#bc")
	e.SetStatus("first")
	seq, ok := e.TakeStatusTimer()
	if !ok {
		t.Fatal("a message should ask for a timeout")
	}

	if _, again := e.TakeStatusTimer(); again {
		t.Fatal("the timeout is asked for once")
	}

	e.SetError("broken")
	if _, ok := e.TakeStatusTimer(); ok {
		t.Fatal("an error stays until the next key")
	}

	// The timeout of the first message leaves the newer one alone.
	e.ClearStatus(seq)
	if e.Status().Text != "broken" {
		t.Fatalf("status = %q", e.Status().Text)
	}

	e.feed(t, ":messages<ret>")
	if got := e.Doc().Text().String(); got != "first\nerror: broken\n" {
		t.Fatalf("messages buffer = %q", got)
	}
}
