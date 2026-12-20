//go:build cgo

package syntax

import (
	"cmp"
	"slices"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// byteSpan is the bytes lo to hi of the text, both included.
type byteSpan struct{ lo, hi int }

// mergeSpans sorts spans and joins the ones that touch.
func mergeSpans(spans []byteSpan) []byteSpan {
	slices.SortFunc(spans, func(a, b byteSpan) int { return cmp.Compare(a.lo, b.lo) })
	var out []byteSpan
	for _, sp := range spans {
		if n := len(out); n > 0 && sp.lo <= out[n-1].hi {
			out[n-1].hi = max(out[n-1].hi, sp.hi)

			continue
		}

		out = append(out, sp)
	}

	return out
}

// applyEdits shifts the trees and ranges of a layer subtree and marks
// layers touched by an edit as dirty.
func (ly *layer) applyEdits(edits []tree_sitter.InputEdit) {
	if ly.tree != nil {
		for i := range edits {
			ly.tree.Edit(&edits[i])
		}
	}

	for i := range ly.ranges {
		r := &ly.ranges[i]
		for _, e := range edits {
			if e.StartByte <= r.EndByte && e.OldEndByte >= r.StartByte {
				ly.dirty = true
			}

			r.StartByte, r.StartPoint = shiftPos(r.StartByte, r.StartPoint, e, true)
			r.EndByte, r.EndPoint = shiftPos(r.EndByte, r.EndPoint, e, false)
		}
	}

	for _, c := range ly.children {
		c.applyEdits(edits)
	}
}

// shiftPos maps a byte offset and its point through an edit. Offsets
// inside the edited span snap to its start or new end.
func shiftPos(b uint, p tree_sitter.Point, e tree_sitter.InputEdit, isStart bool) (uint, tree_sitter.Point) {
	switch {
	case b < e.StartByte:
		return b, p
	case b >= e.OldEndByte:
		if p.Row == e.OldEndPosition.Row {
			p.Column = p.Column - e.OldEndPosition.Column + e.NewEndPosition.Column
		}

		p.Row = p.Row - e.OldEndPosition.Row + e.NewEndPosition.Row

		return b - e.OldEndByte + e.NewEndByte, p
	case isStart:
		return e.StartByte, e.StartPosition
	default:
		return e.NewEndByte, e.NewEndPosition
	}
}

func rangesEqual(a, b []tree_sitter.Range) bool {
	return slices.EqualFunc(a, b, func(x, y tree_sitter.Range) bool {
		return x.StartByte == y.StartByte && x.EndByte == y.EndByte
	})
}

// inputEdits converts a changeset into tree-sitter edits, in order and
// each in the coordinates the earlier ones left, see makeEdit.
func inputEdits(oldText, newText buffer.Rope, changes *edit.ChangeSet) []tree_sitter.InputEdit {
	var edits []tree_sitter.InputEdit
	oldPos := 0
	newPos := 0
	ops := changes.Ops()
	for i := 0; i < len(ops); i++ {
		op := ops[i]
		switch op.Kind {
		case edit.OpRetain:
			oldPos += op.N
			newPos += op.N
		case edit.OpDelete:
			edits = append(edits, makeEdit(oldText, newText, oldPos, oldPos+op.N, newPos, newPos))
			oldPos += op.N
		case edit.OpInsert:
			oldEnd := oldPos
			if i+1 < len(ops) && ops[i+1].Kind == edit.OpDelete {
				oldEnd = oldPos + ops[i+1].N
				i++
			}

			edits = append(edits, makeEdit(oldText, newText, oldPos, oldEnd, newPos, newPos+op.N))
			oldPos = oldEnd
			newPos += op.N
		}
	}

	return edits
}

// makeEdit describes one change for tree-sitter, which applies edits in
// sequence: the start is where the text before it already took the
// earlier edits, the new end is in the new text.
func makeEdit(oldText, newText buffer.Rope, oldStart, oldEnd, newStart, newEnd int) tree_sitter.InputEdit {
	startByte := uint(newText.CharToByte(newStart))
	start := point(newText, newStart)
	removedFrom, removedTo := point(oldText, oldStart), point(oldText, oldEnd)
	removed := uint(oldText.CharToByte(oldEnd) - oldText.CharToByte(oldStart))
	oldEndPos := tree_sitter.Point{Row: start.Row + removedTo.Row - removedFrom.Row, Column: removedTo.Column}
	if removedTo.Row == removedFrom.Row {
		oldEndPos.Column = start.Column + removed
	}

	return tree_sitter.InputEdit{
		StartByte:      startByte,
		OldEndByte:     startByte + removed,
		NewEndByte:     uint(newText.CharToByte(newEnd)),
		StartPosition:  start,
		OldEndPosition: oldEndPos,
		NewEndPosition: point(newText, newEnd),
	}
}

func point(text buffer.Rope, charIdx int) tree_sitter.Point {
	line := text.CharToLine(charIdx)

	return tree_sitter.Point{
		Row:    uint(line),
		Column: uint(text.CharToByte(charIdx) - text.LineToByte(line)),
	}
}
