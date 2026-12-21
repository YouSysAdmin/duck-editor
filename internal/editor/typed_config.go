package editor

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/config"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/keymap"
	"github.com/YouSysAdmin/duck-editor/internal/syntax"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"set-language", "lang"}, doc: "Set the language of current buffer (show current language if no value specified)", run: setLanguage},
		typedCommand{names: []string{"encoding"}, doc: "Show the encoding, only UTF-8 can be set", run: func(cx *Context, args []string) error {
			if len(args) == 0 {
				cx.Editor.SetStatus("UTF-8")

				return nil
			}

			if strings.EqualFold(args[0], "utf-8") || strings.EqualFold(args[0], "utf8") {
				return nil
			}

			return cmdError("only UTF-8 is supported")
		}},
		typedCommand{names: []string{"line-ending"}, doc: "Set the document's default line ending. Options: crlf, lf", run: lineEnding},
		typedCommand{names: []string{"indent-style"}, doc: "Set the indentation style for editing. ('t' for tabs or 1-16 for number of spaces.)", run: indentStyle},
		typedCommand{names: []string{"config-open"}, doc: "Open the user config.yaml file", run: func(cx *Context, _ []string) error {
			_, err := cx.Editor.OpenLocal(filepath.Join(config.Dir(), "config.yaml"), ActionReplace)

			return err
		}},
		typedCommand{names: []string{"config-open-workspace"}, doc: "Open the workspace .duck/config.yaml file", run: func(cx *Context, _ []string) error {
			dir := cx.Editor.workspaceConfigDir()
			if dir == "" {
				dir = filepath.Join(cx.Editor.workspaceRoot(), ".duck")
			}

			_, err := cx.Editor.Open(filepath.Join(dir, "config.yaml"), ActionReplace)

			return err
		}},
		typedCommand{names: []string{"config-reload"}, doc: "Refresh user config", run: func(cx *Context, _ []string) error {
			return cx.Editor.ReloadConfig()
		}},
		typedCommand{names: []string{"theme"}, doc: "Change the editor theme (show current theme if no name specified)", run: func(cx *Context, args []string) error {
			e := cx.Editor
			if len(args) == 0 {
				name := e.Config.Theme
				if name == "" {
					name = "default"
				}

				e.SetStatus("%s", name)

				return nil
			}

			if len(args) > 1 {
				return cmdError("theme takes one name")
			}

			// The name becomes the current theme once it loaded.
			name := args[0]
			e.themes.request = &name

			return nil
		}},
		typedCommand{names: []string{"set-option", "set"}, doc: "Set a config option at runtime. For example to disable smart case search, use `:set search.smart-case false`", run: func(cx *Context, args []string) error {
			if len(args) < 2 {
				return errArgument("set-option", "a key and a value")
			}

			return cx.Editor.setOption(args[0], strings.Join(args[1:], " "))
		}},
		typedCommand{names: []string{"get-option", "get"}, doc: "Get the current value of a config option", run: func(cx *Context, args []string) error {
			if len(args) != 1 {
				return errArgument("get-option", "a key")
			}

			field, err := cx.Editor.optionField(args[0])
			if err != nil {
				return err
			}

			cx.Editor.SetStatus("%s", cx.Editor.optionString(field))

			return nil
		}},
		typedCommand{names: []string{"toggle-option", "toggle"}, doc: "Toggle a config option at runtime. For example to toggle smart case search, use `:toggle search.smart-case`", run: func(cx *Context, args []string) error {
			if len(args) < 1 {
				return errArgument("toggle-option", "a key")
			}

			return cx.Editor.toggleOption(args[0], args[1:])
		}},
	)
}

func setLanguage(cx *Context, args []string) error {
	e := cx.Editor
	doc := e.Doc()
	if len(args) == 0 {
		name := "text"
		if doc.language != nil {
			name = doc.language.Name
		}

		e.SetStatus("%s", name)

		return nil
	}

	return e.SetLanguageOf(doc, args[0])
}

// SetLanguageOf sets the language of a document by name, "text" for
// none.
func (e *Editor) SetLanguageOf(doc *Document, name string) error {
	if e.Syntax == nil || e.Syntax.Languages() == nil {
		return cmdError("no language configuration loaded")
	}

	if name == "text" {
		doc.language = nil
		e.installSyntax(doc, nil)

		return nil
	}

	lang, ok := e.Syntax.Languages().Get(name)
	if !ok {
		return cmdError("unknown language " + name)
	}

	if doc.tail != nil {
		// A tail buffer keeps no tree, see windowHighlights.
		doc.language = lang

		return nil
	}

	e.attachLanguage(doc, lang)

	return nil
}

func lineEnding(cx *Context, args []string) error {
	e := cx.Editor
	doc := e.Doc()
	if len(args) == 0 {
		e.SetStatus("%s", lineEndingName(doc.LineEnding()))

		return nil
	}

	var le buffer.LineEnding
	switch strings.ToLower(args[0]) {
	case "lf":
		le = buffer.LF
	case "crlf":
		le = buffer.CRLF
	default:
		return cmdError("invalid line ending " + args[0] + ", options: lf, crlf")
	}

	doc.lineEnding = le
	// Rewrite every existing line ending to the new one.
	text := doc.Text()
	var changes []edit.Change
	for i := range text.LenLines() {
		line := text.Line(i)
		cur := buffer.LineEndingOf(line)
		if cur == "" || cur == le {
			continue
		}

		end := text.LineToChar(i) + charCount(line)
		changes = append(changes, edit.Change{From: end - cur.Len(), To: end, Text: string(le)})
	}

	if len(changes) > 0 {
		tx := edit.ChangeText(text, changes)
		doc.Apply(&tx)
	}

	return nil
}

func lineEndingName(le buffer.LineEnding) string {
	if le == buffer.CRLF {
		return "crlf"
	}

	return "lf"
}

func indentStyle(cx *Context, args []string) error {
	e := cx.Editor
	doc := e.Doc()
	if len(args) == 0 {
		if doc.indent.Tabs {
			e.SetStatus("tabs")
		} else {
			e.SetStatus("%d spaces", doc.indent.Width)
		}

		return nil
	}

	switch arg := strings.ToLower(args[0]); arg {
	case "t", "tab", "tabs":
		doc.indent = IndentStyle{Tabs: true}
	default:
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 || n > 16 {
			return cmdError("invalid indent style, use t or a number from 1 to 16")
		}

		doc.indent = IndentStyle{Width: n}
	}

	doc.indentDetected = true

	return nil
}

// ReloadConfig re-reads config.yaml and applies keys, options and theme.
func (e *Editor) ReloadConfig() error {
	wsDir := e.workspaceConfigDir()
	cfg, err := config.LoadSources(ConfigFiles(e.Host, wsDir, "config.yaml")...)
	if err != nil {
		return err
	}

	e.Config = cfg
	e.Keymaps = keymap.New(cfg.Keys)
	e.applyOptions()
	if e.Syntax != nil {
		if langs, err := syntax.LoadLanguageFiles(ConfigFiles(e.Host, wsDir, "languages.yaml")...); err == nil {
			e.reloadLanguages(langs)
		} else {
			e.SetError("%v", err)
		}
	}

	theme := cfg.Theme
	e.themes.request = &theme
	e.SetStatus("config reloaded")

	return nil
}
