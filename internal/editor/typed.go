package editor

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/YouSysAdmin/duck-editor/internal/cmdline"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/fuzzy"
	"github.com/YouSysAdmin/duck-editor/internal/host"
)

// typedCommand is a ":" command.
type typedCommand struct {
	names []string
	doc   string
	run   func(cx *Context, args []string) error

	// raw passes the rest of the line as one argument, as typed: shell
	// commands keep their quoting and spacing and expand variables
	// themselves, once.
	raw bool
}

type cmdError string

func (e cmdError) Error() string {
	return string(e)
}

const errNoFile = cmdError("no file name")

func errArgument(cmd, what string) error {
	return cmdError(cmd + " needs " + what)
}

var typedCommands = []typedCommand{
	{
		names: []string{"write", "w"},
		doc:   "Write changes to disk. Accepts an optional path. Flags: --no-format, --no-code-actions",
		run: func(cx *Context, args []string) error {
			e := cx.Editor
			opts, err := prepareWrite(e, e.Doc(), args, false)
			if err != nil {
				return err
			}

			return writeDocWith(e, e.Doc(), opts, nil)
		},
	},
	{
		names: []string{"write-all", "wa"},
		doc:   "Write changes from all buffers to disk",
		run: func(cx *Context, _ []string) error {
			return writeAll(cx.Editor)
		},
	},
	{
		names: []string{"quit", "q"},
		doc:   "Close the current view",
		run: func(cx *Context, _ []string) error {
			return cx.Editor.quitView(cx.Editor.Focus)
		},
	},
	{
		names: []string{"quit!", "q!"},
		doc:   "Force close the current view, ignoring unsaved changes",
		run: func(cx *Context, _ []string) error {
			cx.Editor.CloseView(cx.Editor.Focus)

			return nil
		},
	},
	{
		names: []string{"quit-all", "qa"},
		doc:   "Close all views",
		run: func(cx *Context, _ []string) error {
			if err := buffersRemaining(cx.Editor); err != nil {
				return err
			}

			cx.Editor.ask.quit = true

			return nil
		},
	},
	{
		names: []string{"quit-all!", "qa!"},
		doc:   "Force close all views ignoring unsaved changes",
		run: func(cx *Context, _ []string) error {
			cx.Editor.ask.quit = true

			return nil
		},
	},
	{
		names: []string{"write-quit", "wq", "x"},
		doc:   "Write changes to disk and close the current view",
		run: func(cx *Context, args []string) error {
			e := cx.Editor
			opts, err := prepareWrite(e, e.Doc(), args, false)
			if err != nil {
				return err
			}

			// The view closes only once the possibly formatted file is on disk.
			view := e.Focus

			return writeDocWith(e, e.Doc(), opts, func() {
				if err := e.quitView(view); err != nil {
					e.SetError("%v", err)
				}
			})
		},
	},
	{
		names: []string{"write-quit-all", "wqa", "xa"},
		doc:   "Write changes from all buffers to disk and close all views",
		run: func(cx *Context, _ []string) error {
			if err := writeAll(cx.Editor); err != nil {
				return err
			}

			cx.Editor.ask.quit = true

			return nil
		},
	},
	{
		names: []string{"open", "o", "edit", "e"},
		doc:   "Open a file in the current view",
		run: func(cx *Context, args []string) error {
			if len(args) == 0 {
				return errArgument("open", "a path")
			}

			for _, path := range args {
				if openDirectory(cx, path) {
					continue
				}

				if _, err := cx.Editor.Open(path, ActionReplace); err != nil {
					return err
				}
			}

			return nil
		},
	},
	{
		names: []string{"new", "n"},
		doc:   "Create a new scratch buffer",
		run: func(cx *Context, _ []string) error {
			cx.Editor.NewScratch(ActionReplace)

			return nil
		},
	},
	{
		names: []string{"vsplit", "vs"},
		doc:   "Open the file in a vertical split",
		run: func(cx *Context, args []string) error {
			return splitCommand(cx, args, ActionVerticalSplit)
		},
	},
	{
		names: []string{"hsplit", "hs", "sp"},
		doc:   "Open the file in a horizontal split",
		run: func(cx *Context, args []string) error {
			return splitCommand(cx, args, ActionHorizontalSplit)
		},
	},
	{
		names: []string{"vsplit-new", "vnew"},
		doc:   "Open a scratch buffer in a vertical split",
		run: func(cx *Context, _ []string) error {
			cx.Editor.NewScratch(ActionVerticalSplit)

			return nil
		},
	},
	{
		names: []string{"hsplit-new", "hnew"},
		doc:   "Open a scratch buffer in a horizontal split",
		run: func(cx *Context, _ []string) error {
			cx.Editor.NewScratch(ActionHorizontalSplit)

			return nil
		},
	},
	{
		names: []string{"buffer-close", "bc", "bclose"},
		doc:   "Close the current buffer",
		run: func(cx *Context, args []string) error {
			return closeBuffers(cx, args, false, false)
		},
	},
	{
		names: []string{"buffer-close!", "bc!", "bclose!"},
		doc:   "Close the current buffer forcefully, ignoring unsaved changes",
		run: func(cx *Context, args []string) error {
			return closeBuffers(cx, args, true, false)
		},
	},
	{
		names: []string{"buffer-close-others", "bco", "bcloseother"},
		doc:   "Close all buffers but the currently focused one",
		run: func(cx *Context, _ []string) error {
			return closeBuffers(cx, nil, false, true)
		},
	},
	{
		names: []string{"buffer-close-others!", "bco!", "bcloseother!"},
		doc:   "Force close all buffers but the currently focused one",
		run: func(cx *Context, _ []string) error {
			return closeBuffers(cx, nil, true, true)
		},
	},
	{
		names: []string{"buffer-next", "bn", "bnext"},
		doc:   "Goto next buffer",
		run: func(cx *Context, _ []string) error {
			gotoBuffer(cx, edit.Forward)

			return nil
		},
	},
	{
		names: []string{"buffer-previous", "bp", "bprev"},
		doc:   "Goto previous buffer",
		run: func(cx *Context, _ []string) error {
			gotoBuffer(cx, edit.Backward)

			return nil
		},
	},
	{
		names: []string{"earlier", "ear"},
		doc:   "Jump back to an earlier point in edit history",
		run: func(cx *Context, args []string) error {
			uk, err := edit.ParseUndoKind(strings.Join(args, " "))
			if err != nil {
				return err
			}

			if !cx.Editor.Doc().Earlier(uk) {
				cx.Editor.SetStatus("already at oldest change")
			}

			return nil
		},
	},
	{
		names: []string{"later", "lat"},
		doc:   "Jump to a later point in edit history",
		run: func(cx *Context, args []string) error {
			uk, err := edit.ParseUndoKind(strings.Join(args, " "))
			if err != nil {
				return err
			}

			if !cx.Editor.Doc().Later(uk) {
				cx.Editor.SetStatus("already at newest change")
			}

			return nil
		},
	},
	{
		names: []string{"reload", "rl"},
		doc:   "Discard changes and reload from the source file",
		run: func(cx *Context, _ []string) error {
			e := cx.Editor
			doc := e.Doc()
			if doc.Path() == "" {
				return errNoFile
			}

			return reloadDocument(e, doc)
		},
	},
}

