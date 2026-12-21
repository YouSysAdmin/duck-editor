package app

import (
	"strconv"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/editor"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// visibleChars is how many chars of a line can show in a view at most. A
// char takes at least one column unless it combines with the one before,
// the factor leaves room for those.
func (m Model) visibleChars(v *editor.View, doc *editor.Document) int {
	cols := v.FirstCol + v.Area.W
	if m.editor.WrapOptions(v, doc) != nil {
		cols = (v.FirstRow + v.TextHeight() + 1) * max(v.Area.W, 1)
	}

	return 4*cols + 64
}

// visibleRanges returns the char ranges of the lines from first up to
// last, each line cut to limit chars. Neighbouring lines that are not
// cut share one range.
func visibleRanges(text buffer.Rope, first, last, limit int) [][2]int {
	var out [][2]int
	lines := text.LenLines()
	joins := false
	for line := first; line < last; line++ {
		start := text.LineToChar(line)
		end := text.Len()
		if line+1 < lines {
			end = text.LineToChar(line + 1)
		}

		cut := end-start > limit
		if cut {
			end = start + limit
		}

		if joins {
			out[len(out)-1][1] = end
		} else {
			out = append(out, [2]int{start, end})
		}

		joins = !cut
	}

	return out
}

// spans builds the syntax highlights followed by the selection and
// cursor highlights for the visible lines of a view.
func (m Model) spans(v *editor.View, doc *editor.Document, focused bool) []ui.Span {
	text := doc.Text()
	sel := doc.SelectionFor(v.ID)
	textHeight := v.TextHeight()

	firstLine := min(v.FirstLine, doc.LineCount()-1)
	lastLine := min(v.FirstLine+textHeight, doc.LineCount())
	startChar := text.LineToChar(firstLine)
	endChar := text.Len()
	if lastLine < doc.LineCount() {
		endChar = text.LineToChar(lastLine)
	}

	// Spans are cut to the ranges that can show, a highlight spanning
	// two ranges is split so its pieces keep their precedence.
	ranges := visibleRanges(text, firstLine, lastLine, m.visibleChars(v, doc))
	var spans []ui.Span
	for _, r := range ranges {
		for _, h := range doc.Highlights(r[0], r[1]) {
			spans = append(spans, ui.Span{Start: max(h.Start, r[0]), End: min(h.End, r[1]), Style: m.theme.Scope(h.Scope)})
		}
	}

	if styles := m.theme.Rainbow; m.editor.Config.Editor.RainbowBrackets && len(styles) > 0 {
		var rainbow []ui.Span
		for _, r := range ranges {
			for _, h := range doc.RainbowBrackets(r[0], r[1]) {
				if h.End < r[0] || h.Start > r[1] {
					continue
				}

				depth, _ := strconv.Atoi(strings.TrimPrefix(h.Scope, "rainbow."))
				rainbow = append(rainbow, ui.Span{Start: h.Start, End: h.End, Style: styles[depth%len(styles)], Layer: ui.LayerRainbow})
			}
		}

		spans = mergeSpans(spans, rainbow)
	}

	diagSpans := []ui.Span{}
	diagnostics := doc.Diagnostics()
	if m.editor.DiagnosticsHidden() {
		diagnostics = nil
	}

	for _, d := range diagnostics {
		if d.Range.To() < startChar || d.Range.From() > endChar {
			continue
		}

		end := d.Range.To()
		if end == d.Range.From() {
			end++
		}

		diagSpans = append(diagSpans, ui.Span{Start: d.Range.From(), End: end, Style: m.diagStyle(d.Severity), Layer: ui.LayerDiagnostic})
	}

	spans = mergeSpans(spans, diagSpans)

	var searchSpans []ui.Span
	for _, r := range ranges {
		for _, match := range m.editor.SearchMatches(doc, r[0], r[1]) {
			searchSpans = append(searchSpans, ui.Span{Start: match[0], End: match[1], Style: m.theme.SearchMatch, Layer: ui.LayerSearch})
		}
	}

	spans = mergeSpans(spans, searchSpans)

	selSpans := make([]ui.Span, 0, 2*sel.Len())
	for i, r := range sel.Ranges() {
		isPrimary := i == sel.PrimaryIndex()
		if !r.IsEmpty() {
			style := m.theme.Selection
			if isPrimary {
				style = style.Patch(m.theme.SelectionPrimary)
			}

			selSpans = append(selSpans, ui.Span{Start: r.From(), End: r.To(), Style: style, Layer: ui.LayerSelection})
		}

		cursor := r.Cursor(text)
		style := m.theme.Cursor
		if isPrimary && focused {
			style = m.theme.CursorPrimary
		}

		selSpans = append(selSpans, ui.Span{Start: cursor, End: cursor + 1, Style: style, Layer: ui.LayerSelection})
	}

	return mergeSpans(spans, selSpans)
}

// mergeSpans merges two span lists sorted by Start into one sorted
// list. On an equal start the span of a comes first.
func mergeSpans(a, b []ui.Span) []ui.Span {
	out := make([]ui.Span, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		if j >= len(b) || (i < len(a) && a[i].Start <= b[j].Start) {
			out = append(out, a[i])
			i++
		} else {
			out = append(out, b[j])
			j++
		}
	}

	return out
}
