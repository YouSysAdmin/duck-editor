package editor

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/YouSysAdmin/duck-editor/internal/host"
	"github.com/YouSysAdmin/duck-editor/internal/keymap"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
	"github.com/YouSysAdmin/duck-editor/internal/vcs"
	"github.com/YouSysAdmin/duck-editor/internal/walk"
)

// explorer lists one directory in a picker and moves between
// directories without closing it. Listings load in the background.
type explorer struct {
	picker *Picker
	host   host.Host

	// dir is the directory listed or being listed, listed the one the
	// items come from, empty before the first listing arrives.
	dir    string
	listed string

	// asRoot lists through sudo and opens and changes entries as root.
	asRoot bool

	// selectNext is the path to select once the listing arrives, else
	// the entry selected when the explorer was there last.
	selectNext string

	// hasGit tells whether git is installed on the host, looked up once
	// by the first listing that needs it.
	hasGit func() bool
}

// fileExplorer lists a directory, directories first. Picking a directory
// lists it, picking a file opens the file. A directory only root may read
// is listed through sudo after asking.
func fileExplorer(cx *Context, dir string) {
	openExplorer(cx.Editor, dir, "", false, false)
}

// openExplorer opens the explorer on dir with from selected. all lists
// the entries the file-picker options hide.
func openExplorer(e *Editor, dir, from string, asRoot, all bool) *explorer {
	h := e.Host
	x := &explorer{host: h, asRoot: asRoot}
	x.hasGit = gitOn(h)
	p := NewPicker("", nil, func(cx *Context, item PickerItem, action PickerAction) { x.pick(cx, item, action) })
	p.explorer = x
	p.Paths = true
	p.multi = true
	p.showAll = all
	p.onClose = x.remember
	p.recursive = x.recursive
	p.relist = func(cx *Context) {
		item, _ := p.Selected()
		x.selectNext = item.Path
		x.reload(cx.Editor)
	}
	x.picker = p
	x.goTo(e, dir, from)

	return x
}

// spotKey names a directory of a host among the remembered selections.
func spotKey(h host.Host, dir string) string {
	return h.Name() + "\n" + dir
}

// remember keeps the entry selected in the listed directory without a
// filter, the explorer selects it when it comes back there.
func (x *explorer) remember(e *Editor) {
	item, ok := x.picker.Selected()
	if x.listed == "" || !ok || item.Label == "../" || len(x.picker.query) > 0 {
		return
	}

	if e.explorerSpots == nil {
		e.explorerSpots = map[string]string{}
	}

	e.explorerSpots[spotKey(x.host, x.listed)] = item.Path
}

// goTo lists dir with an empty filter and selects from.
func (x *explorer) goTo(e *Editor, dir, from string) {
	p := x.picker
	p.query, p.cursor = nil, 0
	x.dir = filepath.Clean(dir)
	x.selectNext = from
	x.reload(e)
}

// reload lists the directory again, the filter stays.
func (x *explorer) reload(e *Editor) {
	p := x.picker
	p.Title = x.title(e)
	p.load = x.loader(e, x.dir)
	e.openPicker(p)
}

// title names the listed directory relative to the working directory.
func (x *explorer) title(e *Editor) string {
	rel := x.dir
	if r, ok := RelativeTo(e.WorkingDir(), x.dir); ok {
		rel = r
	}

	// The working directory itself is named, a dot says nothing.
	if rel == "." {
		rel = filepath.Base(x.dir)
	}

	title := "Explorer " + rel
	if x.asRoot {
		title += " as root"
	}

	if x.picker.showAll {
		title += " (all)"
	}

	return title
}

