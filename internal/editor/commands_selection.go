package editor

import (
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

func init() {
	register("align_selections", "Align selections in column", alignSelections)
	register("rotate_selection_contents_forward", "Rotate selection contents forward", func(cx *Context) {
		reorderSelectionContents(cx, reorderForward)
	})
	register("rotate_selection_contents_backward", "Rotate selections contents backward", func(cx *Context) {
		reorderSelectionContents(cx, reorderBackward)
	})
	register("reverse_selection_contents", "Reverse selections contents", func(cx *Context) {
		reorderSelectionContents(cx, reorderReverse)
	})
	register("rotate_selections_first", "Make the first selection your primary one", func(cx *Context) {
		doc := cx.Editor.Doc()
		doc.SetSelection(doc.Selection().WithPrimaryIndex(0))
	})
	register("rotate_selections_last", "Make the last selection your primary one", func(cx *Context) {
		doc := cx.Editor.Doc()
		doc.SetSelection(doc.Selection().WithPrimaryIndex(doc.Selection().Len() - 1))
	})
	register("select_line_below", "Select current line, if already selected, extend or shrink line below based on the anchor", func(cx *Context) {
		selectLine(cx, edit.Forward)
	})
	register("select_line_above", "Select current line, if already selected, extend or shrink line above based on the anchor", func(cx *Context) {
		selectLine(cx, edit.Backward)
	})
	register("extend_line", "Select current line, if already selected, extend to another line based on the anchor", func(cx *Context) {
		dir := edit.Forward
		if cx.Editor.Doc().Selection().Primary().Head < cx.Editor.Doc().Selection().Primary().Anchor {
			dir = edit.Backward
		}

		extendLine(cx, dir)
	})
}

// alignSelections pads selections so the nth selection of every line
// starts at the same column.
func alignSelections(cx *Context) {
	e := cx.Editor
	doc := e.Doc()
	text := doc.Text()
	sel := doc.Selection()
	tabWidth := doc.TabWidth()

	var columnWidths []int
	type coord struct{ row, col int }
	coords := make([]coord, 0, sel.Len())
	prevLine, colIdx, running := -1, 0, 0
	for _, r := range sel.Ranges() {
		head := edit.VisualCoordsAtPos(text, r.Head, tabWidth)
		anchor := edit.VisualCoordsAtPos(text, r.Anchor, tabWidth)
		if head.Row != anchor.Row {
			e.SetError("align cannot work with multi line selections")

			return
		}

		if head.Row != prevLine {
			colIdx, running, prevLine = 0, 0, head.Row
		}

		width := head.Col - running
		if colIdx < len(columnWidths) {
			columnWidths[colIdx] = max(columnWidths[colIdx], width)
		} else {
			columnWidths = append(columnWidths, width)
		}

		coords = append(coords, coord{head.Row, head.Col})
		running += width
		colIdx++
	}

	positions := make([]int, len(columnWidths))
	sum := 0
	for i, w := range columnWidths {
		sum += w
		positions[i] = sum
	}

	prevLine, colIdx, running = -1, 0, 0
	changes := make([]edit.Change, 0, sel.Len())
	for i, r := range sel.Ranges() {
		c := coords[i]
		if c.row != prevLine {
			colIdx, running, prevLine = 0, 0, c.row
		}

		inserts := positions[colIdx] - c.col - running
		colIdx++
		running += inserts
		changes = append(changes, edit.Change{From: r.From(), To: r.From(), Text: strings.Repeat(" ", inserts)})
	}

	tx := edit.ChangeText(text, changes)
	doc.Apply(&tx)
	exitSelectMode(cx)
}

type reorderStrategy int

const (
	reorderForward reorderStrategy = iota
	reorderBackward
	reorderReverse
)

// reorderSelectionContents moves the text between selections.
func reorderSelectionContents(cx *Context, strategy reorderStrategy) {
	e := cx.Editor
	doc := e.Doc()
	text := doc.Text()
	sel := doc.Selection()
	fragments := sel.Fragments(text)
	n := len(fragments)
	if n == 0 {
		return
	}

	by := 1
	if cx.HasCount() {
		by = min(cx.Count(), n)
	}

	primary := sel.PrimaryIndex()
	rotated := make([]string, n)
	switch strategy {
	case reorderForward:
		for i, f := range fragments {
			rotated[(i+by)%n] = f
		}

		primary = (primary + by) % n
	case reorderBackward:
		for i, f := range fragments {
			rotated[(i+n-by)%n] = f
		}

		primary = (primary + n - by) % n
	case reorderReverse:
		if by%2 == 0 {
			return
		}

		for i, f := range fragments {
			rotated[n-1-i] = f
		}

		primary = n - 1 - primary
	}

	changes := make([]edit.Change, n)
	for i, r := range sel.Ranges() {
		changes[i] = edit.Change{From: r.From(), To: r.To(), Text: rotated[i]}
	}

	tx := edit.ChangeText(text, changes)
	doc.Apply(&tx)
	doc.SetSelection(doc.Selection().WithPrimaryIndex(primary))
}

// selectLine selects whole lines and then grows or shrinks by count
// lines on the side given by dir, keeping the anchor side fixed.
func selectLine(cx *Context, dir edit.Direction) {
	count := cx.Count()
	transformSelection(cx, func(text buffer.Rope, r edit.Range) edit.Range {
		lines := text.LenLines()
		lineTo := func(l int) int { return text.LineToChar(min(l, lines)) }
		startLine, endLine := r.LineRange(text)
		start, end := lineTo(startLine), lineTo(endLine+1)
		n := count
		if r.From() != start || r.To() != end {
			n--
		}

		forward := r.Head >= r.Anchor
		var anchorLine, headLine int
		switch {
		case dir == edit.Backward && forward:
			anchorLine, headLine = startLine, max(endLine-n, 0)
		case dir == edit.Backward:
			anchorLine, headLine = endLine, max(startLine-n, 0)
		case forward:
			anchorLine, headLine = startLine, min(endLine+n, lines)
		default:
			anchorLine, headLine = endLine, min(startLine+n, lines)
		}

		switch {
		case anchorLine < headLine:
			return edit.NewRange(lineTo(anchorLine), lineTo(headLine+1))
		case anchorLine > headLine:
			return edit.NewRange(lineTo(anchorLine+1), lineTo(headLine))
		case dir == edit.Backward:
			return edit.NewRange(lineTo(anchorLine+1), lineTo(headLine))
		default:
			return edit.NewRange(lineTo(headLine), lineTo(anchorLine+1))
		}
	})
}
