package app

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/YouSysAdmin/duck-editor/internal/editor"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// maxDialogWidth caps the width of a dialog on wide screens.
const maxDialogWidth = 64

// renderDialog centers the dialog over the picker, or over the screen
// without one, and returns its layer and the cursor of its input.
func (m Model) renderDialog(d *editor.Dialog) (*lipgloss.Layer, *tea.Cursor) {
	area := editor.Rect{W: m.width, H: max(m.height-1-m.commandRows(), 1)}
	if m.editor.Picker != nil {
		area = m.pickerArea()
	}

	w := max(min(maxDialogWidth, area.W-4, m.width), 8)
	view := ui.DialogView{Width: w, Title: d.Title, Message: d.Message, Hint: d.Hint}
	if p := d.Input; p != nil {
		view.Prefix, view.Input, view.Cursor = p.Prefix, p.Display(), p.DisplayCursor()
	}

	content, col := ui.RenderDialog(view, m.theme)
	x := area.X + max((area.W-w)/2, 0)
	y := area.Y + max((area.H-ui.DialogHeight)/2, 0)
	layer := lipgloss.NewLayer(content).X(x).Y(y).Z(12)
	if col < 0 {
		return layer, nil
	}

	cursor := tea.NewCursor(x+col, y+1)
	cursor.Shape = tea.CursorBar

	return layer, cursor
}
