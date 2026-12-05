package editor

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/YouSysAdmin/duck-editor/internal/host"
	"github.com/YouSysAdmin/duck-editor/internal/keymap"
	"github.com/YouSysAdmin/duck-editor/internal/splits"
	"github.com/YouSysAdmin/duck-editor/internal/vcs"
)

// FileTree is the panel beside the views that shows the workspace as a
// tree. Directories expand in place and are listed in the background.
type FileTree struct {
	host host.Host
	root *treeNode

	// Area is the screen area of the panel, set by the layout.
	Area Rect

	visible bool
	rows    []TreeRow

	// selected and offset index rows, offset is the first row shown.
	selected int
	offset   int

	marks   map[string]bool
	showAll bool

	// reveal is a path to select once the directories holding it are
	// listed.
	reveal string

	// followed is the file the tree last selected for the focused buffer.
	followed string

	// restore holds directories of the last session to expand once they
	// are listed.
	restore map[string]bool

	hasGit func() bool
}

// treeNode is a file or directory of the tree.
type treeNode struct {
	path   string
	name   string
	link   string
	dir    bool
	status rune

	expanded bool
	loaded   bool
	loading  bool

	// gen numbers the listings, an older one arriving late is dropped.
	gen      int
	children []*treeNode
}

// TreeRow is one shown line of the file tree.
type TreeRow struct {
	Path     string
	Name     string
	Note     string
	Depth    int
	Dir      bool
	Expanded bool
	Loading  bool
	Marked   bool

	// Status is the git state, a kind of vcs.FileStatus or zero.
	Status rune
}

// Rows returns the shown lines of the tree.
func (t *FileTree) Rows() []TreeRow {
	return t.rows
}

// Selected returns the index of the selected row.
func (t *FileTree) Selected() int {
	return t.selected
}

// Offset returns the index of the first row shown.
func (t *FileTree) Offset() int {
	return t.offset
}

// RootName names the root directory of the tree.
func (t *FileTree) RootName() string {
	return filepath.Base(t.root.path)
}

// Root returns the root directory of the tree.
func (t *FileTree) Root() string {
	return t.root.path
}

// FileTreeVisible reports whether the file tree panel is shown.
func (e *Editor) FileTreeVisible() bool {
	return e.FileTree != nil && e.FileTree.visible
}

// FileTreeFocused reports whether the file tree panel takes the keys.
func (e *Editor) FileTreeFocused() bool {
	return e.FileTreeVisible() && e.treeFocus
}

// newFileTree makes a tree of root on the workspace host.
func newFileTree(h host.Host, root string) *FileTree {
	t := &FileTree{host: h, root: &treeNode{path: filepath.Clean(root), name: filepath.Base(root), dir: true, expanded: true}, marks: map[string]bool{}, restore: map[string]bool{}}
	t.hasGit = sync.OnceValue(func() bool {
		_, err := h.LookPath("git")

		return err == nil
	})

	return t
}

// showFileTree shows the panel, made on the workspace root the first
// time, and gives it the focus when focus is set.
func (e *Editor) showFileTree(focus bool) {
	if e.FileTree == nil || e.FileTree.host.Name() != e.Host.Name() {
		e.FileTree = newFileTree(e.Host, e.workspaceRoot())
	}

	t := e.FileTree
	t.visible = true
	e.treeFocus = focus
	e.layout()
	if !t.root.loaded {
		t.load(e, t.root)
	}

	t.follow(e, true)
}

// ShowFileTree shows the file tree panel without giving it the focus.
func (e *Editor) ShowFileTree() {
	e.showFileTree(false)
}

// hideFileTree hides the panel, the tree stays as it was for the next
// time.
func (e *Editor) hideFileTree() {
	if e.FileTree == nil {
		return
	}

	e.FileTree.visible = false
	e.treeFocus = false
	e.layout()
	e.EnsureCursorInView()
}

// toggleFileTree shows the panel with the focus, focuses a panel shown
// without it, and hides a focused one.
func toggleFileTree(cx *Context) {
	e := cx.Editor
	switch {
	case e.FileTreeFocused():
		e.hideFileTree()
	case e.FileTreeVisible():
		e.treeFocus = true
	default:
		e.showFileTree(true)
	}
}

