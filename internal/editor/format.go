package editor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/host"
	"github.com/YouSysAdmin/duck-editor/internal/lsp"
	"github.com/YouSysAdmin/duck-editor/internal/syntax"
)

func init() {
	register("format_selections", "Format document", func(cx *Context) { formatDocument(cx.Editor, nil) })

	typedCommands = append(typedCommands, typedCommand{
		names: []string{"format", "fmt"},
		doc:   "Format the file using an external formatter or language server",
		run: func(cx *Context, _ []string) error {
			formatDocument(cx.Editor, nil)

			return nil
		},
	})
}

// formatDocument formats with the first installed formatter command,
// then a language server, then the first installed fallback command, and
// applies the edits. then runs after the edits are applied or when
// formatting is unavailable.
func formatDocument(e *Editor, then func()) {
	doc := e.Doc()
	if f, ok := e.pickFormatter(doc, false); ok {
		e.formatExternal(doc, f, then)

		return
	}

	client := e.clientFor(doc, featFormat)
	if client == nil {
		if f, ok := e.pickFormatter(doc, true); ok {
			e.formatExternal(doc, f, then)

			return
		}

		if then == nil {
			e.SetError("no formatter available for this buffer")
		} else {
			then()
		}

		return
	}

	docID := doc.ID
	version := doc.version
	params := lsp.DocumentFormattingParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: doc.uri},
		Options:      lsp.FormattingOptions{TabSize: doc.TabWidth(), InsertSpaces: !doc.Indent().Tabs},
	}
	client.Formatting(params, func(edits []lsp.TextEdit, err error) {
		cur, ok := e.Docs[docID]
		if !ok {
			return
		}

		switch {
		case err != nil:
			e.SetError("formatting failed: %v", err)
		case cur.version != version:
			e.SetError("formatting skipped, the text changed meanwhile")
		case len(edits) > 0:
			// Some servers send the whole file as one edit, which would
			// move every cursor. Only the lines that changed are replaced.
			tx := lsp.TransactionFromEdits(cur.Text(), edits, client.Encoding)
			next := cur.Text()
			if tx.Apply(&next) {
				replaceByLines(cur, next.String())
				cur.AppendChangesToHistory()
			}
		}

		if then != nil {
			then()
		}
	})
}

// formatExternal pipes the text through the language formatter command
// in the background and applies the result as a line diff so selections
// survive.
func (e *Editor) formatExternal(doc *Document, f syntax.Formatter, then func()) {
	docID := doc.ID
	edits := doc.edits
	text := doc.Text()
	input := text.String()
	// Formatters look for their config from the working directory, so
	// they run in the project root of the file.
	dir := ""
	if doc.Path() != "" {
		dir = lspRoot(e.hostOf(doc), doc.Path(), doc.language)
	}

	// {file} names the file, so a formatter finds its config and picks
	// the parser. An unnamed buffer stands in the working directory.
	file := doc.Path()
	if file == "" {
		file = e.absPath("untitled")
	}

	args := expandFile(f.Args, file)
	h := e.hostOf(doc)
	e.queueJob(context.Background(), func(ctx context.Context, emit func(JobResult)) {
		// A hung formatter must not hold up the save for good.
		ctx, cancel := context.WithTimeout(ctx, shellTimeout)
		defer cancel()

		stdout, stderr, err := h.Run(ctx, host.Command{Name: f.Command, Args: args, Dir: dir, Stdin: []byte(input)})
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("no answer within %s", shellTimeout)
		}

		emit(func(e *Editor) {
			cur, ok := e.Docs[docID]
			if !ok {
				return
			}

			switch {
			case err != nil:
				msg := strings.TrimSpace(string(stderr))
				if msg == "" {
					msg = err.Error()
				}

				e.SetError("formatter %s failed: %s", f.Command, firstLines(msg, 3))
			case cur.edits != edits:
				e.SetError("formatting skipped, the text changed meanwhile")
			case len(stdout) == 0 && strings.TrimSpace(input) != "":
				// A formatter that writes nothing, or writes the file in
				// place, must not empty the buffer.
				e.SetError("formatter %s printed nothing, the text is left as it is", f.Command)
			default:
				replaceByLines(cur, string(stdout))
				cur.AppendChangesToHistory()
			}

			if then != nil {
				then()
			}
		})
	})
}

