//go:build cgo

package syntax

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
)

// Highlight is one styled byte range with the capture scope that
// produced it. Ranges are ordered so that later entries take precedence.
type Highlight struct {
	Start int
	End   int
	Scope string
}

// Highlights returns the captures of all layers intersecting the byte
// range, ordered so that painting them in sequence gives nested, deeper
// and later patterns precedence.
func (s *Syntax) Highlights(startByte, endByte int) []Highlight {
	// tree-sitter reads an end of zero as the end of the file.
	if startByte >= endByte {
		return nil
	}

	type entry struct {
		Highlight
		depth   int
		pattern uint
	}
	var out []entry
	text := s.bytes()

	var visit func(ly *layer)
	visit = func(ly *layer) {
		if !ly.intersects(startByte, endByte) {
			return
		}

		if ly.tree != nil && ly.data.highlights != nil {
			s.cursor.SetByteRange(uint(startByte), uint(endByte))
			captures := s.cursor.Captures(ly.data.highlights, ly.tree.RootNode(), text)
			for {
				match, idx := captures.Next()
				if match == nil {
					break
				}

				capture := match.Captures[idx]
				// Captures named with a leading underscore only feed predicates.
				if strings.HasPrefix(ly.data.highlightNames[capture.Index], "_") {
					continue
				}

				out = append(out, entry{
					Start:   int(capture.Node.StartByte()),
					End:     int(capture.Node.EndByte()),
					Scope:   ly.data.highlightNames[capture.Index],
					depth:   ly.depth,
					pattern: match.PatternIndex,
				})
			}
		}

		for _, c := range ly.children {
			visit(c)
		}
	}
	visit(s.root)

	slices.SortStableFunc(out, func(a, b entry) int {
		return cmp.Or(
			cmp.Compare(a.Start, b.Start),
			cmp.Compare(b.End, a.End),
			cmp.Compare(a.depth, b.depth),
			cmp.Compare(a.pattern, b.pattern),
		)
	})

	result := make([]Highlight, len(out))
	for i, e := range out {
		result[i] = e.Highlight
	}

	return result
}

// HighlightNamesAt returns the highlight scopes applied at pos, outer
// first.
func (s *Syntax) HighlightNamesAt(text buffer.Rope, pos int) []string {
	b := text.CharToByte(pos)
	var out []string
	for _, h := range s.Highlights(b, b+1) {
		if h.Start <= b && b < h.End {
			out = append(out, h.Scope)
		}
	}

	return out
}

// RainbowBrackets returns the bracket tokens captured by rainbows.scm
// within the byte range with their nesting depth as the scope
// "rainbow.<depth>", depth counting from zero at the outermost bracket
// pair. The scopes around the range intersect it, so the depth is right
// without looking at the rest of the file.
func (s *Syntax) RainbowBrackets(startByte, endByte int) []Highlight {
	if startByte >= endByte {
		return nil
	}

	var out []Highlight
	src := s.bytes()
	var visit func(ly *layer, baseDepth int)
	visit = func(ly *layer, baseDepth int) {
		if !ly.intersects(startByte, endByte) {
			return
		}

		if ly.tree != nil && ly.data.rainbows != nil {
			q := ly.data.rainbows
			names := q.CaptureNames()
			type span struct{ start, end int }
			var scopes []span
			var brackets []span
			cursor := tree_sitter.NewQueryCursor()
			cursor.SetByteRange(uint(startByte), uint(endByte))
			matches := cursor.Matches(q, ly.tree.RootNode(), src)
			for match := matches.Next(); match != nil; match = matches.Next() {
				for _, c := range match.Captures {
					sp := span{int(c.Node.StartByte()), int(c.Node.EndByte())}
					switch names[c.Index] {
					case "rainbow.scope":
						scopes = append(scopes, sp)
					case "rainbow.bracket":
						brackets = append(brackets, sp)
					}
				}
			}

			cursor.Close()
			slices.SortFunc(scopes, func(a, b span) int {
				return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
			})
			slices.SortFunc(brackets, func(a, b span) int { return cmp.Compare(a.start, b.start) })
			// Walk scopes and brackets together keeping a stack of the open
			// scopes, the depth of a bracket is the number of scopes that
			// contain it minus its own.
			var stack []span
			si := 0
			seen := map[span]bool{}
			for _, b := range brackets {
				if seen[b] {
					continue
				}

				seen[b] = true
				for si < len(scopes) && scopes[si].start <= b.start {
					// Scopes that closed before this one opens leave the stack.
					for len(stack) > 0 && stack[len(stack)-1].end <= scopes[si].start {
						stack = stack[:len(stack)-1]
					}

					stack = append(stack, scopes[si])
					si++
				}

				for len(stack) > 0 && stack[len(stack)-1].end <= b.start {
					stack = stack[:len(stack)-1]
				}

				depth := max(baseDepth+len(stack)-1, 0)
				out = append(out, Highlight{Start: b.start, End: b.end, Scope: "rainbow." + strconv.Itoa(depth)})
			}
		}

		for _, child := range ly.children {
			visit(child, baseDepth)
		}
	}
	visit(s.root, 0)
	slices.SortFunc(out, func(a, b Highlight) int { return cmp.Compare(a.Start, b.Start) })

	return out
}