// fileTreeWidth is the width of the panel for a screen width columns
// wide, at most half of it.
func (e *Editor) fileTreeWidth(width int) int {
	return max(min(e.Config.Editor.FileTree.Width, width/2), 0)
}

// splitFileTree takes the panel and its border off area and returns
// what is left for the views.
func (e *Editor) splitFileTree(area Rect) Rect {
	if !e.FileTreeVisible() {
		return area
	}

	w := e.fileTreeWidth(area.W)
	if w < 2 {
		e.FileTree.Area = Rect{}

		return area
	}

	t := e.FileTree
	if e.Config.Editor.FileTree.Side == "right" {
		t.Area = Rect{X: area.X + area.W - w, Y: area.Y, W: w, H: area.H}

		return Rect{X: area.X, Y: area.Y, W: area.W - w - 1, H: area.H}
	}

	t.Area = Rect{X: area.X, Y: area.Y, W: w, H: area.H}

	return Rect{X: area.X + w + 1, Y: area.Y, W: area.W - w - 1, H: area.H}
}

// FileTreeBorder is the column between the panel and the views, false
// without a panel.
func (e *Editor) FileTreeBorder() (Rect, bool) {
	if !e.FileTreeVisible() || e.FileTree.Area.W == 0 {
		return Rect{}, false
	}

	a := e.FileTree.Area
	if e.Config.Editor.FileTree.Side == "right" {
		return Rect{X: a.X - 1, Y: a.Y, W: 1, H: a.H}, true
	}

	return Rect{X: a.X + a.W, Y: a.Y, W: 1, H: a.H}, true
}

// listHeight is the number of rows the panel shows below its title.
func (t *FileTree) listHeight() int {
	return max(t.Area.H-1, 1)
}

// load lists a directory of the tree in the background, then the git
// state of its entries.
func (t *FileTree) load(e *Editor, n *treeNode) {
	n.gen++
	n.loading = true
	gen, h, dir := n.gen, t.host, n.path
	opts := walkOptions(e)
	if t.showAll {
		opts = unfiltered(opts)
	}

	git, hasGit := !e.vcsDisabled, t.hasGit
	t.rebuild()
	e.queueJob(context.Background(), func(ctx context.Context, emit func(JobResult)) {
		items, err := listDir(h, dir, opts, false)
		emit(func(e *Editor) {
			if n.gen != gen {
				return
			}

			n.loading = false
			if err != nil {
				e.SetError("%v", err)
				t.rebuild()

				return
			}

			n.setChildren(items)
			for _, c := range n.children {
				if t.restore[c.path] {
					delete(t.restore, c.path)
					c.expanded = true
					t.load(e, c)
				}
			}

			t.rebuild()
			t.revealPending(e)
		})

		if err != nil || !git || !vcs.InRepository(h, dir) || !hasGit() {
			return
		}

		kinds, err := vcs.DirStatus(ctx, h, dir)
		if err != nil || len(kinds) == 0 {
			return
		}

		emit(func(*Editor) {
			if n.gen != gen {
				return
			}

			for _, c := range n.children {
				c.status = kinds[c.name]
			}

			t.rebuild()
		})
	})
}

// setChildren replaces the entries of a directory with a listing, the
// entries listed before keep their state.
func (n *treeNode) setChildren(items []PickerItem) {
	old := map[string]*treeNode{}
	for _, c := range n.children {
		old[c.path] = c
	}

	children := make([]*treeNode, 0, len(items))
	for _, item := range items {
		if item.Label == "../" {
			continue
		}

		// A node listed before stays, a listing of it may be on its way.
		if prev, ok := old[item.Path]; ok && prev.dir == item.Dir {
			prev.link = item.Note
			children = append(children, prev)

			continue
		}

		children = append(children, &treeNode{path: item.Path, name: strings.TrimSuffix(item.Label, "/"), dir: item.Dir, link: item.Note})
	}

	n.children = children
	n.loaded = true
}