func splitCommand(cx *Context, args []string, action Action) error {
	e := cx.Editor
	if len(args) == 0 {
		e.Switch(e.Doc().ID, action)

		return nil
	}

	for _, path := range args {
		if openDirectory(cx, path) {
			continue
		}

		if _, err := e.Open(path, action); err != nil {
			return err
		}
	}

	return nil
}

// openDirectory opens the file explorer when path is a directory, which
// has no text to edit. It reports whether it did.
func openDirectory(cx *Context, path string) bool {
	dir := cx.Editor.absPath(path)
	if !isDir(cx.Editor.Host, dir) {
		return false
	}

	fileExplorer(cx, dir)

	return true
}

// plural formats a count with a noun, adding an s unless it is one.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}

	return strconv.Itoa(n) + " " + noun + "s"
}

func init() {
	register("command_mode", "Enter command mode", func(cx *Context) {
		e := cx.Editor
		// shown is the theme on screen, :theme NAME shows NAME while typed.
		shown := e.Config.Theme
		e.openPrompt(":", func(cx *Context, input string, ev PromptEvent) {
			e := cx.Editor
			switch ev {
			case PromptUpdate:
				shown = e.previewTheme(input, shown)
			case PromptAbort:
				e.previewTheme("", shown)
			case PromptValidate:
				// The command decides the theme, a failing one keeps the
				// current.
				e.previewTheme("", shown)
				if strings.TrimSpace(input) != "" {
					e.pushRegisterHistory(':', input)
				}

				e.runTyped(cx, input)
			}
		}).withHistory(':')
		e.Prompt.completer = e.completeTyped
		e.Prompt.docFn = typedDoc
		e.Prompt.recalculate()
	})
}

