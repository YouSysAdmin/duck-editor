package buffer

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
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

// BenchmarkGraphemeStepLongLine steps over a char in the middle of one
// long line, the way a cursor motion does.
func BenchmarkGraphemeStepLongLine(b *testing.B) {
	r := NewRope(strings.Repeat("lorem ipsum ", 20000))
	mid := r.Len() / 2

	b.ReportAllocs()
	for b.Loop() {
		r.PrevGraphemeBoundary(r.NextGraphemeBoundary(mid))
	}
}

// TestGraphemeStepMatchesSegmenter compares the boundary helpers with a
// walk over the clusters of the whole text.
func TestGraphemeStepMatchesSegmenter(t *testing.T) {
	t.Parallel()

	text := "ab\r\ncd\u0301e\n\u0301x\U0001f468\u200d\U0001f469 y\u0600z\r\r\n\n"
	r := NewRope(text)
	bounds := []int{0}
	for g := range Graphemes(text) {
		bounds = append(bounds, bounds[len(bounds)-1]+utf8.RuneCountInString(g))
	}

	for pos := range r.Len() + 1 {
		i, _ := slices.BinarySearch(bounds, pos)
		if pos > 0 {
			if got := r.PrevGraphemeBoundary(pos); got != bounds[i-1] {
				t.Errorf("before %d: got %d, want %d", pos, got, bounds[i-1])
			}
		}

		if pos < r.Len() {
			want := bounds[i]
			if want == pos {
				want = bounds[i+1]
			}

			if got := r.NextGraphemeBoundary(pos); got != want {
				t.Errorf("after %d: got %d, want %d", pos, got, want)
			}
		}
	}
}