// loader lists dir in the background, then marks the entries git sees
// changed.
func (x *explorer) loader(e *Editor, dir string) func(ctx context.Context, gen int, emit func(JobResult)) {
	p, h, asRoot := x.picker, x.host, x.asRoot
	opts := walkOptions(e)
	if p.showAll {
		opts = unfiltered(opts)
	}

	git, hasGit := !e.vcsDisabled && !asRoot, x.hasGit

	return func(ctx context.Context, gen int, emit func(JobResult)) {
		items, listErr := listDir(h, dir, opts, asRoot)
		if ctx.Err() != nil {
			return
		}

		emit(func(e *Editor) {
			if p.generation != gen {
				return
			}

			if listErr != nil {
				x.failed(e, dir, listErr)

				return
			}

			x.listed = dir
			p.SetItems(items)
			// A filter typed while loading keeps its best match.
			if len(p.query) == 0 {
				p.selectPath(cmp.Or(x.selectNext, e.explorerSpots[spotKey(h, dir)]))
			}

			x.selectNext = ""
		})

		if listErr != nil || !git {
			return
		}

		kinds := dirStatus(ctx, h, dir, hasGit)
		if len(kinds) == 0 {
			return
		}

		emit(func(e *Editor) {
			if p.generation != gen {
				return
			}

			for i, item := range p.items {
				if item.Label != "../" {
					p.items[i].Status = kinds[strings.TrimSuffix(item.Label, "/")]
				}
			}
		})
	}
}

// gitOn returns a check for git on the host that looks it up once.
func gitOn(h host.Host) func() bool {
	return sync.OnceValue(func() bool {
		_, err := h.LookPath("git")

		return err == nil
	})
}

// dirStatus returns the git state of the entries of dir by name, nil
// outside a repository or on a host without git.
func dirStatus(ctx context.Context, h host.Host, dir string, hasGit func() bool) map[string]rune {
	if !vcs.InRepository(h, dir) || !hasGit() {
		return nil
	}

	kinds, err := vcs.DirStatus(ctx, h, dir)
	if err != nil {
		return nil
	}

	return kinds
}

// listDir lists the entries of dir as picker items, directories first,
// leaving out what opts hide.
func listDir(h host.Host, dir string, opts walk.Options, asRoot bool) ([]PickerItem, error) {
	var entries []host.DirEntry
	var err error
	if asRoot {
		entries, err = sudoList(h, dir)
	} else {
		entries, err = h.ReadDir(dir)
	}

	if err != nil {
		return nil, err
	}

	filter := walk.NewDirFilter(dir, opts, dirSource(h))
	entries = slices.DeleteFunc(entries, func(entry host.DirEntry) bool { return filter.Skip(entry.Name, entry.IsDir()) })
	// Listings come sorted by name, directories go first.
	slices.SortStableFunc(entries, func(a, b host.DirEntry) int {
		switch {
		case a.IsDir() == b.IsDir():
			return 0
		case a.IsDir():
			return -1
		}

		return 1
	})

	items := make([]PickerItem, 0, len(entries)+1)
	if filepath.Dir(dir) != dir {
		items = append(items, PickerItem{Label: "../", Path: filepath.Dir(dir), Line: -1, Dir: true})
	}

	for _, entry := range entries {
		name := entry.Name
		if entry.IsDir() {
			name += "/"
		}

		item := PickerItem{Label: name, Path: filepath.Join(dir, entry.Name), Line: -1, Dir: entry.IsDir()}
		if entry.Link != "" {
			item.Note = "-> " + entry.Link
		}

		items = append(items, item)
	}

	return items, nil
}

// failed handles a directory that could not be listed: the explorer
// goes back to the directory it showed, or closes when it showed none.
// A permission error offers to list it as root, the explorer stays open
// while it asks.
func (x *explorer) failed(e *Editor, dir string, err error) {
	if errors.Is(err, fs.ErrPermission) && !x.asRoot {
		if x.listed == "" {
			e.closePicker()
		} else {
			x.goTo(e, x.listed, dir)
		}

		all := x.picker.showAll
		retry := func(e *Editor) error {
			return e.withSudo(x.host, func(e *Editor) error {
				openExplorer(e, dir, "", true, all)

				return nil
			})
		}
		e.offerSudo(&Context{Editor: e}, err, dir, retry)

		return
	}

	if x.listed == "" {
		e.closePicker()
		e.SetError("%v", err)

		return
	}

	x.goTo(e, x.listed, "")
	e.SetError("%v", err)
}

// pick opens a picked entry, a directory is listed in place.
func (x *explorer) pick(cx *Context, item PickerItem, action PickerAction) {
	e := cx.Editor
	switch {
	case item.Label == "../":
		x.goTo(e, item.Path, x.listed)
	case item.Dir:
		x.goTo(e, item.Path, "")
	case x.asRoot:
		if err := e.sudoOpenPath(x.host, item.Path); err != nil {
			e.SetError("%v", err)
		}
	default:
		openItem(cx, item, action)
	}
}

