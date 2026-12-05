package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// openTree shows the file tree of dir with the focus and lists it.
func openTree(t *testing.T, e *Editor, dir string) *FileTree {
	t.Helper()

	e.feedJobs(t, ":tree "+dir+"<ret>")
	if !e.FileTreeFocused() {
		t.Fatal("file tree not focused")
	}

	return e.FileTree
}

// treeNames lists the shown rows indented by depth.
func treeNames(tr *FileTree) []string {
	var out []string
	for _, r := range tr.Rows() {
		out = append(out, strings.Repeat(" ", r.Depth)+r.Name)
	}

	return out
}

// selectedRow is the path of the selected row relative to dir.
func selectedRow(t *testing.T, tr *FileTree, dir string) string {
	t.Helper()

	rel, err := filepath.Rel(dir, tr.selectedPath())
	if err != nil {
		t.Fatal(err)
	}

	return rel
}

// TestFileTreeExpandAndOpen expands a directory in place, directories
// first, collapses it and opens a file, which takes the focus.
func TestFileTreeExpandAndOpen(t *testing.T) {
	t.Parallel()

	dir := explorerTree(t, "src/a.go", "src/deep/b.go", "z.txt")
	e := newTestEditor(t, "#[x|]#")
	tr := openTree(t, e, dir)
	if got := treeNames(tr); !slices.Equal(got, []string{"src", "z.txt"}) {
		t.Fatalf("rows %q", got)
	}

	e.feedJobs(t, "l")
	if got := treeNames(tr); !slices.Equal(got, []string{"src", " deep", " a.go", "z.txt"}) {
		t.Fatalf("expanded %q", got)
	}

	// l on an expanded directory steps into it, h goes back to it and
	// folds it.
	e.feedJobs(t, "lh")
	if selectedRow(t, tr, dir) != "src" {
		t.Fatalf("after lh %q", selectedRow(t, tr, dir))
	}

	e.feedJobs(t, "h")
	if got := treeNames(tr); !slices.Equal(got, []string{"src", "z.txt"}) {
		t.Fatalf("collapsed %q", got)
	}

	e.feedJobs(t, "ljj<ret>")
	if e.Doc().Path() != filepath.Join(dir, "src", "a.go") || e.FileTreeFocused() || !e.FileTreeVisible() {
		t.Fatalf("opened %q focused %v", e.Doc().Path(), e.FileTreeFocused())
	}
}

// TestFileTreeLayoutAndFocus moves the views beside the panel and the
// focus between them, space E hides a focused panel.
func TestFileTreeLayoutAndFocus(t *testing.T) {
	t.Parallel()

	dir := explorerTree(t, "a.txt")
	e := newTestEditor(t, "#[x|]#")
	openTree(t, e, dir)
	w := e.Config.Editor.FileTree.Width
	if a := e.View().Area; a.X != w+1 || a.W != 80-w-1 || e.FileTree.Area.W != w {
		t.Fatalf("view %+v tree %+v", a, e.FileTree.Area)
	}

	e.feed(t, "<C-w>l")
	if e.FileTreeFocused() {
		t.Fatal("C-w l kept the panel focused")
	}

	e.feed(t, "<C-w>h")
	if !e.FileTreeFocused() {
		t.Fatal("C-w h did not focus the panel")
	}

	// Keys the panel does not bind but normal mode starts a sequence
	// with work, others reach nothing.
	e.feed(t, "x")
	if e.Doc().Text().String() != "x" {
		t.Fatalf("x reached the buffer %q", e.Doc().Text().String())
	}

	e.feed(t, ":")
	if e.Prompt == nil {
		t.Fatal(": did not open the command line")
	}

	e.feed(t, "<esc><space>E")
	if e.FileTreeVisible() || e.View().Area.X != 0 || e.View().Area.W != 80 {
		t.Fatalf("hidden panel, view %+v", e.View().Area)
	}

	e.feedJobs(t, "<space>E")
	if !e.FileTreeFocused() {
		t.Fatal("space E did not show the panel")
	}
}

// TestFileTreeFollowsBuffer expands the directories down to the file of
// the focused buffer and selects it.
func TestFileTreeFollowsBuffer(t *testing.T) {
	t.Parallel()

	dir := explorerTree(t, "a/b/c.txt", "d.txt")
	e := newTestEditor(t, "#[x|]#")
	openTree(t, e, dir)
	if _, err := e.Open(filepath.Join(dir, "a", "b", "c.txt"), ActionReplace); err != nil {
		t.Fatal(err)
	}

	runJobs(e)
	if got := selectedRow(t, e.FileTree, dir); got != filepath.Join("a", "b", "c.txt") {
		t.Fatalf("selected %q rows %q", got, treeNames(e.FileTree))
	}
}

