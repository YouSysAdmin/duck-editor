//go:build cgo

package syntax

import (
	"cmp"
	"slices"
	"strings"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// captureRanges returns the byte ranges of all nodes captured under any
// of the names, merging quantified captures of one match into one range.
func (s *Syntax) captureRanges(ly *layer, names []string) [][2]int {
	q := ly.data.textobjects
	if q == nil || ly.tree == nil {
		return nil
	}

	var indexes []uint
	for _, name := range names {
		if idx, ok := q.CaptureIndexForName(name); ok {
			indexes = append(indexes, idx)
		}
	}

	if len(indexes) == 0 {
		return nil
	}

	var out [][2]int
	cursor := tree_sitter.NewQueryCursor()
	defer cursor.Close()
	matches := cursor.Matches(q, ly.tree.RootNode(), s.bytes())
	for {
		match := matches.Next()
		if match == nil {
			break
		}

		for _, idx := range indexes {
			nodes := match.NodesForCaptureIndex(idx)
			if len(nodes) == 0 {
				continue
			}

			start, end := int(nodes[0].StartByte()), int(nodes[0].EndByte())
			for _, n := range nodes[1:] {
				start = min(start, int(n.StartByte()))
				end = max(end, int(n.EndByte()))
			}

			out = append(out, [2]int{start, end})
		}
	}

	return out
}

// TextObject selects the smallest object of the given name around the
// cursor, such as "function" with kind inside or around.
func (s *Syntax) TextObject(text buffer.Rope, r edit.Range, kind edit.TextObjectKind, name string) (edit.Range, bool) {
	bytePos := text.CharToByte(r.Cursor(text))
	ly := s.textObjectLayer(bytePos)
	var best *[2]int
	for _, cr := range s.captureRanges(ly, []string{name + "." + kind.String()}) {
		if cr[0] > bytePos || bytePos >= cr[1] {
			continue
		}

		if best == nil || cr[1]-cr[0] < best[1]-best[0] {
			c := cr
			best = &c
		}
	}

	if best == nil || best[0] >= text.LenBytes() || best[1] > text.LenBytes() {
		return r, false
	}

	return edit.NewRange(text.ByteToChar(best[0]), text.ByteToChar(best[1])), true
}

// GotoTextObject moves to the next or previous object of the given name.
func (s *Syntax) GotoTextObject(text buffer.Rope, r edit.Range, name string, dir edit.Direction, count int) edit.Range {
	names := []string{name + ".movement", name + ".around", name + ".inside"}
	last := r
	for range count {
		bytePos := text.CharToByte(last.Cursor(text))
		ly := s.textObjectLayer(bytePos)
		var best *[2]int
		for _, cr := range s.captureRanges(ly, names) {
			if dir == edit.Forward {
				if cr[0] <= bytePos {
					continue
				}

				if best == nil || cr[0] < best[0] || (cr[0] == best[0] && cr[1] > best[1]) {
					c := cr
					best = &c
				}
			} else {
				if cr[1] >= bytePos {
					continue
				}

				if best == nil || cr[1] > best[1] || (cr[1] == best[1] && cr[0] < best[0]) {
					c := cr
					best = &c
				}
			}
		}

		if best == nil || best[0] >= text.LenBytes() || best[1] > text.LenBytes() {
			break
		}

		next := edit.NewRange(text.ByteToChar(best[0]), text.ByteToChar(best[1]))
		if next == last {
			break
		}

		last = next
	}

	return last
}

// Tag is a symbol definition found by the tags query.
type Tag struct {
	Kind  string
	Name  string
	Start int
	End   int
}

// tagKinds are the definition captures known in tags.scm.
var tagKinds = map[string]bool{
	"class": true, "constant": true, "enum": true, "field": true, "function": true,
	"interface": true, "macro": true, "module": true, "section": true, "struct": true, "type": true,
}

// Tags lists the symbol definitions of every layer in document order.
func (s *Syntax) Tags(text buffer.Rope) []Tag {
	var out []Tag
	src := s.bytes()
	var visit func(ly *layer)
	visit = func(ly *layer) {
		if ly.tree != nil && ly.data.tags != nil {
			q := ly.data.tags
			nameIdx, hasName := q.CaptureIndexForName("name")
			names := q.CaptureNames()
			cursor := tree_sitter.NewQueryCursor()
			matches := cursor.Matches(q, ly.tree.RootNode(), src)
			for match := matches.Next(); match != nil; match = matches.Next() {
				kind := ""
				var def, name [2]int
				hasDef, gotName := false, false
				for _, c := range match.Captures {
					capture := names[c.Index]
					if k, ok := strings.CutPrefix(capture, "definition."); ok && tagKinds[k] {
						kind = k
						def = [2]int{int(c.Node.StartByte()), int(c.Node.EndByte())}
						hasDef = true
					} else if hasName && c.Index == uint32(nameIdx) {
						name = [2]int{int(c.Node.StartByte()), int(c.Node.EndByte())}
						gotName = true
					}
				}

				if !hasDef {
					continue
				}

				if !gotName {
					name = def
				}

				out = append(out, Tag{
					Kind:  kind,
					Name:  string(src[name[0]:name[1]]),
					Start: text.ByteToChar(def[0]),
					End:   text.ByteToChar(def[1]),
				})
			}

			cursor.Close()
		}

		for _, child := range ly.children {
			visit(child)
		}
	}
	visit(s.root)
	slices.SortStableFunc(out, func(a, b Tag) int { return cmp.Compare(a.Start, b.Start) })

	return out
}