// pathCommands take file paths as arguments.
var pathCommands = map[string]bool{
	"open": true, "write": true, "write-quit": true, "vsplit": true, "hsplit": true,
	"new": true, "vsplit-new": true, "hsplit-new": true, "sudo-open": true, "sudo-write": true,
	"tail": true, "write-local": true, "write!": true, "write-quit!": true, "write-buffer-close": true,
	"write-buffer-close!": true, "read": true, "move": true, "move!": true,
}

// dirCommands complete directories only.
var dirCommands = map[string]bool{"change-current-directory": true, "push-directory": true}

// localPathCommands complete paths of the machine the editor runs on,
// also in a remote session.
var localPathCommands = map[string]bool{"write-local": true}

// typedCommandByName finds a command by a name or alias.
func typedCommandByName(name string) (typedCommand, bool) {
	for _, tc := range typedCommands {
		if slices.Contains(tc.names, name) {
			return tc, true
		}
	}

	return typedCommand{}, false
}

// typedDoc returns the description of the command named first on the
// line, with its aliases.
func typedDoc(input string) string {
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return ""
	}

	tc, ok := typedCommandByName(fields[0])
	if !ok {
		return ""
	}

	if len(tc.names) > 1 {
		return tc.doc + "\nAliases: " + strings.Join(tc.names[1:], ", ")
	}

	return tc.doc
}

// completeTyped proposes command names for the first word and file
// paths for the arguments of path commands.
func (e *Editor) completeTyped(input string) []PromptCompletion {
	runes := []rune(input)
	space := strings.IndexFunc(input, unicode.IsSpace)
	if space < 0 {
		return completeCommandName(input)
	}

	fields := strings.Fields(input)
	if len(fields) == 0 {
		return completeCommandName("")
	}

	tc, ok := typedCommandByName(fields[0])
	if !ok {
		return nil
	}

	start, quote := cmdline.LastArgStart(runes)
	typed := string(runes[start:])
	value := cmdline.Unescape(typed)
	if quote != 0 {
		// Inside quotes the text after the quote is the value, the
		// completion replaces it with an escaped form.
		value = typed[1:]
		if quote == '"' {
			value = cmdline.Unescape(value)
		}
	}

	switch tc.names[0] {
	case "theme":
		if e.ThemeNames != nil {
			return completeWords(e.ThemeNames(), typed, start, len(runes))
		}
	case "set-language":
		if e.Syntax != nil && e.Syntax.Languages() != nil {
			return completeWords(append([]string{"text"}, e.Syntax.Languages().Names()...), typed, start, len(runes))
		}
	case "task", "task-stop", "task-restart", "task-output":
		return completeWords(e.taskNameList(), typed, start, len(runes))
	case "set-option", "get-option", "toggle-option":
		if len(fields) == 1 || (len(fields) == 2 && start < len(runes)) {
			return completeWords(optionKeys(), typed, start, len(runes))
		}
	}

	if !pathCommands[tc.names[0]] && !dirCommands[tc.names[0]] {
		return nil
	}

	h, dir := e.Host, e.WorkingDir()
	if localPathCommands[tc.names[0]] {
		h, dir = host.Local{}, localDir()
	}

	comps := e.completePathOn(h, dir, value, start, len(runes))
	if dirCommands[tc.names[0]] {
		comps = slices.DeleteFunc(comps, func(c PromptCompletion) bool { return !strings.HasSuffix(c.Text, "/") })
	}

	for i := range comps {
		// A directory is a step on the way to a file, for :cd the goal.
		comps[i].Descend = strings.HasSuffix(comps[i].Text, "/") && !dirCommands[tc.names[0]]
		comps[i].Text = cmdline.Escape(comps[i].Text)
	}

	return comps
}

