//go:build cgo

package syntax

import (
	tree_sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// MatchingBracket finds the bracket matching the one at pos using the
// syntax tree. With fuzzy set, a cursor inside a pair resolves to the
// closing bracket of the enclosing pair.
func (s *Syntax) MatchingBracket(text buffer.Rope, pos int, fuzzy bool) (int, bool) {
	if pos >= text.Len() {
		return 0, false
	}

	if !fuzzy && !edit.IsValidPair(text.Char(pos)) {
		return 0, false
	}

	bytePos := uint(text.CharToByte(pos))
	ly := s.layerFor(int(bytePos), int(bytePos))
	if ly.tree == nil {
		return 0, false
	}

	root := ly.tree.RootNode()
	node := root.DescendantForByteRange(bytePos, bytePos)
	if node == nil {
		return 0, false
	}

	asChar := func(n *tree_sitter.Node) (int, rune, bool) {
		if n == nil || n.EndByte()-n.StartByte() != 1 {
			return 0, 0, false
		}

		p := text.ByteToChar(int(n.StartByte()))

		return p, text.Char(p), true
	}

	const matchLimit = 16
	findPairEnd := func(n *tree_sitter.Node, startChar, endChar rune, forward bool) (int, bool) {
		depth := 0
		for i := 0; n != nil && i < matchLimit; i++ {
			if p, c, ok := asChar(n); ok {
				switch c {
				case endChar:
					if depth == 0 {
						return p, true
					}

					depth--
				case startChar:
					depth++
				}
			}

			if forward {
				n = n.NextSibling()
			} else {
				n = n.PrevSibling()
			}
		}

		return 0, false
	}

	for {
		if node.IsNamed() && node.ChildCount() >= 2 {
			first := node.Child(0)
			last := node.Child(node.ChildCount() - 1)
			if sp, oc, ok1 := asChar(first); ok1 {
				if ep, cc, ok2 := asChar(last); ok2 && edit.IsPair(oc, cc) && sp <= pos && pos <= ep {
					if ep == pos {
						return sp, true
					}

					if fuzzy || sp == pos {
						return ep, true
					}
				}
			}
		}

		if _, c, ok := asChar(node); ok {
			if o, cl := edit.GetPair(c); cl == c && edit.IsPair(o, c) {
				if p, found := findPairEnd(node.PrevSibling(), c, o, false); found {
					return p, true
				}
			}

			if o, cl := edit.GetPair(c); o == c && edit.IsPair(c, cl) {
				if p, found := findPairEnd(node.NextSibling(), c, cl, true); found {
					return p, true
				}
			}
		}

		if fuzzy {
			sib := node.NextSibling()
			for i := 0; sib != nil && i < matchLimit; i++ {
				if _, c, ok := asChar(sib); ok {
					if o, cl := edit.GetPair(c); cl == c && edit.IsPair(o, c) {
						if _, found := findPairEnd(sib.PrevSibling(), c, o, false); found {
							return text.ByteToChar(int(sib.StartByte())), true
						}
					}
				}

				sib = sib.NextSibling()
			}
		} else if node.IsNamed() {
			break
		}

		parent := node.Parent()
		if parent == nil {
			break
		}

		node = parent
	}

	leaf := root.NamedDescendantForByteRange(bytePos, bytePos+1)
	if leaf == nil || leaf.ChildCount() != 0 {
		return 0, false
	}

	nodeStart := text.ByteToChar(int(leaf.StartByte()))
	nodeEnd := text.ByteToChar(int(leaf.EndByte()))
	sub := buffer.NewRope(text.Slice(nodeStart, nodeEnd))
	if p, ok := edit.FindMatchingBracketPlaintext(sub, pos-nodeStart); ok {
		return p + nodeStart, true
	}

	return 0, false
}

// nodeForRange returns the smallest node covering a char range, nil
// when the layer has no tree.
func (s *Syntax) nodeForRange(text buffer.Rope, r edit.Range) *tree_sitter.Node {
	from := text.CharToByte(r.From())
	to := text.CharToByte(r.To())
	ly := s.layerFor(from, to)
	if ly.tree == nil {
		return nil
	}

	return ly.tree.RootNode().DescendantForByteRange(uint(from), uint(to))
}

func nodeRange(text buffer.Rope, n *tree_sitter.Node, dir edit.Direction) edit.Range {
	from := text.ByteToChar(int(n.StartByte()))
	to := text.ByteToChar(int(n.EndByte()))

	return edit.NewRange(from, to).WithDirection(dir)
}

// ExpandSelection grows every range to the parent syntax node.
func (s *Syntax) ExpandSelection(text buffer.Rope, sel edit.Selection) edit.Selection {
	return sel.Transform(func(r edit.Range) edit.Range {
		node := s.nodeForRange(text, r)
		if node == nil {
			return r
		}

		from := uint(text.CharToByte(r.From()))
		to := uint(text.CharToByte(r.To()))
		for node.StartByte() == from && node.EndByte() == to {
			parent := node.Parent()
			if parent == nil {
				break
			}

			node = parent
		}

		return nodeRange(text, node, r.Direction())
	})
}

// ShrinkSelection moves every range to the first child node.
func (s *Syntax) ShrinkSelection(text buffer.Rope, sel edit.Selection) edit.Selection {
	return sel.Transform(func(r edit.Range) edit.Range {
		node := s.nodeForRange(text, r)
		if node == nil {
			return r
		}

		if child := node.Child(0); child != nil {
			node = child
		}

		return nodeRange(text, node, r.Direction())
	})
}

// SelectSibling moves every range to the next or previous sibling node,
// climbing to the parent when there is none.
func (s *Syntax) SelectSibling(text buffer.Rope, sel edit.Selection, dir edit.Direction) edit.Selection {
	return sel.Transform(func(r edit.Range) edit.Range {
		node := s.nodeForRange(text, r)
		if node == nil {
			return r
		}

		cur := node
		for {
			var sib *tree_sitter.Node
			if dir == edit.Forward {
				sib = cur.NextSibling()
			} else {
				sib = cur.PrevSibling()
			}

			if sib != nil {
				cur = sib

				break
			}

			parent := cur.Parent()
			if parent == nil {
				break
			}

			cur = parent
		}

		return nodeRange(text, cur, dir)
	})
}

// SelectAllSiblings replaces every range with the named children of its
// parent node.
func (s *Syntax) SelectAllSiblings(text buffer.Rope, sel edit.Selection) edit.Selection {
	return sel.TransformIter(func(r edit.Range) []edit.Range {
		node := s.nodeForRange(text, r)
		if node == nil {
			return []edit.Range{r}
		}

		parent := node.Parent()
		for parent != nil && parent.ChildCount() <= 1 {
			parent = parent.Parent()
		}

		if parent == nil {
			return []edit.Range{r}
		}

		return namedChildren(text, parent, r)
	})
}

// SelectAllChildren replaces every range with the named children of its
// node.
func (s *Syntax) SelectAllChildren(text buffer.Rope, sel edit.Selection) edit.Selection {
	return sel.TransformIter(func(r edit.Range) []edit.Range {
		node := s.nodeForRange(text, r)
		if node == nil {
			return []edit.Range{r}
		}

		return namedChildren(text, node, r)
	})
}

func namedChildren(text buffer.Rope, node *tree_sitter.Node, r edit.Range) []edit.Range {
	cursor := node.Walk()
	defer cursor.Close()
	out := []edit.Range{}
	for _, child := range node.NamedChildren(cursor) {
		out = append(out, nodeRange(text, &child, r.Direction()))
	}

	if len(out) == 0 {
		return []edit.Range{r}
	}

	return out
}

// MoveParentNodeEnd moves to the end or start of the enclosing node.
func (s *Syntax) MoveParentNodeEnd(text buffer.Rope, sel edit.Selection, dir edit.Direction, extend bool) edit.Selection {
	return sel.Transform(func(r edit.Range) edit.Range {
		from := text.CharToByte(r.From())
		to := text.CharToByte(r.To())
		ly := s.layerFor(from, to)
		if ly.tree == nil {
			return r
		}

		node := ly.tree.RootNode().NamedDescendantForByteRange(uint(from), uint(to))
		if node == nil {
			return r
		}

		var endHead int
		if dir == edit.Forward {
			endHead = text.ByteToChar(int(node.EndByte()))
		} else {
			endHead = text.ByteToChar(int(node.StartByte()))
			if endHead == r.Cursor(text) {
				start := node.StartByte()
				for node.StartByte() >= start || !node.IsNamed() {
					parent := node.Parent()
					if parent == nil {
						break
					}

					node = parent
				}

				endHead = text.ByteToChar(int(node.StartByte()))
			}
		}

		if !extend {
			// A node ending at the end of the text leaves no char after it.
			endHead = min(endHead, max(text.Len()-1, 0))
			end := min(endHead+1, text.Len())
			if r.Direction() == edit.Forward {
				return edit.NewRange(endHead, end)
			}

			return edit.NewRange(end, endHead)
		}

		if endHead >= r.Anchor {
			endHead++
		}

		return edit.NewRange(r.Anchor, min(endHead, text.Len()))
	})
}
