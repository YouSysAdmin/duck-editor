package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/YouSysAdmin/duck-editor/internal/theme"
)

// boxTop is a top border of width cells with title set into it.
func boxTop(title string, width int, th *Theme, border, titleStyle theme.Style) string {
	inner := max(width-2, 0)
	if title != "" && inner > 2 {
		title = ansi.Truncate(" "+title+" ", inner-1, "… ")

		return th.Render(border, "┌─") + th.Render(titleStyle, title) + th.Render(border, strings.Repeat("─", max(inner-1-lipgloss.Width(title), 0))+"┐")
	}

	return th.Render(border, "┌"+strings.Repeat("─", inner)+"┐")
}

// boxRow frames a line with the side borders and one blank column on
// each side.
func boxRow(line string, th *Theme, border, pad theme.Style) string {
	return th.Render(border, "│") + th.Render(pad, " ") + line + th.Render(pad, " ") + th.Render(border, "│")
}

// boxBottom is a bottom border of width cells.
func boxBottom(width int, th *Theme, border theme.Style) string {
	return th.Render(border, "└"+strings.Repeat("─", max(width-2, 0))+"┘")
}

// boxRule is a row that divides a box of width cells: the side borders
// with a line in the rule style between them.
func boxRule(width int, th *Theme, border, rule theme.Style) string {
	return th.Render(border, "│") + th.Render(rule, strings.Repeat("─", max(width-2, 0))) + th.Render(border, "│")
}

// Bordered wraps content in a single line box of the given style. The
// content must have rows of equal width.
func Bordered(content string, th *Theme, style theme.Style) string {
	rows := strings.Split(content, "\n")
	width := 0
	for _, r := range rows {
		width = max(width, lipgloss.Width(r))
	}

	out := make([]string, 0, len(rows)+2)
	out = append(out, boxTop("", width+2, th, style, style))
	for _, r := range rows {
		out = append(out, th.Render(style, "│")+r+th.Render(style, padRight("", width-lipgloss.Width(r))+"│"))
	}

	return strings.Join(append(out, boxBottom(width+2, th, style)), "\n")
}

// padRight fills text with spaces to width cells.
func padRight(text string, width int) string {
	return text + strings.Repeat(" ", max(width-lipgloss.Width(text), 0))
}

// padded renders text in style filled with spaces to width cells.
func padded(th *Theme, style theme.Style, text string, width int) string {
	return th.Render(style, padRight(text, width))
}
