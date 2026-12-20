//go:build cgo

package syntax

import (
	"fmt"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// Scopes lists the node kinds from the node at pos up to the root.
func (s *Syntax) Scopes(text buffer.Rope, pos int) []string {
	b := text.CharToByte(pos)
	ly := s.layerFor(b, b)
	if ly == nil || ly.tree == nil {
		return nil
	}

	node := ly.tree.RootNode().DescendantForByteRange(uint(b), uint(b))
	var out []string
	for node != nil {
		out = append(out, node.Kind())
		node = node.Parent()
	}

	return out
}

// Subtree returns the S-expression of the smallest node covering r.
func (s *Syntax) Subtree(text buffer.Rope, r edit.Range) string {
	node := s.nodeForRange(text, r)
	if node == nil {
		return ""
	}

	return node.ToSexp()
}

// Layers describes the parsed layers: language and depth, root first.
func (s *Syntax) Layers() []string {
	var out []string
	var visit func(ly *layer)
	visit = func(ly *layer) {
		out = append(out, fmt.Sprintf("%s%s (%d ranges)", strings.Repeat("  ", ly.depth), ly.data.lang.Name, len(ly.ranges)))
		for _, child := range ly.children {
			visit(child)
		}
	}
	visit(s.root)

	return out
}