// rebuild lays the expanded part of the tree out in rows, the selected
// path stays selected.
func (t *FileTree) rebuild() {
	sel := t.selectedPath()
	t.rows = t.rows[:0]
	var walk func(n *treeNode, depth int)
	walk = func(n *treeNode, depth int) {
		for _, c := range n.children {
			t.rows = append(t.rows, TreeRow{
				Path: c.path, Name: c.name, Note: c.link, Depth: depth, Dir: c.dir,
				Expanded: c.expanded, Loading: c.loading, Marked: t.marks[c.path], Status: c.status,
			})
			if c.dir && c.expanded {
				walk(c, depth+1)
			}
		}
	}
	walk(t.root, 0)
	if sel == "" || !t.selectPath(sel) {
		t.selected = min(t.selected, max(len(t.rows)-1, 0))
	}

	t.ensureVisible()
}

// selectedPath is the path of the selected row, empty without rows.
func (t *FileTree) selectedPath() string {
	if t.selected < 0 || t.selected >= len(t.rows) {
		return ""
	}

	return t.rows[t.selected].Path
}

// selectPath selects the row of path and reports whether there is one.
func (t *FileTree) selectPath(path string) bool {
	i := slices.IndexFunc(t.rows, func(r TreeRow) bool { return r.Path == path })
	if i < 0 {
		return false
	}

	t.selected = i
	t.ensureVisible()

	return true
}

// ensureVisible scrolls the selected row into the panel.
func (t *FileTree) ensureVisible() {
	h := t.listHeight()
	t.offset = min(t.offset, max(len(t.rows)-h, 0), t.selected)
	if t.selected >= t.offset+h {
		t.offset = t.selected - h + 1
	}

	t.offset = max(t.offset, 0)
}

// move moves the selection by n rows, clamped to the rows.
func (t *FileTree) move(n int) {
	if len(t.rows) == 0 {
		return
	}

	t.selected = max(min(t.selected+n, len(t.rows)-1), 0)
	t.ensureVisible()
}

// node finds the node of path, nil when it is not in the loaded tree.
func (t *FileTree) node(path string) *treeNode {
	rel, ok := RelativeTo(t.root.path, path)
	if !ok {
		return nil
	}

	n := t.root
	if rel == "." {
		return n
	}

	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		i := slices.IndexFunc(n.children, func(c *treeNode) bool { return c.name == part })
		if i < 0 {
			return nil
		}

		n = n.children[i]
	}

	return n
}

// selectedNode is the node of the selected row.
func (t *FileTree) selectedNode() *treeNode {
	return t.node(t.selectedPath())
}

// expand shows the entries of a directory, listing it the first time.
func (t *FileTree) expand(e *Editor, n *treeNode) {
	n.expanded = true
	if !n.loaded && !n.loading {
		t.load(e, n)

		return
	}

	t.rebuild()
}

// revealPath expands the directories down to path and selects it once
// they are listed. A path outside the root is ignored.
func (t *FileTree) revealPath(e *Editor, path string) {
	if _, ok := RelativeTo(t.root.path, path); !ok || path == t.root.path {
		return
	}

	t.reveal = path
	t.revealPending(e)
}

// revealPending goes on with a pending reveal: it expands the next
// directory on the way, or selects the path when it is shown.
func (t *FileTree) revealPending(e *Editor) {
	if t.reveal == "" {
		return
	}

	rel, _ := RelativeTo(t.root.path, t.reveal)
	n := t.root
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if !n.loaded {
			if !n.loading {
				t.load(e, n)
			}

			return
		}

		if !n.expanded {
			n.expanded = true
			t.rebuild()
		}

		i := slices.IndexFunc(n.children, func(c *treeNode) bool { return c.name == part })
		if i < 0 {
			// A directory listed again may bring the entry.
			if !n.loading {
				t.reveal = ""
			}

			return
		}

		n = n.children[i]
	}

	t.reveal = ""
	t.rebuild()
	t.selectPath(n.path)
}

// follow selects the file of the focused buffer when the option asks
// for it, or always when force is set.
func (t *FileTree) follow(e *Editor, force bool) {
	if !t.visible || (!force && !e.Config.Editor.FileTree.FollowCurrentFile) {
		return
	}

	doc := e.Doc()
	path := doc.Path()
	if path == "" || e.hostOf(doc).Name() != t.host.Name() || (path == t.followed && !force) {
		return
	}

	t.followed = path
	t.revealPath(e, e.absPath(path))
}