// explorerHints are the picker actions the hint row of the explorer
// names, in the order shown.
var explorerHints = []struct{ action, label string }{
	{"picker_create", "new"},
	{"picker_rename", "rename"},
	{"picker_copy", "copy"},
	{"picker_remove", "delete"},
	{"picker_toggle_mark", "mark"},
	{"picker_key_help", "keys"},
	{"picker_parent", "up"},
	{"picker_toggle_all", "all"},
	{"picker_toggle_recursive", "files"},
}

// PickerHints lists the main keys of the open explorer with what they
// do, nil for other pickers. Each action shows its first binding,
// unbound actions are left out.
func (e *Editor) PickerHints() []ui.KeyHint {
	p := e.Picker
	if p == nil || p.explorer == nil {
		return nil
	}

	keys := e.Keymaps.Map(keymap.Picker).Bindings()
	hints := make([]ui.KeyHint, 0, len(explorerHints))
	for _, h := range explorerHints {
		bound := keys[h.action]
		if len(bound) == 0 {
			continue
		}

		label := h.label
		if h.action == "picker_rename" && len(p.marks) > 0 {
			label = "move"
		}

		hints = append(hints, ui.KeyHint{Key: bound[0], Label: label})
	}

	return hints
}

// up lists the parent directory with the current one selected.
func (x *explorer) up(e *Editor) {
	if parent := filepath.Dir(x.dir); parent != x.dir {
		x.goTo(e, parent, x.dir)
	}
}

// handleAction runs the picker actions the explorer gives a meaning of
// its own and reports whether it took the action.
func (x *explorer) handleAction(cx *Context, action string) bool {
	p, e := x.picker, cx.Editor
	item, selected := p.Selected()
	switch action {
	case "picker_parent":
		x.up(e)
	case "picker_descend":
		p.accept(cx, PickerOpen)
	case "picker_delete_char_backward":
		if len(p.query) > 0 {
			return false
		}

		x.up(e)
	case "picker_complete":
		if len(p.query) == 0 || !selected || !item.Dir {
			return false
		}

		x.goTo(e, item.Path, "")
	case "picker_accept":
		if selected || len(p.query) == 0 || p.Loading || len(p.marks) > 0 {
			return false
		}

		x.createFromQuery(cx)
	case "picker_remove":
		x.fileOps().confirmDelete(cx)
	case "picker_create":
		x.fileOps().askCreate(cx, string(p.query))
	case "picker_rename":
		x.fileOps().askMove(cx, false)
	case "picker_copy":
		x.fileOps().askMove(cx, true)
	default:
		return false
	}

	return true
}

// slash takes a slash typed at the end of the filter as a step into the
// directory the filter names: an entry of that name or one starting with
// it, / for the root, ~ for home, .. for the parent. While a listing is
// still loading the name is taken as is. It reports whether it moved.
func (x *explorer) slash(cx *Context) bool {
	p, e := x.picker, cx.Editor
	if p.cursor != len(p.query) {
		return false
	}

	seg := string(p.query)
	var target, from string
	switch seg {
	case "":
		target = string(filepath.Separator)
	case ".":
		target = x.dir
	case "..":
		target, from = filepath.Dir(x.dir), x.dir
	case "~":
		home, err := x.host.Home()
		if err != nil {
			return false
		}

		target = home
	default:
		target = x.childDir(seg)
		if target == "" && p.Loading {
			target = filepath.Join(x.dir, seg)
		}
	}

	if target == "" {
		return false
	}

	x.goTo(e, target, from)

	return true
}

// childDir finds the listed directory named seg, or the selected one
// whose name starts with seg, ignoring case when seg is lower case.
func (x *explorer) childDir(seg string) string {
	p := x.picker
	for _, item := range p.items {
		if item.Dir && item.Label == seg+"/" {
			return item.Path
		}
	}

	item, ok := p.Selected()
	if !ok || !item.Dir || item.Label == "../" {
		return ""
	}

	name := item.Label
	if !strings.ContainsFunc(seg, unicode.IsUpper) {
		name = strings.ToLower(name)
	}

	if strings.HasPrefix(name, seg) {
		return item.Path
	}

	return ""
}

