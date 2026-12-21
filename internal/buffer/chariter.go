package buffer

import "unicode/utf8"

// CharIter walks the chars of a rope in both directions from a position.
// It keeps the leaf it is in, so a step costs no tree descent and no
// decoding from the start of the leaf.
type CharIter struct {
	root  *node
	total int
	pos   int

	// leaf holds the chars start to start+chars, off is the byte offset
	// of pos in it. chars is -1 before the first step.
	leaf  string
	start int
	chars int
	off   int
}

// CharIter returns an iterator standing before the char at pos.
func (r Rope) CharIter(pos int) *CharIter {
	return &CharIter{root: r.root, total: r.Len(), pos: pos, chars: -1}
}

// Pos returns the index of the char Next returns.
func (it *CharIter) Pos() int {
	return it.pos
}

// Next returns the char at the position and steps over it.
func (it *CharIter) Next() (rune, bool) {
	if it.pos < 0 || it.pos >= it.total {
		return 0, false
	}

	if it.chars < 0 || it.pos < it.start || it.pos >= it.start+it.chars {
		it.seek(it.pos)
	}

	ch, size := utf8.DecodeRuneInString(it.leaf[it.off:])
	it.off += size
	it.pos++

	return ch, true
}

// Prev steps back one char and returns it.
func (it *CharIter) Prev() (rune, bool) {
	if it.pos <= 0 || it.pos > it.total {
		return 0, false
	}

	it.pos--
	if it.chars < 0 || it.pos < it.start || it.pos >= it.start+it.chars {
		it.seek(it.pos)
		ch, _ := utf8.DecodeRuneInString(it.leaf[it.off:])

		return ch, true
	}

	ch, size := utf8.DecodeLastRuneInString(it.leaf[:it.off])
	it.off -= size

	return ch, true
}

// seek loads the leaf holding the char at pos and points off at it.
func (it *CharIter) seek(pos int) {
	n, i, start := it.root, pos, 0
	for !n.isLeaf() {
		if i < n.left.chars {
			n = n.left
		} else {
			i -= n.left.chars
			start += n.left.chars
			n = n.right
		}
	}

	it.leaf, it.start, it.chars = n.text, start, n.chars
	it.off = n.charToByte(i)
}
