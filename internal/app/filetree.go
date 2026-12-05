package app

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// renderFileTree draws the file tree panel and the border between it
// and the views, nil when the panel is hidden.
func (m Model) renderFileTree(top int) []*lipgloss.Layer {
	ed := m.editor
	if !ed.FileTreeVisible() {
		return nil
	}

	t := ed.FileTree
	area := t.Area
	if area.W <= 0 || area.H <= 0 {
		return nil
	}

	current := ed.Doc().Path()
	all := t.Rows()
	height := max(area.H-1, 0)
	rows := make([]ui.FileTreeRow, 0, height)
	for i := t.Offset(); i < len(all) && len(rows) < height; i++ {
		r := all[i]
		rows = append(rows, ui.FileTreeRow{
			Name: r.Name, Note: r.Note, Depth: r.Depth, Dir: r.Dir, Expanded: r.Expanded,
			Loading: r.Loading, Marked: r.Marked, Selected: i == t.Selected(),
			Current: r.Path == current, Status: r.Status,
		})
	}

	view := ui.FileTreeView{Width: area.W, Height: area.H, Title: t.RootName(), Focused: ed.FileTreeFocused(), Rows: rows}
	layers := []*lipgloss.Layer{lipgloss.NewLayer(ui.RenderFileTree(view, m.theme)).X(area.X).Y(area.Y + top).Z(1)}
	if b, ok := ed.FileTreeBorder(); ok {
		line := m.theme.Render(m.theme.Background.Patch(m.theme.Window), "│")
		border := strings.TrimSuffix(strings.Repeat(line+"\n", b.H), "\n")
		layers = append(layers, lipgloss.NewLayer(border).X(b.X).Y(b.Y+top).Z(2))
	}

	return layers
}
