package editor

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/syntax"
)

func init() {
	register("syntax_symbol_picker", "Open symbol picker from syntax information", syntaxSymbolPicker)
	register("syntax_workspace_symbol_picker", "Open workspace symbol picker from syntax information", syntaxWorkspaceSymbolPicker)
}

// symbolItems lists the tags of a document as picker items.
func symbolItems(doc *Document, withFile bool) []PickerItem {
	if doc.syntax == nil {
		return nil
	}

	text := doc.Text()
	var items []PickerItem
	for _, tag := range doc.syntax.Tags(text) {
		label := fmt.Sprintf("%-9s %s", tag.Kind, tag.Name)
		if withFile {
			label = fmt.Sprintf("%-9s %s  %s", tag.Kind, tag.Name, doc.displayName())
		}

		r := edit.NewRange(tag.Start, tag.End)
		items = append(items, PickerItem{Label: label, DocID: doc.ID, Path: doc.Path(), Line: text.CharToLine(tag.Start), Range: &r})
	}

	return items
}

func syntaxSymbolPicker(cx *Context) {
	e := cx.Editor
	doc := e.Doc()
	if doc.syntax == nil {
		e.SetError("syntax tree is not available on this buffer")

		return
	}

	items := symbolItems(doc, false)
	if len(items) == 0 {
		e.SetStatus("no symbols found, the language has no tags query")

		return
	}

	e.openPicker(NewPicker("Symbols", items, openItem))
}

// syntaxWorkspaceSymbolPicker parses every file of the workspace in the
// background and lists the symbol definitions of the languages that
// have a tags query.
func syntaxWorkspaceSymbolPicker(cx *Context) {
	e := cx.Editor
	if e.Syntax == nil || e.Syntax.Languages() == nil {
		e.SetError("no language configuration loaded")

		return
	}

	root := e.workspaceRoot()
	loader := e.Syntax
	p := NewPicker("Workspace symbols", nil, openItem)
	p.previewBase = root
	opts := walkOptions(e)
	h := e.Host
	p.load = func(ctx context.Context, gen int, emit func(JobResult)) {
		batch := make([]PickerItem, 0, itemBatchSize)
		flush := func() {
			if len(batch) == 0 {
				return
			}

			emit(p.emitItems(gen, batch))
			batch = make([]PickerItem, 0, itemBatchSize)
		}
		exists := cachedExists(h)
		err := h.Walk(ctx, root, opts, func(rel string) bool {
			path := filepath.Join(root, rel)
			lang, ok := loader.Languages().ForPathOn(path, exists)
			if !ok {
				return true
			}

			info, err := h.Stat(path)
			if err != nil || info.Size > 1<<20 {
				return true
			}

			data, err := h.ReadFile(path)
			if err != nil {
				return true
			}

			text := buffer.NewRope(string(data))
			syn, err := syntax.New(loader, lang, text)
			if err != nil {
				return true
			}

			for _, tag := range syn.Tags(text) {
				r := edit.NewRange(tag.Start, tag.End)
				batch = append(batch, PickerItem{
					Label: fmt.Sprintf("%-9s %s  %s:%d", tag.Kind, tag.Name, rel, text.CharToLine(tag.Start)+1),
					Path:  path, Line: text.CharToLine(tag.Start), Range: &r,
				})
			}

			syn.Close()
			if len(batch) >= itemBatchSize {
				flush()
			}

			return ctx.Err() == nil
		})
		flush()
		reportJobError(emit, "listing symbols", err)
	}
	e.openPicker(p)
}
