package editor

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/host"
	"github.com/YouSysAdmin/duck-editor/internal/lsp"
	"github.com/YouSysAdmin/duck-editor/internal/termux"
)

func init() {
	register("goto_file", "Goto files/URLs in selections", func(cx *Context) { gotoFile(cx, ActionReplace) })
	register("goto_file_hsplit", "Goto files in selections (hsplit)", func(cx *Context) { gotoFile(cx, ActionHorizontalSplit) })
	register("goto_file_vsplit", "Goto files in selections (vsplit)", func(cx *Context) { gotoFile(cx, ActionVerticalSplit) })
}

// gotoFile follows document links from the language server under the
// selections when the server offers them, else opens the paths found in
// the text.
func gotoFile(cx *Context, action Action) {
	e := cx.Editor
	doc := e.Doc()
	client := e.clientFor(doc, featDocumentLinks)
	if client == nil {
		gotoFilePaths(cx, action)

		return
	}

	docID := doc.ID
	client.DocumentLinks(doc.uri, func(links []lsp.DocumentLink, err error) {
		cur, ok := e.Docs[docID]
		if !ok {
			return
		}

		text := cur.Text()
		var targets []string
		if err == nil {
			for _, link := range links {
				r, ok := lsp.LSPToRange(text, link.Range, client.Encoding)
				if !ok || link.Target == "" {
					continue
				}

				for _, sel := range cur.Selection().Ranges() {
					if sel.Overlaps(r) || r.Contains(sel.Cursor(text)) {
						targets = append(targets, link.Target)

						break
					}
				}
			}
		}

		if len(targets) == 0 {
			gotoFilePaths(&Context{Editor: e}, action)

			return
		}

		for _, target := range targets {
			e.openTarget(target, action)
		}
	})
}

// systemOpen opens a URL with the opener of the desktop.
func systemOpen(ctx context.Context, target string) error {
	opener := "xdg-open"
	switch runtime.GOOS {
	case "darwin":
		opener = "open"
	case "android":
		opener = "termux-open"
	}

	return termux.Command(ctx, opener, target).Run()
}

// openTarget opens a file URI in the editor and anything else with the
// system opener.
func (e *Editor) openTarget(target string, action Action) {
	if path := lsp.URIToPath(target); path != "" {
		e.pushJump()
		if _, err := e.Open(path, action); err != nil {
			e.SetError("%v", err)
		}

		return
	}

	e.openExternal(target)
}

// openExternal hands a URL to the system opener of this machine.
func (e *Editor) openExternal(target string) {
	open := e.openURL
	if open == nil {
		open = systemOpen
	}

	e.queueJob(context.Background(), func(ctx context.Context, emit func(JobResult)) {
		err := open(ctx, target)
		emit(func(e *Editor) {
			if err != nil {
				e.SetError("open %s: %v", target, err)
			}
		})
	})
}

// gotoFilePaths opens the path under every selection. A one char
// selection takes the surrounding path like characters.
func gotoFilePaths(cx *Context, action Action) {
	e := cx.Editor
	doc := e.Doc()
	text := doc.Text()
	var paths []string
	for _, r := range doc.Selection().Ranges() {
		p := r.Fragment(text)
		if r.Len() <= 1 {
			p = pathAround(text, r.Cursor(text))
		}

		p = strings.TrimSpace(p)
		if p != "" {
			paths = append(paths, p)
		}
	}

	if len(paths) == 0 {
		e.SetError("no path under cursor")

		return
	}

	for _, p := range paths {
		resolved := e.resolvePath(doc, p)
		if !exists(e.hostOf(doc), resolved) {
			e.SetError("file not found: %s", p)

			continue
		}

		e.pushJump()
		if _, err := e.Open(resolved, action); err != nil {
			e.SetError("%v", err)
		}
	}
}

// pathAround extends from pos over characters that may appear in paths.
func pathAround(text buffer.Rope, pos int) string {
	isPath := func(ch rune) bool {
		return !unicode.IsSpace(ch) && !strings.ContainsRune("\"'`<>()[]{},;", ch)
	}
	if pos >= text.Len() || !isPath(text.Char(pos)) {
		return ""
	}

	start, end := pos, pos+1
	for start > 0 && isPath(text.Char(start-1)) {
		start--
	}

	for end < text.Len() && isPath(text.Char(end)) {
		end++
	}

	return text.Slice(start, end)
}

// resolvePath expands ~ and makes relative paths absolute against the
// document directory first, then the working directory.
func (e *Editor) resolvePath(doc *Document, p string) string {
	h := e.hostOf(doc)
	p, _ = host.ExpandHome(h, p)

	if filepath.IsAbs(p) {
		return p
	}

	if doc.Path() != "" {
		candidate := filepath.Join(filepath.Dir(doc.Path()), p)
		if exists(h, candidate) {
			return candidate
		}
	}

	return filepath.Join(e.WorkingDir(), p)
}