// refresh lists the root and every expanded directory again.
func (t *FileTree) refresh(e *Editor) {
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		if n.loaded {
			t.load(e, n)
		}

		for _, c := range n.children {
			if c.dir && c.expanded {
				walk(c)
			}
		}
	}
	walk(t.root)
}

// written lists the directory of a document just written again, when
// the tree shows it, for a new entry or its git state.
func (t *FileTree) written(e *Editor, doc *Document) {
	if e.hostOf(doc).Name() != t.host.Name() {
		return
	}

	if n := t.node(filepath.Dir(e.absPath(doc.Path()))); n != nil && n.loaded {
		t.load(e, n)
	}
}

// targets are the paths a file operation acts on: the marked entries,
// or the selected one.
func (t *FileTree) targets() []string {
	if len(t.marks) > 0 {
		paths := make([]string, 0, len(t.marks))
		for _, r := range t.rows {
			if t.marks[r.Path] {
				paths = append(paths, r.Path)
			}
		}

		for p := range t.marks {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}

		return paths
	}

	if p := t.selectedPath(); p != "" {
		return []string{p}
	}

	return nil
}

// targetDir is the directory a new entry goes into: the selected
// directory, or the one holding the selected file.
func (t *FileTree) targetDir() string {
	n := t.selectedNode()
	switch {
	case n == nil:
		return t.root.path
	case n.dir:
		return n.path
	}

	return filepath.Dir(n.path)
}

// fileOps changes files of the tree, which lists the changed
// directories again and selects the result.
func (t *FileTree) fileOps() *fileOps {
	return &fileOps{
		host:    t.host,
		dir:     t.targetDir,
		targets: t.targets,
		finish: func(e *Editor, sel string, err error) {
			if err == nil {
				clear(t.marks)
			}

			t.refresh(e)
			if sel != "" {
				t.revealPath(e, sel)
			}
		},
	}
}

// open opens the selected file in the focused view, or a split, and
// gives that view the focus. A directory expands or collapses.
func (t *FileTree) open(cx *Context, action PickerAction) {
	e := cx.Editor
	n := t.selectedNode()
	switch {
	case n == nil:
		return
	case n.dir && action == PickerOpen:
		if n.expanded {
			n.expanded = false
			t.rebuild()
		} else {
			t.expand(e, n)
		}

		return
	case n.dir:
		return
	}

	e.treeFocus = false
	openItem(cx, PickerItem{Path: n.path, Line: -1}, action)
	t.followed = e.Doc().Path()
}

// collapse folds the selected directory, or selects the parent of an
// entry whose directory is folded already.
func (t *FileTree) collapse() {
	n := t.selectedNode()
	if n == nil {
		return
	}

	if n.dir && n.expanded {
		n.expanded = false
		t.rebuild()

		return
	}

	if parent := filepath.Dir(n.path); parent != t.root.path {
		t.selectPath(parent)
	}
}

// collapseAll folds every directory.
func (t *FileTree) collapseAll() {
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		for _, c := range n.children {
			if c.dir {
				c.expanded = false
				walk(c)
			}
		}
	}
	walk(t.root)
	t.rebuild()
}

// handleKey runs the file tree action bound to key. A key bound to
// nothing here that starts a key sequence in normal mode, and the keys
// that follow it, act as in normal mode.
func (t *FileTree) handleKey(cx *Context, key keymap.Key) {
	e := cx.Editor
	if len(e.Keymaps.Pending()) > 0 {
		e.commandMode(cx, key)

		return
	}

	action, bound := e.Keymaps.Action(keymap.FileTree, key)
	if !bound {
		if next, ok := e.Keymaps.Map(keymap.Normal).Search([]keymap.Key{key}); ok && (next.Node != nil || next.Command == "command_mode") {
			e.commandMode(cx, key)
		}

		return
	}

	t.runAction(cx, action)
}

