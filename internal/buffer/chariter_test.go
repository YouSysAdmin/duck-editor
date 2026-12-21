package buffer

import (
	"strings"
	"testing"
)

// TestCharIter walks a rope of several leaves with chars of every UTF-8
// width in both directions and compares with Char.
func TestCharIter(t *testing.T) {
	t.Parallel()

	r := NewRope(strings.Repeat("a\u00e9\u4e16\U0001f600\n", 3000))
	r.Insert(r.Len()/2, "\u0456x")
	n := r.Len()

	it := r.CharIter(0)
	for i := range n {
		ch, ok := it.Next()
		if !ok || ch != r.Char(i) || it.Pos() != i+1 {
			t.Fatalf("forward at %d: %q %v, want %q", i, ch, ok, r.Char(i))
		}
	}

	if _, ok := it.Next(); ok {
		t.Fatal("a char past the end")
	}

	for i := n - 1; i >= 0; i-- {
		ch, ok := it.Prev()
		if !ok || ch != r.Char(i) || it.Pos() != i {
			t.Fatalf("backward at %d: %q %v, want %q", i, ch, ok, r.Char(i))
		}
	}

	if _, ok := it.Prev(); ok {
		t.Fatal("a char before the start")
	}

	// Turning around inside a leaf and at any start position.
	for _, start := range []int{1, n / 3, n / 2, n - 1} {
		it := r.CharIter(start)
		a, _ := it.Next()
		b, _ := it.Prev()
		c, _ := it.Prev()
		if a != r.Char(start) || b != a || c != r.Char(start-1) {
			t.Fatalf("turn at %d: %q %q %q", start, a, b, c)
		}
	}

	if _, ok := NewRope("").CharIter(0).Next(); ok {
		t.Fatal("a char in an empty rope")
	}
}
