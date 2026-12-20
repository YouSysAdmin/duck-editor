package editor

import (
	"cmp"
	"slices"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/keymap"
)

func init() {
	register("command_palette", "Open command palette", commandPalette)
}

// commandPalette lists every command with its description. Typed
// commands open the prompt with the name filled in.
func commandPalette(cx *Context) {
	e := cx.Editor
	keys := e.Keymaps.Map(keymap.Normal).Bindings()
	var items []PickerItem
	for name, doc := range docs {
		label := name
		text := []string{name, "", doc}
		if bound := keys[name]; len(bound) > 0 {
			label += "  " + strings.Join(bound, ", ")
			text = append(text, "", "Keys: "+strings.Join(bound, ", "))
		}

		items = append(items, PickerItem{Label: label, Match: name, Line: -1, Text: text})
	}

	for _, tc := range typedCommands {
		name := ":" + tc.names[0]
		text := append([]string{name, ""}, strings.Split(tc.doc, "\n")...)
		if len(tc.names) > 1 {
			text = append(text, "", "Aliases: :"+strings.Join(tc.names[1:], ", :"))
		}

		items = append(items, PickerItem{Label: name, Match: name, Line: -1, Text: text})
	}

	slices.SortStableFunc(items, func(a, b PickerItem) int { return cmp.Compare(a.Label, b.Label) })
	e.openPicker(NewPicker("Commands", items, func(cx *Context, item PickerItem, _ PickerAction) {
		name, _, _ := strings.Cut(item.Label, "  ")
		if strings.HasPrefix(name, ":") {
			cx.Editor.execute(cx, "command_mode")
			if p := cx.Editor.Prompt; p != nil {
				p.input = []rune(strings.TrimPrefix(name, ":") + " ")
				p.cursor = len(p.input)
				p.recalculate()
			}

			return
		}

		cx.Editor.execute(cx, name)
	}))
}
