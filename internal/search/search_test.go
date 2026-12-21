package search

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/YouSysAdmin/duck-editor/internal/walk"
)

// TestText reports one match per line with char offsets that count a
// CRLF ending and chars wider than a byte.
func TestText(t *testing.T) {
	t.Parallel()

	got := Text([]byte("foo\r\n  bar foo foo\n\u00f1 foo\nnone\n"), "a.txt", regexp.MustCompile("foo"))
	want := []Match{
		{Rel: "a.txt", Line: 0, Start: 0, End: 3, Text: "foo"},
		{Rel: "a.txt", Line: 1, Start: 11, End: 14, Text: "bar foo foo"},
		{Rel: "a.txt", Line: 2, Start: 21, End: 24, Text: "\u00f1 foo"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	if got := Text([]byte("foo\x00foo"), "bin", regexp.MustCompile("foo")); got != nil {
		t.Errorf("binary data matched: %+v", got)
	}
}

func TestFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, text := range map[string]string{"a.txt": "one\nneedle\n", "sub/b.txt": "needle needle\n", "big.txt": "needle and much more text\n"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var files []string
	err := Files(context.Background(), dir, walk.Options{}, Query{Pattern: "needle", MaxFileSize: 20}, func(m Match) bool {
		files = append(files, filepath.ToSlash(m.Rel))

		return true
	})
	slices.Sort(files)
	if err != nil || !slices.Equal(files, []string{"a.txt", "sub/b.txt"}) {
		t.Errorf("got %q, %v", files, err)
	}

	count := 0
	_ = Files(context.Background(), dir, walk.Options{}, Query{Pattern: "needle"}, func(Match) bool {
		count++

		return false
	})
	if count != 1 {
		t.Errorf("the search went on after fn returned false, %d matches", count)
	}

	if err := Files(context.Background(), dir, walk.Options{}, Query{Pattern: "("}, func(Match) bool { return true }); err == nil {
		t.Error("a broken pattern gave no error")
	}
}
