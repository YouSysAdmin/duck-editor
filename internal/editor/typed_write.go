package editor

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"write!", "w!"}, doc: "Force write changes to disk creating necessary subdirectories. Accepts an optional path", run: func(cx *Context, args []string) error {
			e := cx.Editor
			opts, err := prepareWrite(e, e.Doc(), args, true)
			if err != nil {
				return err
			}

			return forceWrite(e, e.Doc(), opts, nil)
		}},
		typedCommand{names: []string{"write-all!", "wa!"}, doc: "Forcefully write changes from all buffers to disk creating necessary subdirectories", run: func(cx *Context, _ []string) error {
			return forceSaveAll(cx.Editor)
		}},
		typedCommand{names: []string{"write-quit!", "wq!", "x!"}, doc: "Write changes to disk and close the current view forcefully", run: func(cx *Context, args []string) error {
			e := cx.Editor
			opts, err := prepareWrite(e, e.Doc(), args, true)
			if err != nil {
				return err
			}

			view := e.Focus

			return forceWrite(e, e.Doc(), opts, func() { e.CloseView(view) })
		}},
		typedCommand{names: []string{"write-quit-all!", "wqa!", "xa!"}, doc: "Write changes from all buffers to disk and close all views forcefully", run: func(cx *Context, _ []string) error {
			if err := forceSaveAll(cx.Editor); err != nil {
				return err
			}

			cx.Editor.ask.quit = true

			return nil
		}},
		typedCommand{names: []string{"write-buffer-close", "wbc"}, doc: "Write changes to disk and closes the buffer. Accepts an optional path", run: func(cx *Context, args []string) error {
			return writeBufferClose(cx, args, false)
		}},
		typedCommand{names: []string{"write-buffer-close!", "wbc!"}, doc: "Force write changes to disk creating necessary subdirectories and closes the buffer", run: func(cx *Context, args []string) error {
			return writeBufferClose(cx, args, true)
		}},
		typedCommand{names: []string{"update", "u"}, doc: "Write changes only if the file has been modified", run: func(cx *Context, _ []string) error {
			if cx.Editor.Doc().IsModified() {
				return writeDoc(cx.Editor, cx.Editor.Doc())
			}

			return nil
		}},
	)
}

// prepareForceWrite creates missing parent directories and accepts
// external changes, so the next save overwrites them.
func prepareForceWrite(doc *Document) error {
	if doc.Path() == "" {
		return errNoFile
	}

	if err := doc.fileHost().MkdirAll(filepath.Dir(doc.Path())); err != nil {
		return err
	}

	doc.rememberDiskTime()

	return nil
}

// forceWrite writes like :w! and runs then once the file is on disk.
func forceWrite(e *Editor, doc *Document, opts writeOptions, then func()) error {
	if err := prepareForceWrite(doc); err != nil {
		if opts.onFail != nil {
			opts.onFail()
		}

		return err
	}

	return writeDocWith(e, doc, opts, then)
}

// forceSaveAll writes every modified file without formatting, so the
// writes are done when it returns.
func forceSaveAll(e *Editor) error {
	for _, doc := range e.documentsByID() {
		if doc.Path() == "" || !doc.IsModified() {
			continue
		}

		if err := prepareForceWrite(doc); err != nil {
			return err
		}

		if err := saveDoc(e, doc); err != nil {
			return err
		}
	}

	return nil
}

func writeBufferClose(cx *Context, args []string, force bool) error {
	e := cx.Editor
	doc := e.Doc()
	opts, err := prepareWrite(e, doc, args, force)
	if err != nil {
		return err
	}

	closeDoc := func() {
		if err := e.CloseDocument(doc.ID, true); err != nil {
			e.SetError("%v", err)
		}
	}
	if force {
		return forceWrite(e, doc, opts, closeDoc)
	}

	if err := saveDoc(e, doc); err != nil {
		if opts.onFail != nil {
			opts.onFail()
		}

		return err
	}

	closeDoc()

	return nil
}

// writeOptions are the :write flags.
type writeOptions struct {
	noFormat      bool
	noCodeActions bool
	noCheck       bool

	// onFail runs when the write fails, such as giving back the path a
	// :w path took.
	onFail func()
}

// writeTarget points doc at the path :w got, made absolute. An existing
// file is replaced only with force, a directory never. The returned func
// gives the old path back when the write fails. A followed or kube
// buffer keeps its path.
func (e *Editor) writeTarget(doc *Document, arg string, force bool) (func(), error) {
	path := e.absPath(arg)
	if path == doc.Path() || doc.tail != nil || doc.kube != nil {
		return nil, nil
	}

	h := e.hostOf(doc)
	if info, err := h.Stat(path); err == nil {
		switch {
		case info.IsDir():
			return nil, fmt.Errorf("%s is a directory", path)
		case !force:
			return nil, fmt.Errorf("'%s' exists, :w! %s replaces it", e.displayDir(path), arg)
		}
	}

	oldPath, oldMod := doc.Path(), doc.diskModTime
	doc.SetPath(path)
	// The times of the old file say nothing about the new one.
	doc.diskModTime = time.Time{}
	e.attachSyntax(doc)

	return func() {
		doc.SetPath(oldPath)
		doc.diskModTime = oldMod
		e.attachSyntax(doc)
	}, nil
}

