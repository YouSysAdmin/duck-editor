//go:build cgo

package syntax

import (
	"testing"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// TestQMLHighlights checks the QML queries on a Quickshell config.
func TestQMLHighlights(t *testing.T) {
	dirs := runtimeDirs(t)
	langs, err := LoadLanguages("")
	if err != nil {
		t.Fatal(err)
	}

	lang, ok := langs.Get("qml")
	if !ok {
		t.Fatal("no language qml")
	}

	src := `import QtQuick
import Quickshell as Qs

ShellRoot {
    id: root
    readonly property int size: 30
    signal clicked(string name)

    PanelWindow {
        anchors.top: true
        implicitHeight: 40
        onClicked: who => console.log(who)
    }
}
`
	text := buffer.NewRope(src)
	s, err := New(NewLoader(dirs, langs), lang, text)
	if err != nil {
		t.Fatal(err)
	}

	defer s.Close()

	scopes := map[string]string{}
	for _, h := range s.Highlights(0, text.LenBytes()) {
		scopes[src[h.Start:h.End]] = h.Scope
	}

	want := map[string]string{
		"import":         "keyword",
		"QtQuick":        "namespace",
		"Qs":             "namespace",
		"ShellRoot":      "type",
		"PanelWindow":    "type",
		"id":             "keyword",
		"root":           "label",
		"readonly":       "keyword.storage.modifier",
		"property":       "keyword",
		"int":            "type",
		"size":           "property",
		"signal":         "keyword",
		"clicked":        "function",
		"name":           "variable.parameter",
		"anchors":        "property",
		"implicitHeight": "property",
		"onClicked":      "property",
	}
	for word, scope := range want {
		if scopes[word] != scope {
			t.Errorf("%q is %q, want %q", word, scopes[word], scope)
		}
	}

	if t.Failed() {
		t.Log(s.Subtree(text, edit.NewRange(0, text.Len())))
	}
}