// completeWords fuzzy matches a fixed list of candidates.
func completeWords(words []string, typed string, start, end int) []PromptCompletion {
	pattern := fuzzy.Parse(typed)
	type scored struct {
		word  string
		score int
	}
	var out []scored
	for _, w := range words {
		if score, _, ok := pattern.Match(w); ok {
			out = append(out, scored{w, score})
		}
	}

	if !pattern.IsEmpty() {
		slices.SortStableFunc(out, func(a, b scored) int { return b.score - a.score })
	}

	comps := make([]PromptCompletion, len(out))
	for i, s := range out {
		comps[i] = PromptCompletion{Start: start, End: end, Text: s.word}
	}

	return comps
}

func completeCommandName(prefix string) []PromptCompletion {
	pattern := fuzzy.Parse(prefix)
	type scored struct {
		name  string
		score int
	}
	var out []scored
	for _, tc := range typedCommands {
		score, _, ok := pattern.Match(tc.names[0])
		if ok {
			out = append(out, scored{tc.names[0], score})
		}
	}

	if !pattern.IsEmpty() {
		slices.SortStableFunc(out, func(a, b scored) int { return b.score - a.score })
	}

	comps := make([]PromptCompletion, len(out))
	for i, s := range out {
		comps[i] = PromptCompletion{Start: 0, End: utf8.RuneCountInString(prefix), Text: s.name}
	}

	return comps
}

// completePathOn lists directory entries of h matching the typed path,
// with directories marked by a trailing separator. Relative paths start
// in cwd.
func (e *Editor) completePathOn(h host.Host, cwd, typed string, start, end int) []PromptCompletion {
	if typed == "~" {
		return []PromptCompletion{{Start: start, End: end, Text: "~/"}}
	}

	dir, base := typed, ""
	if !strings.HasSuffix(typed, "/") {
		dir, base = filepath.Split(typed)
	}

	expanded, _ := host.ExpandHome(h, dir)

	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(cwd, expanded)
	}

	entries, err := h.ReadDir(expanded)
	if err != nil {
		return nil
	}

	pattern := fuzzy.Parse(base)
	type scored struct {
		text  string
		score int
	}
	var out []scored
	for _, entry := range entries {
		name := entry.Name
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}

		score, _, ok := pattern.Match(name)
		if !ok {
			continue
		}

		if entry.IsDir() {
			name += "/"
		}

		out = append(out, scored{dir + name, score})
	}

	if !pattern.IsEmpty() {
		slices.SortStableFunc(out, func(a, b scored) int { return b.score - a.score })
	}

	comps := make([]PromptCompletion, len(out))
	for i, s := range out {
		comps[i] = PromptCompletion{Start: start, End: end, Text: s.text}
	}

	return comps
}

// runTyped executes a ":" command line.
func (e *Editor) runTyped(cx *Context, line string) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return
	}

	name, args := fields[0], fields[1:]
	if n, err := strconv.Atoi(name); err == nil && len(args) == 0 {
		// A bare number jumps to that line.
		if n < 1 {
			e.SetError("line numbers start at 1")

			return
		}

		cx.count = n
		e.execute(cx, "goto_line")

		return
	}

	tc, ok := typedCommandByName(name)
	if !ok {
		e.SetError("no such command: '%s'", name)

		return
	}

	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), name))
	switch {
	case tc.raw && rest != "":
		args = []string{rest}
	case len(args) > 0:
		// Quotes group words, variables such as %{buffer_name} expand
		// inside each argument and never split it.
		parts, err := cmdline.Split(rest)
		if err != nil {
			e.SetError("%v", err)

			return
		}

		args = make([]string, len(parts))
		for i, part := range parts {
			if args[i], err = e.expand(part); err != nil {
				e.SetError("%v", err)

				return
			}
		}
	}

	if err := tc.run(cx, args); err != nil {
		e.SetError("%v", err)
	}
}
