package editor

import "testing"

func TestThemePreviewInPrompt(t *testing.T) {
	t.Parallel()

	e := newTestEditor(t, "#[a|]#bc")
	e.ThemeNames = func() []string { return []string{"default", "nord", "nordic"} }
	e.feed(t, ":theme nor")
	if name, ok := e.TakeThemePreview(); ok {
		t.Fatalf("a partial name previews %q", name)
	}

	e.feed(t, "d")
	if name, ok := e.TakeThemePreview(); !ok || name != "nord" {
		t.Fatalf("preview = %q %v, want nord", name, ok)
	}

	e.feed(t, "<esc>")
	if name, ok := e.TakeThemePreview(); !ok || name != e.Config.Theme {
		t.Fatalf("closing should show the current theme again, got %q %v", name, ok)
	}

	e.feed(t, ":theme nord<ret>")
	if name, ok := e.TakeThemeRequest(); !ok || name != "nord" {
		t.Fatalf("request = %q %v", name, ok)
	}
}