// TestFileTreeFileOperations copies, renames and deletes from the panel,
// which stays open and selects the result.
func TestFileTreeFileOperations(t *testing.T) {
	t.Parallel()

	dir := explorerTree(t, "a.txt", "sub/")
	e := newTestEditor(t, "#[x|]#")
	tr := openTree(t, e, dir)
	e.feedJobs(t, "j")
	if selectedRow(t, tr, dir) != "a.txt" {
		t.Fatalf("selected %q", selectedRow(t, tr, dir))
	}

	e.feedJobs(t, "c<C-u>sub/b.txt<ret>")
	if _, err := os.Stat(filepath.Join(dir, "sub", "b.txt")); err != nil {
		t.Fatal(err)
	}

	if !e.FileTreeFocused() || selectedRow(t, tr, dir) != filepath.Join("sub", "b.txt") {
		t.Fatalf("after copy focused %v selected %q", e.FileTreeFocused(), selectedRow(t, tr, dir))
	}

	// A new entry goes into the directory of the selected file.
	e.feedJobs(t, "anew.txt<ret>")
	if _, err := os.Stat(filepath.Join(dir, "sub", "new.txt")); err != nil {
		t.Fatal(err)
	}

	if selectedRow(t, tr, dir) != filepath.Join("sub", "new.txt") {
		t.Fatalf("after create selected %q", selectedRow(t, tr, dir))
	}

	e.feedJobs(t, "r<C-u>renamed.txt<ret>")
	if _, err := os.Stat(filepath.Join(dir, "sub", "renamed.txt")); err != nil {
		t.Fatal(err)
	}

	if selectedRow(t, tr, dir) != filepath.Join("sub", "renamed.txt") || slices.Contains(treeNames(tr), " new.txt") {
		t.Fatalf("after rename selected %q rows %q", selectedRow(t, tr, dir), treeNames(tr))
	}

	e.feedJobs(t, "dn")
	if _, err := os.Stat(filepath.Join(dir, "sub", "renamed.txt")); err != nil {
		t.Fatal("declined delete removed the file")
	}

	e.feedJobs(t, "dy")
	if _, err := os.Stat(filepath.Join(dir, "sub", "renamed.txt")); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}

	if slices.Contains(treeNames(tr), " renamed.txt") {
		t.Fatalf("rows %q", treeNames(tr))
	}
}

// TestFileTreeMouse focuses the panel on a click, expands a clicked
// directory and opens a file clicked a second time.
func TestFileTreeMouse(t *testing.T) {
	t.Parallel()

	dir := explorerTree(t, "src/a.go")
	e := newTestEditor(t, "#[x|]#")
	e.Config.Editor.Mouse = true
	tr := openTree(t, e, dir)
	e.feed(t, "<C-w>l")
	click := func(row int) {
		e.HandleMouse(MouseEvent{X: 2, Y: tr.Area.Y + 1 + row, Button: MouseLeft, Kind: MousePress})
		runJobs(e)
	}

	click(0)
	if !e.FileTreeFocused() || !slices.Equal(treeNames(tr), []string{"src", " a.go"}) {
		t.Fatalf("focused %v rows %q", e.FileTreeFocused(), treeNames(tr))
	}

	click(1)
	if e.Doc().Path() == filepath.Join(dir, "src", "a.go") {
		t.Fatal("a first click opened the file")
	}

	click(1)
	if e.Doc().Path() != filepath.Join(dir, "src", "a.go") {
		t.Fatalf("doc %q", e.Doc().Path())
	}
}

// TestFileTreeRestore shows the tree of the last session again with its
// directories expanded.
func TestFileTreeRestore(t *testing.T) {
	t.Parallel()

	dir := explorerTree(t, "a/b/c.txt", "d.txt")
	state := t.TempDir()
	e := newTestEditor(t, "#[x|]#")
	e.SetStateDir(state)
	tr := openTree(t, e, dir)
	for range 3 {
		e.feedJobs(t, "l")
	}

	if got := treeNames(tr); !slices.Equal(got, []string{"a", " b", "  c.txt", "d.txt"}) {
		t.Fatalf("rows %q", got)
	}

	e.SaveSession()

	next := newTestEditor(t, "#[x|]#")
	next.SetStateDir(state)
	if !next.RestoreFileTree() {
		t.Fatal("tree not restored")
	}

	runJobs(next)
	if got := treeNames(next.FileTree); !slices.Equal(got, []string{"a", " b", "  c.txt", "d.txt"}) || next.FileTreeFocused() {
		t.Fatalf("restored rows %q focused %v", got, next.FileTreeFocused())
	}
}