// recursive replaces the explorer with the file picker over everything
// below its directory, the filter stays.
func (x *explorer) recursive(cx *Context) {
	query := slices.Clone(x.picker.query)
	cx.Editor.closePicker()
	if fp := filePicker(cx, x.dir); fp != nil {
		fp.query, fp.cursor = query, len(query)
		fp.filter()
	}
}

// childOf names the entry of dir that holds path, path itself when it
// lies elsewhere.
func childOf(dir, path string) string {
	rel, ok := RelativeTo(dir, path)
	if !ok || rel == "." {
		return path
	}

	first, _, _ := strings.Cut(rel, string(filepath.Separator))

	return filepath.Join(dir, first)
}

// targets are the paths an operation acts on: the marked entries, or
// the selected one.
func (x *explorer) targets() []string {
	p := x.picker
	if len(p.marks) > 0 {
		paths := make([]string, len(p.marks))
		for i, m := range p.marks {
			paths[i] = m.Path
		}

		return paths
	}

	if item, ok := p.Selected(); ok && item.Label != "../" {
		return []string{item.Path}
	}

	return nil
}

// fileOps changes files of the explorer, which stays open and lists its
// directory again after a change.
func (x *explorer) fileOps() *fileOps {
	return &fileOps{
		host:    x.host,
		asRoot:  x.asRoot,
		dir:     func() string { return x.dir },
		targets: x.targets,
		start:   func(*Editor) { x.picker.Loading = true },
		finish: func(e *Editor, sel string, err error) {
			if err == nil {
				x.picker.marks = nil
			}

			if e.Picker == x.picker {
				x.goTo(e, x.dir, childOf(x.dir, sel))
			}
		},
	}
}

// createFromQuery opens a new file named by the filter, nothing listed
// matches it. A name ending in a slash creates the directory and lists
// it.
func (x *explorer) createFromQuery(cx *Context) {
	e := cx.Editor
	input := string(x.picker.query)
	ops := x.fileOps()
	path, err := ops.resolve(input)
	if err != nil {
		e.SetError("%v", err)

		return
	}

	if strings.HasSuffix(input, "/") {
		ops.run(e, "create "+input, path, func(ctx context.Context) error { return ops.mkdir(ctx, path) }, nil)
		x.dir = path

		return
	}

	e.closePicker()
	if x.asRoot {
		if err := e.sudoOpenPath(x.host, path); err != nil {
			e.SetError("%v", err)
		}

		return
	}

	openItem(cx, PickerItem{Path: path, Line: -1}, PickerOpen)
	e.SetStatus("new file %s, written on save", e.displayDir(path))
}

// dirSource reads the ignore files of a directory listing through the
// host that holds it. The git environment variables count on this
// machine only.
func dirSource(h host.Host) walk.DirSource {
	home, _ := h.Home()
	src := walk.DirSource{
		Exists: func(paths []string) []bool {
			found, _ := h.Exists(paths)
			if len(found) != len(paths) {
				return make([]bool, len(paths))
			}

			return found
		},
		Read: h.ReadFile,
		Home: home,
	}
	if _, local := h.(host.Local); local {
		src.ConfigHome = os.Getenv("XDG_CONFIG_HOME")
		src.GlobalConfig = os.Getenv("GIT_CONFIG_GLOBAL")
	}

	return src
}

func init() {
	register("file_explorer", "Open file explorer in workspace root", func(cx *Context) {
		fileExplorer(cx, cx.Editor.workspaceRoot())
	})
	register("file_explorer_in_current_buffer_directory", "Open file explorer at current buffer's directory", func(cx *Context) {
		// The file of the buffer comes selected.
		dir, path := cx.Editor.WorkingDir(), cx.Editor.Doc().Path()
		if path != "" {
			dir = filepath.Dir(path)
		}

		openExplorer(cx.Editor, dir, path, false, false)
	})
	register("file_explorer_in_current_directory", "Open file explorer at current working directory", func(cx *Context) {
		fileExplorer(cx, cx.Editor.WorkingDir())
	})
}