// runAction runs a file tree action.
func (t *FileTree) runAction(cx *Context, action string) {
	e := cx.Editor
	switch action {
	case "tree_next":
		t.move(1)
	case "tree_prev":
		t.move(-1)
	case "tree_page_down":
		t.move(t.listHeight())
	case "tree_page_up":
		t.move(-t.listHeight())
	case "tree_first":
		t.move(-len(t.rows))
	case "tree_last":
		t.move(len(t.rows))
	case "tree_open":
		t.open(cx, PickerOpen)
	case "tree_open_hsplit":
		t.open(cx, PickerHSplit)
	case "tree_open_vsplit":
		t.open(cx, PickerVSplit)
	case "tree_expand":
		n := t.selectedNode()
		switch {
		case n == nil:
		case !n.dir:
			t.open(cx, PickerOpen)
		case n.expanded && len(n.children) > 0:
			t.move(1)
		default:
			t.expand(e, n)
		}
	case "tree_collapse":
		t.collapse()
	case "tree_collapse_all":
		t.collapseAll()
	case "tree_create":
		t.fileOps().askCreate(cx, "")
	case "tree_rename":
		t.fileOps().askMove(cx, false)
	case "tree_copy":
		t.fileOps().askMove(cx, true)
	case "tree_remove":
		t.fileOps().confirmDelete(cx)
	case "tree_toggle_mark":
		if p := t.selectedPath(); p != "" {
			if t.marks[p] {
				delete(t.marks, p)
			} else {
				t.marks[p] = true
			}

			t.rebuild()
			t.move(1)
		}
	case "tree_toggle_all":
		t.showAll = !t.showAll
		t.refresh(e)
	case "tree_refresh":
		t.refresh(e)
	case "tree_reveal":
		t.follow(e, true)
	case "tree_explorer":
		openExplorer(e, t.targetDir(), t.selectedPath(), false, t.showAll)
	case "tree_unfocus":
		e.treeFocus = false
	case "tree_close":
		e.hideFileTree()
	case "tree_key_help":
		e.openKeyHelp()
	}
}

func init() {
	register("toggle_file_tree", "Show the file tree with the focus, focus it, or hide it when focused", toggleFileTree)
	register("focus_file_tree", "Show the file tree and give it the focus", func(cx *Context) {
		cx.Editor.showFileTree(true)
	})
	register("reveal_in_file_tree", "Show the file tree with the file of the buffer selected", func(cx *Context) {
		cx.Editor.showFileTree(true)
	})
	typedCommands = append(typedCommands, typedCommand{
		names: []string{"tree", "file-tree"},
		doc:   "Show or hide the file tree, :tree DIR shows the tree of DIR",
		run: func(cx *Context, args []string) error {
			e := cx.Editor
			if len(args) == 0 {
				toggleFileTree(cx)

				return nil
			}

			dir := e.absPath(args[0])
			if !isDir(e.Host, dir) {
				return cmdError(args[0] + " is not a directory")
			}

			e.FileTree = newFileTree(e.Host, dir)
			e.showFileTree(true)

			return nil
		},
	})
}

// fileTreeViewSide is the direction from the panel to the views.
func (e *Editor) fileTreeViewSide() splits.Direction {
	if e.Config.Editor.FileTree.Side == "right" {
		return splits.DirLeft
	}

	return splits.DirRight
}

// contains reports whether the point lies on the panel.
func (t *FileTree) contains(x, y int) bool {
	a := t.Area

	return x >= a.X && x < a.X+a.W && y >= a.Y && y < a.Y+a.H
}

// handleMouse focuses the panel on a click and selects the row under
// it. A click on a directory expands or collapses it, a click on the
// selected file opens it. The wheel scrolls the rows.
func (t *FileTree) handleMouse(cx *Context, ev MouseEvent) {
	e := cx.Editor
	switch {
	case ev.Button == MouseWheelUp || ev.Button == MouseWheelDown:
		step := max(e.Config.Editor.ScrollLines, 1)
		if ev.Button == MouseWheelUp {
			step = -step
		}

		t.offset = max(min(t.offset+step, len(t.rows)-t.listHeight()), 0)
		t.selected = max(min(t.selected, t.offset+t.listHeight()-1), t.offset)
	case ev.Kind == MousePress && ev.Button == MouseLeft:
		e.treeFocus = true
		row := t.offset + ev.Y - t.Area.Y - 1
		if ev.Y == t.Area.Y || row >= len(t.rows) {
			return
		}

		again := row == t.selected
		t.selected = row
		if t.rows[row].Dir || again {
			t.open(cx, PickerOpen)
		}
	}
}