// hasFormatter reports whether the language of doc names a formatter
// command installed on the host of the file, fallback ones included.
func (e *Editor) hasFormatter(doc *Document) bool {
	_, primary := e.pickFormatter(doc, false)
	_, fallback := e.pickFormatter(doc, true)

	return primary || fallback
}

// pickFormatter returns the first formatter command of doc installed on
// the host of the file, among the fallback ones or the others. A missing
// one is skipped, like a missing server.
func (e *Editor) pickFormatter(doc *Document, fallback bool) (syntax.Formatter, bool) {
	if doc.language == nil {
		return syntax.Formatter{}, false
	}

	h, dir := e.hostOf(doc), e.commandDir(doc)
	for _, f := range doc.language.Formatters {
		if f.Fallback != fallback {
			continue
		}

		if path, ok := findCommand(h, dir, f.Command, f.Paths); ok {
			f.Command = path

			return f, true
		}
	}

	return syntax.Formatter{}, false
}

// commandDir is the directory the commands of doc are looked up from,
// the one of the file or the working directory for a buffer without a
// path.
func (e *Editor) commandDir(doc *Document) string {
	if doc.Path() == "" {
		return e.WorkingDir()
	}

	return filepath.Dir(doc.Path())
}

// findCommand returns the program to run for command: the first of paths
// holding it, then PATH. A relative path is tried in dir and every
// directory above it up to the nearest repository root, nearest first.
func findCommand(h host.Host, dir, command string, paths []string) (string, bool) {
	if len(paths) > 0 && !strings.ContainsRune(command, '/') {
		if path, ok := searchPaths(h, dir, paths, command); ok {
			return path, true
		}
	}

	if _, err := h.LookPath(command); err != nil {
		return "", false
	}

	return command, true
}

// searchPaths finds the command name in paths. A relative path is tried
// in dir and its parents up to the nearest repository root.
func searchPaths(h host.Host, dir string, paths []string, name string) (string, bool) {
	var dirs []string
	for d := dir; d != ""; d = filepath.Dir(d) {
		dirs = append(dirs, d)
		if filepath.Dir(d) == d {
			break
		}
	}

	// One lookup holds the .git markers of dirs, then the candidates of
	// every path: one for an absolute path, one per dir for a relative one.
	lookup := make([]string, 0, len(dirs)*(len(paths)+1))
	for _, d := range dirs {
		lookup = append(lookup, filepath.Join(d, ".git"))
	}

	type group struct {
		files    []string
		relative bool
	}

	groups := make([]group, len(paths))
	for i, p := range paths {
		p, _ = host.ExpandHome(h, p)
		if filepath.IsAbs(p) {
			groups[i].files = []string{filepath.Join(p, name)}
		} else {
			groups[i].relative = true
			for _, d := range dirs {
				groups[i].files = append(groups[i].files, filepath.Join(d, p, name))
			}
		}

		lookup = append(lookup, groups[i].files...)
	}

	found, _ := h.Exists(lookup)
	if len(found) != len(lookup) {
		return "", false
	}

	// Directories above the nearest repository root belong to another
	// project, a tool there never wins.
	limit := len(dirs)
	if i := slices.Index(found[:len(dirs)], true); i >= 0 {
		limit = i + 1
	}

	at := len(dirs)
	for _, g := range groups {
		for k, path := range g.files {
			if found[at+k] && (!g.relative || k < limit) {
				return path, true
			}
		}

		at += len(g.files)
	}

	return "", false
}

// expandFile replaces {file} in args with path.
func expandFile(args []string, path string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = strings.ReplaceAll(a, "{file}", path)
	}

	return out
}
