package edit

import "github.com/YouSysAdmin/duck-editor/internal/buffer"

// FindNthChar returns the gap index of the nth char matching pred from pos
// in the given direction.
func FindNthChar(n int, text buffer.Rope, pred func(rune) bool, pos int, dir Direction) (int, bool) {
	if n == 0 || pos < 0 || pos > text.Len() {
		return 0, false
	}

	// The char found lies behind the cursor going forward and at it
	// going backward.
	c := newCharCursor(text, pos, dir == Backward)
	for {
		ch, ok := c.next()
		if !ok {
			return 0, false
		}

		if !pred(ch) {
			continue
		}

		n--
		if n > 0 {
			continue
		}

		if dir == Forward {
			return c.it.Pos() - 1, true
		}

		return c.it.Pos(), true
	}
}
