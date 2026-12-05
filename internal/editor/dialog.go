package editor

import (
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/keymap"
)

// Dialog is a modal question drawn over everything, so a picker stays
// open behind it. It holds either a line of input or a yes or no
// question.
type Dialog struct {
	Title string

	// Message is the question of a yes or no dialog.
	Message string

	// Input is the line edited in an input dialog, nil for a question.
	Input *Prompt

	// Hint names the keys that answer.
	Hint string

	yes, no func(cx *Context)
}

// openInputDialog asks for a line of input starting as value. fn runs
// on the accepted input unless it is blank, leaving the dialog changes
// nothing.
func (e *Editor) openInputDialog(title, label, value, verb string, fn func(cx *Context, input string)) *Dialog {
	d := &Dialog{Title: title, Hint: "enter " + verb + "  esc cancel"}
	d.Input = &Prompt{Prefix: label, history: -1, callback: func(cx *Context, input string, ev PromptEvent) {
		if ev == PromptValidate && strings.TrimSpace(input) != "" {
			fn(cx, input)
		}
	}}
	d.Input.setInput([]rune(value))
	e.Dialog = d

	return d
}

// openQuestion asks a yes or no question. yes runs on y, no on n or
// esc, either may be nil.
func (e *Editor) openQuestion(title, message string, yes, no func(cx *Context)) *Dialog {
	d := &Dialog{Title: title, Message: message, Hint: "y yes  n no", yes: yes, no: no}
	e.Dialog = d

	return d
}

// handleKey answers or edits the dialog. A question ignores keys other
// than its answers, so a stray key does not answer it.
func (d *Dialog) handleKey(cx *Context, key keymap.Key) {
	if d.Input != nil {
		d.Input.handleKey(cx, key)

		return
	}

	var answer func(cx *Context)
	ch, isChar := key.Char()
	switch {
	case key == keymap.Key{Code: keymap.KeyEsc}, key == keymap.Ctrl('c'):
		answer = d.no
	case !isChar || key.Mods&(keymap.ModCtrl|keymap.ModAlt|keymap.ModSuper) != 0:
		return
	case ch == 'y' || ch == 'Y':
		answer = d.yes
	case ch == 'n' || ch == 'N':
		answer = d.no
	default:
		return
	}

	cx.Editor.Dialog = nil
	if answer != nil {
		answer(cx)
	}
}
