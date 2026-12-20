package editor

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/lsp"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"goto", "g"}, doc: "Goto line number", run: func(cx *Context, args []string) error {
			if len(args) != 1 {
				return errArgument("goto", "a line number")
			}

			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 {
				return cmdError("invalid line number " + args[0] + ", lines start at 1")
			}

			cx.count = n
			cx.Editor.execute(cx, "goto_line")

			return nil
		}},
		typedCommand{names: []string{"set-register", "sreg"}, doc: "Set a register to the given value", run: func(cx *Context, args []string) error {
			if len(args) < 1 || utf8.RuneCountInString(args[0]) != 1 {
				return errArgument("set-register", "a register name and a value")
			}

			reg, _ := utf8.DecodeRuneInString(args[0])

			return cx.Editor.writeRegister(reg, []string{strings.Join(args[1:], " ")})
		}},
		typedCommand{names: []string{"clear-register"}, doc: "Clear given register. If no argument is provided, clear all registers", run: func(cx *Context, args []string) error {
			e := cx.Editor
			if len(args) == 0 {
				e.Registers = map[rune][]string{}
				e.SetStatus("all registers cleared")

				return nil
			}

			if utf8.RuneCountInString(args[0]) != 1 {
				return cmdError("invalid register " + args[0])
			}

			reg, _ := utf8.DecodeRuneInString(args[0])
			delete(e.Registers, reg)
			e.SetStatus("register %c cleared", reg)

			return nil
		}},
		typedCommand{names: []string{"sort"}, doc: "Sort ranges in selection. Flags: --reverse (-r), --insensitive (-i), --numeric (-n)", run: sortSelections},
		typedCommand{names: []string{"reflow"}, doc: "Hard-wrap the current selection of lines to a given width", run: reflow},
		typedCommand{names: []string{"yank-diagnostic"}, doc: "Yank diagnostic(s) under primary cursor to register, or clipboard by default", run: yankDiagnostic},
		typedCommand{names: []string{"reset-diff-change", "diffget", "diffg"}, doc: "Reset the diff change at the cursor position", run: resetDiffChange},
		typedCommand{names: []string{"lsp-workspace-command"}, doc: "Open workspace command picker", run: lspWorkspaceCommand},
	)
}

func sortSelections(cx *Context, args []string) error {
	reverse, insensitive, numeric := false, false, false
	for _, a := range args {
		switch a {
		case "--reverse", "-r":
			reverse = true
		case "--insensitive", "-i":
			insensitive = true
		case "--numeric", "-n":
			numeric = true
		default:
			return cmdError("unknown flag " + a)
		}
	}

	e := cx.Editor
	doc := e.Doc()
	sel := doc.Selection()
	if sel.Len() == 1 {
		return cmdError("sorting requires multiple selections, hint: split selection first")
	}

	text := doc.Text()
	fragments := sel.Fragments(text)
	slices.SortStableFunc(fragments, func(a, b string) int {
		if insensitive {
			a, b = strings.ToLower(a), strings.ToLower(b)
		}

		if reverse {
			a, b = b, a
		}

		if numeric {
			return edit.CompareNumeric(a, b)
		}

		return strings.Compare(a, b)
	})
	changes := make([]edit.Change, sel.Len())
	for i, r := range sel.Ranges() {
		changes[i] = edit.Change{From: r.From(), To: r.To(), Text: fragments[i]}
	}

	tx := edit.ChangeText(text, changes)
	doc.Apply(&tx)

	return nil
}

func reflow(cx *Context, args []string) error {
	e := cx.Editor
	doc := e.Doc()
	width := e.Config.Editor.TextWidth
	if doc.language != nil && doc.language.TextWidth > 0 {
		width = doc.language.TextWidth
	}

	if len(args) > 0 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n <= 0 {
			return cmdError("invalid width " + args[0])
		}

		width = n
	}

	var style edit.CommentStyle
	if doc.language != nil {
		style = edit.CommentStyle{Line: doc.language.CommentTokens, Block: doc.language.BlockCommentTokens}
	}

	text := doc.Text()
	tx := edit.ChangeBySelection(text, doc.Selection(), func(r edit.Range) edit.Change {
		return edit.Change{From: r.From(), To: r.To(), Text: edit.HardWrap(r.Fragment(text), width, string(doc.LineEnding()), style)}
	})
	doc.Apply(&tx)

	return nil
}

func yankDiagnostic(cx *Context, args []string) error {
	e := cx.Editor
	reg := clipboardRegister
	if len(args) > 0 {
		if utf8.RuneCountInString(args[0]) != 1 {
			return cmdError("invalid register " + args[0])
		}

		reg, _ = utf8.DecodeRuneInString(args[0])
	}

	doc := e.Doc()
	primary := doc.Selection().Primary()
	var messages []string
	for _, d := range doc.diagnostics {
		if primary.Overlaps(d.Range) {
			messages = append(messages, d.Message)
		}
	}

	if len(messages) == 0 {
		return cmdError("no diagnostics under primary selection")
	}

	if err := e.writeRegister(reg, messages); err != nil {
		return err
	}

	e.SetStatus("yanked %d diagnostic(s) to register %c", len(messages), reg)

	return nil
}

// resetDiffChange restores the committed text of the hunks touching the
// selected lines.
func resetDiffChange(cx *Context, _ []string) error {
	e := cx.Editor
	doc := e.Doc()
	if doc.diff.base == nil {
		return cmdError("diff is not available in the current buffer")
	}

	text := doc.Text()
	var changes []edit.Change
	for _, h := range lineDiff(text, doc.diff.raw) {
		touched := false
		for _, r := range doc.Selection().Ranges() {
			start, end := r.LineRange(text)
			if h.LineStart <= end && (h.LineEnd > start || h.LineEnd == h.LineStart && h.LineStart >= start) {
				touched = true

				break
			}
		}

		if !touched {
			continue
		}

		changes = append(changes, edit.Change{From: h.From, To: h.To, Text: h.Text})
	}

	if len(changes) == 0 {
		return cmdError("there are no changes under any selection")
	}

	tx := edit.ChangeText(text, changes)
	doc.Apply(&tx)
	e.SetStatus("reset %s", plural(len(changes), "change"))

	return nil
}

func lspWorkspaceCommand(cx *Context, args []string) error {
	e := cx.Editor
	_, client, ok := requireClient(cx, featWorkspaceCommand)
	if !ok {
		return nil
	}

	doc := e.Doc()
	commands := client.WorkspaceCommands(doc.uri, doc.languageID())
	if len(commands) == 0 {
		return cmdError("the language server does not expose workspace commands")
	}

	run := func(name string) {
		client.ExecuteCommand(lsp.Command{Title: name, Command: name}, func(err error) {
			if err != nil {
				e.SetError("%v", err)
			}
		})
	}
	if len(args) > 0 {
		for _, c := range commands {
			if c == args[0] {
				run(c)

				return nil
			}
		}

		return cmdError("unknown workspace command " + args[0])
	}

	names := slices.Sorted(slices.Values(commands))
	e.openMenu(names, func(cx *Context, index int) { run(names[index]) })

	return nil
}
