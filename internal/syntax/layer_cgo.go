//go:build cgo

package syntax

import (
	"fmt"
	"slices"
	"unsafe"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

// layer is one parsed language region: the root document or an injection.
type layer struct {
	data     *langData
	parser   *tree_sitter.Parser
	tree     *tree_sitter.Tree
	ranges   []tree_sitter.Range
	depth    int
	children []*layer

	// pattern is the injection pattern that made the layer, it orders
	// layers over the same text.
	pattern uint

	// dirty marks a layer whose ranges were touched by an edit.
	dirty bool
}

func (ly *layer) close() {
	for _, c := range ly.children {
		c.close()
	}

	if ly.tree != nil {
		ly.tree.Close()
	}

	ly.parser.Close()
	ly.data.release()
}

// intersects reports whether the layer covers any byte of [start, end].
// A child layer lies inside its parent, so a miss skips its subtree too.
func (ly *layer) intersects(start, end int) bool {
	if ly.ranges == nil {
		return true
	}

	for _, r := range ly.ranges {
		if int(r.StartByte) <= end && start <= int(r.EndByte) {
			return true
		}
	}

	return false
}

func (ly *layer) containsByte(b int) bool {
	if ly.ranges == nil {
		return true
	}

	for _, r := range ly.ranges {
		if int(r.StartByte) <= b && b <= int(r.EndByte) {
			return true
		}
	}

	return false
}

// newLayer makes an unparsed layer. It takes over the use of data its
// caller acquired, which the close of the layer gives back.
func (s *Syntax) newLayer(data *langData, ranges []tree_sitter.Range, depth int) (*layer, error) {
	parser := tree_sitter.NewParser()
	if err := parser.SetLanguage(data.grammar); err != nil {
		parser.Close()
		data.release()

		return nil, fmt.Errorf("grammar %s: %w", data.lang.Grammar, err)
	}

	if ranges != nil {
		if err := parser.SetIncludedRanges(ranges); err != nil {
			parser.Close()
			data.release()

			return nil, err
		}
	}

	return &layer{data: data, parser: parser, ranges: ranges, depth: depth}, nil
}

func (s *Syntax) readFn() func(int, tree_sitter.Point) []byte {
	text := s.text

	return func(offset int, _ tree_sitter.Point) []byte {
		chunk, start := text.ChunkAtByte(offset)
		if chunk == "" {
			return nil
		}

		rest := chunk[offset-start:]

		return unsafe.Slice(unsafe.StringData(rest), len(rest))
	}
}

func (s *Syntax) parseLayer(ly *layer, old *tree_sitter.Tree) {
	if ly.ranges != nil {
		// Ranges may have shifted since the parser was configured.
		_ = ly.parser.SetIncludedRanges(ly.ranges)
	}

	tree := ly.parser.ParseWithOptions(s.readFn(), old, nil)
	if old != nil {
		old.Close()
	}

	ly.tree = tree
}

// patchBytes keeps the byte copy of the text current through edits, a
// copy of the whole rope on every keystroke costs more on large files.
func (s *Syntax) patchBytes(edits []tree_sitter.InputEdit) {
	if !s.bytesValid {
		return
	}

	for _, e := range edits {
		from := s.text.ByteToChar(int(e.StartByte))
		to := s.text.ByteToChar(int(e.NewEndByte))
		s.textBytes = slices.Replace(s.textBytes, int(e.StartByte), int(e.OldEndByte), []byte(s.text.Slice(from, to))...)
	}
}

func (s *Syntax) bytes() []byte {
	if !s.bytesValid {
		s.textBytes = []byte(s.text.String())
		s.bytesValid = true
	}

	return s.textBytes
}

// reparse parses a layer again from its edited tree and returns the
// byte ranges whose syntax changed. ok is false without an old tree to
// compare with.
func (s *Syntax) reparse(ly *layer) ([]tree_sitter.Range, bool) {
	old := ly.tree
	if ly.ranges != nil {
		_ = ly.parser.SetIncludedRanges(ly.ranges)
	}

	ly.tree = ly.parser.ParseWithOptions(s.readFn(), old, nil)
	if old == nil {
		return nil, false
	}

	defer old.Close()

	if ly.tree == nil {
		return nil, false
	}

	return ly.tree.ChangedRanges(old), true
}

// layerFor returns the deepest layer covering the byte range.
func (s *Syntax) layerFor(startByte, endByte int) *layer {
	best := s.root
	var walk func(ly *layer)
	walk = func(ly *layer) {
		for _, c := range ly.children {
			if c.containsByte(startByte) && c.containsByte(endByte) && c.tree != nil {
				best = c
				walk(c)
			}
		}
	}
	walk(s.root)

	return best
}

// textObjectLayer is the deepest layer at a byte that has a textobjects
// query. An injected comment or string has none, objects around it come
// from the code it sits in.
func (s *Syntax) textObjectLayer(b int) *layer {
	best := s.root
	var walk func(ly *layer)
	walk = func(ly *layer) {
		for _, c := range ly.children {
			if c.containsByte(b) && c.tree != nil {
				if c.data.textobjects != nil {
					best = c
				}

				walk(c)
			}
		}
	}
	walk(s.root)

	return best
}
