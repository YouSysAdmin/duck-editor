package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/YouSysAdmin/duck-editor/internal/theme"
)

// DialogView is a modal question to draw: a message, or a prefix with
// typed input and a cursor in it.
type DialogView struct {
	Width   int
	Title   string
	Message string
	Prefix  string
	Input   string

	// Cursor is the input before the cursor.
	Cursor string
	Hint   string
}

// DialogHeight is the number of rows a dialog takes.
const DialogHeight = 4

// RenderDialog draws the dialog box and returns the column of the input
// cursor inside it, -1 without input.
func RenderDialog(v DialogView, th *Theme) (string, int) {
	bg := th.Picker
	base := bg.Patch(th.Text)
	border := bg.Patch(th.PickerBorder)
	inner := max(v.Width-4, 1)

	line, col := v.Message, -1
	if v.Message == "" {
		line = v.Prefix + v.Input
		col = lipgloss.Width(v.Prefix) + lipgloss.Width(v.Cursor)
		// A long input scrolls left so the cursor stays inside.
		if shift := col - (inner - 1); shift > 0 {
			line = ansi.TruncateLeft(line, shift, "")
			col -= shift
		}
	}

	rows := []string{
		boxTop(v.Title, v.Width, th, border, bg.Patch(th.PickerTitle)),
		boxRow(padded(th, base, ansi.Truncate(line, inner, "…"), inner), th, border, base),
		boxRow(padded(th, base.Patch(th.TextInactive), ansi.Truncate(v.Hint, inner, "…"), inner), th, border, base),
		boxBottom(v.Width, th, border),
	}

	if col >= 0 {
		col += 2
	}

	return strings.Join(rows, "\n"), col
}

// padded renders text in style filled with spaces to width cells.
func padded(th *Theme, style theme.Style, text string, width int) string {
	return th.Render(style, text+strings.Repeat(" ", max(width-lipgloss.Width(text), 0)))
}
