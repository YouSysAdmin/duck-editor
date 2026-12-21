package editor

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
	rt "github.com/YouSysAdmin/duck-editor/runtime"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"echo"}, doc: "Prints the given arguments to the statusline", run: func(cx *Context, args []string) error {
			cx.Editor.SetStatus("%s", strings.Join(args, " "))

			return nil
		}},
		typedCommand{names: []string{"noop"}, doc: "Does nothing", run: func(*Context, []string) error { return nil }},
		typedCommand{names: []string{"redraw"}, doc: "Clear and re-render the whole UI", run: func(cx *Context, _ []string) error {
			cx.Editor.ask.redraw = true

			return nil
		}},
		typedCommand{names: []string{"character-info", "char"}, doc: "Get info about the character under the primary cursor", run: characterInfo},
		typedCommand{names: []string{"tree-sitter-scopes"}, doc: "Display tree sitter scopes, primarily for theming and development", run: func(cx *Context, _ []string) error {
			e := cx.Editor
			doc := e.Doc()
			if doc.syntax == nil {
				return cmdError("syntax tree is not available on this buffer")
			}

			scopes := doc.syntax.Scopes(doc.Text(), doc.Selection().Primary().Cursor(doc.Text()))
			e.Popup = &Popup{Lines: ui.PlainLines(scopes)}

			return nil
		}},
		typedCommand{names: []string{"tree-sitter-highlight-name"}, doc: "Display the theme scope names under the cursor", run: func(cx *Context, _ []string) error {
			e := cx.Editor
			doc := e.Doc()
			if doc.syntax == nil {
				return cmdError("syntax tree is not available on this buffer")
			}

			names := doc.syntax.HighlightNamesAt(doc.Text(), doc.Selection().Primary().Cursor(doc.Text()))
			if len(names) == 0 {
				e.SetStatus("no highlight at cursor")

				return nil
			}

			e.SetStatus("%s", strings.Join(names, " "))

			return nil
		}},
		typedCommand{names: []string{"tree-sitter-subtree", "ts-subtree"}, doc: "Display the smallest tree-sitter subtree that spans the primary selection", run: func(cx *Context, _ []string) error {
			e := cx.Editor
			doc := e.Doc()
			if doc.syntax == nil {
				return cmdError("syntax tree is not available on this buffer")
			}

			sexp := doc.syntax.Subtree(doc.Text(), doc.Selection().Primary())
			e.Popup = &Popup{Lines: ui.PlainLines(strings.Split(prettySexp(sexp), "\n"))}

			return nil
		}},
		typedCommand{names: []string{"tree-sitter-layers"}, doc: "Display the parsed language layers of the current buffer", run: func(cx *Context, _ []string) error {
			e := cx.Editor
			doc := e.Doc()
			if doc.syntax == nil {
				return cmdError("syntax tree is not available on this buffer")
			}

			e.Popup = &Popup{Lines: ui.PlainLines(doc.syntax.Layers())}

			return nil
		}},
		typedCommand{names: []string{"help", "h"}, doc: "Open the help page", run: func(cx *Context, _ []string) error {
			data, err := rt.FS.ReadFile("help.md")
			if err != nil {
				return err
			}

			e := cx.Editor
			doc := e.NewScratch(ActionReplace)
			if e.Syntax != nil && e.Syntax.Languages() != nil {
				if lang, ok := e.Syntax.Languages().Get("markdown"); ok {
					e.attachLanguage(doc, lang)
				}
			}

			tx := edit.ChangeText(doc.Text(), []edit.Change{{From: 0, To: 0, Text: string(data)}})
			doc.Apply(&tx)
			doc.AppendChangesToHistory()
			doc.SetSelection(edit.PointSelection(0))
			doc.markSaved()

			return nil
		}},
		typedCommand{names: []string{"messages"}, doc: "Open the recent messages", run: openMessages},
		typedCommand{names: []string{"log-open"}, doc: "Open the log file", run: func(cx *Context, _ []string) error {
			path := LogFile()
			if path == "" {
				return cmdError("logging is off")
			}

			_, err := cx.Editor.OpenLocal(path, ActionReplace)

			return err
		}},
	)
}

func characterInfo(cx *Context, _ []string) error {
	e := cx.Editor
	doc := e.Doc()
	text := doc.Text()
	start := doc.Selection().Primary().Cursor(text)
	if start >= text.Len() {
		return cmdError("no character under cursor")
	}

	end := text.NextGraphemeBoundary(start)
	grapheme := text.Slice(start, end)
	first, _ := utf8.DecodeRuneInString(grapheme)
	var printable, codes, bytesHex []string
	for _, ch := range grapheme {
		switch {
		case ch == '\n':
			printable = append(printable, "\\n")
		case ch == '\t':
			printable = append(printable, "\\t")
		case unicode.IsControl(ch):
			printable = append(printable, fmt.Sprintf("\\x%02x", ch))
		default:
			printable = append(printable, string(ch))
		}

		codes = append(codes, fmt.Sprintf("U+%04X", ch))
		var buf [4]byte
		n := utf8.EncodeRune(buf[:], ch)
		for _, b := range buf[:n] {
			bytesHex = append(bytesHex, fmt.Sprintf("%02X", b))
		}
	}

	e.SetStatus("\"%s\" (%s) Dec %d Hex %s", strings.Join(printable, ""), strings.Join(codes, " "), first, strings.Join(bytesHex, " "))

	return nil
}

// prettySexp indents an S-expression one node per line.
func prettySexp(s string) string {
	var sb strings.Builder
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '(':
			if sb.Len() > 0 {
				sb.WriteByte('\n')
				sb.WriteString(strings.Repeat("  ", depth))
			}

			sb.WriteByte('(')
			depth++
		case ')':
			depth--
			sb.WriteByte(')')
		case ' ':
			if i+1 < len(s) && s[i+1] == '(' {
				continue
			}

			sb.WriteByte(' ')
		default:
			sb.WriteByte(s[i])
		}
	}

	return sb.String()
}
