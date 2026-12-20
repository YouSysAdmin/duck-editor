package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"buffer-close-all", "bca", "bcloseall"}, doc: "Close all buffers without quitting", run: func(cx *Context, _ []string) error {
			return closeAllBuffers(cx.Editor, false)
		}},
		typedCommand{names: []string{"buffer-close-all!", "bca!", "bcloseall!"}, doc: "Force close all buffers ignoring unsaved changes without quitting", run: func(cx *Context, _ []string) error {
			return closeAllBuffers(cx.Editor, true)
		}},
		typedCommand{names: []string{"read", "r"}, doc: "Load a file into buffer", run: readFile},
		typedCommand{names: []string{"move", "mv"}, doc: "Move the current buffer and its file to a different path", run: func(cx *Context, args []string) error {
			return moveFile(cx, args, false)
		}},
		typedCommand{names: []string{"move!", "mv!"}, doc: "Move the current buffer and its file to a different path, overwriting an existing file", run: func(cx *Context, args []string) error {
			return moveFile(cx, args, true)
		}},
		typedCommand{names: []string{"reload-all"}, doc: "Discard changes and reload all documents from the source files", run: func(cx *Context, _ []string) error {
			var errs []string
			for _, doc := range cx.Editor.documentsByID() {
				if doc.Path() == "" {
					continue
				}

				if err := reloadDocument(cx.Editor, doc); err != nil {
					errs = append(errs, err.Error())
				}
			}

			if len(errs) > 0 {
				return cmdError(strings.Join(errs, ", "))
			}

			return nil
		}},
	)
}

func closeAllBuffers(e *Editor, force bool) error {
	var blocked []string
	for _, doc := range e.documentsByID() {
		err := e.CloseDocument(doc.ID, force)
		var modified bufferModifiedError
		switch {
		case errors.As(err, &modified):
			blocked = append(blocked, e.docName(doc))
		case err != nil:
			return err
		}
	}

	if len(blocked) > 0 {
		return cmdError("unsaved changes in " + strings.Join(blocked, ", ") + ", use :bca! to close anyway")
	}

	return nil
}

// readFile inserts a file after every selection and selects the
// inserted text.
func readFile(cx *Context, args []string) error {
	if len(args) != 1 {
		return errArgument("read", "a file path")
	}

	e := cx.Editor
	path := e.resolvePath(e.Doc(), args[0])
	data, err := e.hostOf(e.Doc()).ReadFile(path)
	if err != nil {
		return err
	}

	doc := e.Doc()
	text := doc.Text()
	content := string(data)
	tx := edit.ChangeByAndWithSelection(text, doc.Selection(), func(r edit.Range) (edit.Change, edit.Range, bool) {
		pos := r.To()
		n := charCount(content)

		return edit.Change{From: pos, To: pos, Text: content}, edit.NewRange(pos, pos+n), true
	})
	doc.Apply(&tx)

	return nil
}

func moveFile(cx *Context, args []string, force bool) error {
	if len(args) != 1 {
		return errArgument("move", "a new path")
	}

	e := cx.Editor
	doc := e.Doc()
	if doc.Path() == "" {
		return errNoFile
	}

	h := e.hostOf(doc)
	dest := e.absPath(e.resolvePath(doc, args[0]))
	if isDir(h, dest) {
		dest = filepath.Join(dest, filepath.Base(doc.Path()))
	}

	if exists(h, dest) && !force {
		return cmdError("destination exists, use :move! to overwrite")
	}

	if err := h.MkdirAll(filepath.Dir(dest)); err != nil {
		return err
	}

	if err := h.Rename(doc.Path(), dest); err != nil {
		return err
	}

	e.retarget(doc, dest)

	return nil
}

func closeBuffers(cx *Context, args []string, force, others bool) error {
	e := cx.Editor
	var ids []DocID
	switch {
	case others:
		for _, doc := range e.documentsByID() {
			if doc.ID != e.Doc().ID {
				ids = append(ids, doc.ID)
			}
		}
	case len(args) == 0:
		ids = []DocID{e.Doc().ID}
	default:
		for _, arg := range args {
			doc, ok := e.DocumentByPath(arg)
			if !ok {
				return cmdError("buffer " + arg + " is not open")
			}

			ids = append(ids, doc.ID)
		}
	}

	var modified []string
	for _, id := range ids {
		if err := e.CloseDocument(id, force); err != nil {
			if bm, ok := errors.AsType[bufferModifiedError](err); ok {
				modified = append(modified, bm.name)

				continue
			}

			return err
		}
	}

	if len(modified) > 0 {
		return fmt.Errorf("unsaved changes in %s, :w saves them, :bc! closes anyway", strings.Join(modified, ", "))
	}

	return nil
}

// unsavedError lists the buffers that kept a command from closing them.
func unsavedError(names []string) error {
	return cmdError(fmt.Sprintf("%s remaining: %v", plural(len(names), "unsaved buffer"), names))
}
