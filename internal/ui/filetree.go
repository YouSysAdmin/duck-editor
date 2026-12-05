package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/YouSysAdmin/duck-editor/internal/theme"
)

// FileTreeRow is one entry of the file tree panel to draw.
type FileTreeRow struct {
	Name     string
	Note     string
	Depth    int
	Dir      bool
	Expanded bool
	Loading  bool
	Marked   bool
	Selected bool

	// Current marks the file of the focused buffer.
	Current bool

	// Status is a git change kind drawn at the right, zero for none.
	Status rune
}

// FileTreeView is the file tree panel to draw: a title row, then the
// rows, Height rows in all.
type FileTreeView struct {
	Width   int
	Height  int
	Title   string
	Focused bool
	Rows    []FileTreeRow
}

// RenderFileTree draws the file tree panel.
func RenderFileTree(v FileTreeView, th *Theme) string {
	base := th.FileTree
	lines := make([]string, 0, v.Height)
	title := ansi.Truncate(" "+v.Title, v.Width, "…")
	lines = append(lines, padded(th, base.Patch(th.FileTreeTitle), title, v.Width))
	for i := range max(v.Height-1, 0) {
		if i < len(v.Rows) {
			lines = append(lines, renderFileTreeRow(v.Rows[i], v.Width, v.Focused, th))
		} else {
			lines = append(lines, padded(th, base, "", v.Width))
		}
	}

	return strings.Join(lines, "\n")
}

// renderFileTreeRow draws one entry width cells wide: indent, a fold
// sign for directories, the name and the git status at the right end.
func renderFileTreeRow(row FileTreeRow, width int, focused bool, th *Theme) string {
	style := th.FileTree
	if row.Selected {
		if focused {
			style = style.Patch(th.TextFocus)
		} else {
			style = style.Patch(th.FileTreeSelected)
		}
	}

	nameStyle := style
	switch {
	case row.Dir:
		nameStyle = nameStyle.Patch(th.TextDirectory)
	case row.Current:
		nameStyle = nameStyle.Patch(theme.Style{Add: theme.ModBold | theme.ModUnderlined})
	}

	sign := "  "
	switch {
	case row.Dir && row.Loading:
		sign = "~ "
	case row.Dir && row.Expanded:
		sign = "▾ "
	case row.Dir:
		sign = "▸ "
	}

	mark := " "
	if row.Marked {
		mark = "*"
	}

	lead := mark + strings.Repeat("  ", row.Depth) + sign
	status := ""
	if row.Status != 0 {
		status = " " + string(row.Status) + " "
	}

	room := max(width-lipgloss.Width(lead)-lipgloss.Width(status), 0)
	name := ansi.Truncate(row.Name, room, "…")
	note := ""
	if row.Note != "" && lipgloss.Width(name)+1 < room {
		note = ansi.Truncate(" "+row.Note, room-lipgloss.Width(name), "…")
	}

	gap := max(room-lipgloss.Width(name)-lipgloss.Width(note), 0)
	if lipgloss.Width(lead) > width {
		return padded(th, style, ansi.Truncate(lead, width, ""), width)
	}

	var sb strings.Builder
	sb.WriteString(th.Render(style.Patch(th.Special), mark))
	sb.WriteString(th.Render(style.Patch(th.Dimmed()), lead[len(mark):]))
	sb.WriteString(th.Render(nameStyle, name))
	sb.WriteString(th.Render(style.Patch(th.Dimmed()), note))
	sb.WriteString(th.Render(style, strings.Repeat(" ", gap)))
	if status != "" {
		sb.WriteString(th.Render(style.Patch(statusStyle(row.Status, th)), status))
	}

	return sb.String()
}
