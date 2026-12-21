package editor

import (
	"strconv"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"cquit", "cq"}, doc: "Quit with exit code (default 1). Accepts an optional integer exit code", run: func(cx *Context, args []string) error {
			if err := buffersRemaining(cx.Editor); err != nil {
				return err
			}

			return cquit(cx.Editor, args)
		}},
		typedCommand{names: []string{"cquit!", "cq!"}, doc: "Force quit with exit code (default 1) ignoring unsaved changes", run: func(cx *Context, args []string) error {
			return cquit(cx.Editor, args)
		}},
		typedCommand{names: []string{"exit"}, doc: "Close the current view", run: func(cx *Context, _ []string) error {
			return runTypedByName(cx, "quit", nil)
		}},
		typedCommand{names: []string{"exit!"}, doc: "Force close the current view, ignoring unsaved changes", run: func(cx *Context, _ []string) error {
			return runTypedByName(cx, "quit!", nil)
		}},
	)
}

func runTypedByName(cx *Context, name string, args []string) error {
	tc, ok := typedCommandByName(name)
	if !ok {
		return cmdError("no such command: " + name)
	}

	return tc.run(cx, args)
}

func cquit(e *Editor, args []string) error {
	code := 1
	if len(args) > 0 {
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return cmdError("invalid exit code " + args[0])
		}

		code = n
	}

	e.ExitCode = code
	e.ask.quit = true

	return nil
}

// quitView closes a view. Closing the last one quits, which every
// modified buffer refuses, not only the one shown.
func (e *Editor) quitView(id ViewID) error {
	if e.Tree.Len() == 1 {
		if err := buffersRemaining(e); err != nil {
			return err
		}
	}

	e.CloseView(id)

	return nil
}

// buffersRemaining fails when any buffer has unsaved changes and shows
// the first one in the focused view.
func buffersRemaining(e *Editor) error {
	var modified []string
	var first *Document
	for _, doc := range e.documentsByID() {
		if doc.IsModified() {
			modified = append(modified, e.docName(doc))
			if first == nil {
				first = doc
			}
		}
	}

	if len(modified) == 0 {
		return nil
	}

	if first.ID != e.Doc().ID {
		e.Switch(first.ID, ActionReplace)
	}

	return unsavedError(modified)
}