// prepareWrite reads the flags and the optional path of a write command
// and points doc at the path. The options give the old path back when
// the write fails.
func prepareWrite(e *Editor, doc *Document, args []string, force bool) (writeOptions, error) {
	opts, args, err := splitWriteFlags(args)
	if err != nil {
		return opts, err
	}

	if len(args) > 0 {
		restore, err := e.writeTarget(doc, args[0], force)
		if err != nil {
			return opts, err
		}

		opts.onFail = restore
	}

	return opts, nil
}

// splitWriteFlags separates --no-format and --no-code-actions from the
// path arguments.
func splitWriteFlags(args []string) (writeOptions, []string, error) {
	var opts writeOptions
	var rest []string
	for _, a := range args {
		switch {
		case a == "--no-format":
			opts.noFormat = true
		case a == "--no-code-actions":
			opts.noCodeActions = true
		case a == "--no-check":
			opts.noCheck = true
		case strings.HasPrefix(a, "--"):
			return opts, nil, cmdError("unknown flag " + a + ", known are --no-format, --no-code-actions and --no-check")
		default:
			rest = append(rest, a)
		}
	}

	if len(rest) > 1 {
		return opts, nil, cmdError("one path at a time, got " + strings.Join(rest, " "))
	}

	return opts, rest, nil
}

func writeDoc(e *Editor, doc *Document) error {
	return writeDocWith(e, doc, writeOptions{}, nil)
}

// shouldFormat reports whether a write formats the document first.
func shouldFormat(e *Editor, doc *Document, opts writeOptions) bool {
	return !opts.noFormat && e.Config.Editor.AutoFormat && doc.language != nil && doc.language.AutoFormat && e.Doc() == doc &&
		(e.hasFormatter(doc) || e.clientFor(doc, featFormat) != nil)
}

// writeDocWith runs the save time code actions, then formats, then
// writes, each step only when configured and available.
// then runs once the file is written, which may be after asynchronous
// code actions and formatting, and never when the write fails. A failed
// write runs opts.onFail, also when it fails later in a callback.
func writeDocWith(e *Editor, doc *Document, opts writeOptions, then func()) error {
	err := startWrite(e, doc, opts, then)
	if err != nil && opts.onFail != nil {
		opts.onFail()
	}

	return err
}

func startWrite(e *Editor, doc *Document, opts writeOptions, then func()) error {
	if doc.tail != nil {
		return cmdError("a tail buffer is not written, :wl path saves a copy")
	}

	doc.noCheck = opts.noCheck
	if doc.Path() == "" && doc.kube == nil {
		return errNoFile
	}

	if doc.kube != nil {
		e.applyKube(doc, then)

		return nil
	}

	save := func() {
		if err := saveDoc(e, doc); err != nil {
			if opts.onFail != nil {
				opts.onFail()
			}

			e.SetError("%v", err)

			return
		}

		if then != nil {
			then()
		}
	}
	format := func() {
		if shouldFormat(e, doc, opts) {
			formatDocument(e, save)

			return
		}

		save()
	}
	kinds := []string(nil)
	if !opts.noCodeActions && doc.language != nil && e.Doc() == doc {
		kinds = doc.language.CodeActionsOnSave
	}

	if len(kinds) > 0 && e.clientFor(doc, featCodeAction) != nil {
		e.runCodeActionsOnSave(doc, kinds, format)

		return nil
	}

	// Formatting is asynchronous, so the write happens in its callback.
	if shouldFormat(e, doc, opts) {
		formatDocument(e, save)

		return nil
	}

	if err := saveDoc(e, doc); err != nil {
		return err
	}

	if then != nil {
		then()
	}

	return nil
}

// errChangedOnDisk refuses to overwrite a file another program changed.
var errChangedOnDisk = cmdError("file modified by an external process, use :w! to overwrite")

func saveDoc(e *Editor, doc *Document) error {
	if doc.ChangedOnDisk() {
		return errChangedOnDisk
	}

	return saveDocForce(e, doc)
}

// afterSave tells the servers, the undo file and the file tree that the
// file of doc was written.
func (e *Editor) afterSave(doc *Document) {
	for _, client := range doc.Clients() {
		client.DidSave(doc.uri, doc.Text().String)
	}

	e.saveUndo(doc)
	if e.FileTree != nil {
		e.FileTree.written(e, doc)
	}
}

// saveDocForce writes without the external change check, then runs the
// check of the language on the written file.
func saveDocForce(e *Editor, doc *Document) error {
	// Nothing changes the text before it is clear the write can happen.
	if doc.Path() == "" {
		return errNoFile
	}

	if doc.secret != nil {
		return e.saveSecret(doc)
	}

	if doc.asRoot {
		return sudoTee(e, doc, doc.Path())
	}

	e.prepareForSave(doc)
	check := e.prepareCheck(doc, false)
	if err := doc.SaveWith(e.Config.Editor.AtomicSave); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("%w, :sudo-write saves it as root", err)
		}

		return err
	}

	defer e.runCheck(doc, check)

	e.afterSave(doc)
	e.SetStatus("'%s' written, %dL", e.docName(doc), doc.LineCount())

	return nil
}

func writeAll(e *Editor) error {
	var errs []string
	for _, doc := range e.documentsByID() {
		if doc.Path() == "" {
			if doc.IsModified() {
				errs = append(errs, "cannot write a buffer without a filename")
			}

			continue
		}

		if !doc.IsModified() {
			continue
		}

		if err := saveDoc(e, doc); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if len(errs) > 0 {
		return cmdError(strings.Join(errs, ", "))
	}

	return nil
}
