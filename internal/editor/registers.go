package editor

import (
	"strconv"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/clipboard"
	"github.com/YouSysAdmin/duck-editor/internal/config"
	"github.com/YouSysAdmin/duck-editor/internal/keymap"
)

// Clipboard registers, backed by the system clipboard.
const (
	clipboardRegister = '+'
	primaryRegister   = '*'
)

// Clipboard returns the active provider, detecting one on first use.
func (e *Editor) Clipboard() clipboard.Provider {
	if e.clipboard == nil {
		e.clipboard = e.configuredClipboard()
	}

	return e.clipboard
}

// SetClipboard replaces the provider, used by the UI and tests.
func (e *Editor) SetClipboard(p clipboard.Provider) {
	e.clipboard = p
}

func (e *Editor) configuredClipboard() clipboard.Provider {
	cfg := e.Config.Editor.ClipboardProvider
	if cfg.Custom {
		command := func(c config.ClipboardCommand) clipboard.Command {
			return clipboard.Command{Command: c.Command, Args: c.Args}
		}

		return &clipboard.Custom{
			Yank: command(cfg.Yank), Paste: command(cfg.Paste),
			PrimaryYank: command(cfg.PrimaryYank), PrimaryPaste: command(cfg.PrimaryPaste),
		}
	}

	if cfg.Name != "" {
		if p, ok := clipboard.Named(cfg.Name); ok {
			return e.withTerminalFallback(p)
		}

		e.SetError("unknown clipboard provider %q", cfg.Name)
	}

	return e.withTerminalFallback(clipboard.Detect())
}

// withTerminalFallback queues the writes of the terminal escape provider
// so the UI can send them to the terminal.
func (e *Editor) withTerminalFallback(p clipboard.Provider) clipboard.Provider {
	if mem, ok := p.(*clipboard.Memory); ok && mem.Title == "termcode" {
		mem.OnSet = func(text string) { e.ask.clipboardWrites = append(e.ask.clipboardWrites, text) }
	}

	return p
}

// TakeClipboardWrites returns the texts the terminal escape provider
// stored since the last call.
func (e *Editor) TakeClipboardWrites() []string {
	out := e.ask.clipboardWrites
	e.ask.clipboardWrites = nil

	return out
}

// writeRegister stores values. The clipboard registers also copy the
// values joined by newlines to the system clipboard, the black hole
// register discards everything.
func (e *Editor) writeRegister(reg rune, values []string) error {
	switch reg {
	case '_':
		return nil
	case clipboardRegister, primaryRegister:
		if err := e.Clipboard().Set(reg == primaryRegister, strings.Join(values, "\n")); err != nil {
			return err
		}
	}

	e.Registers[reg] = values

	return nil
}

// readRegister returns the values of a register. The clipboard registers
// read the system clipboard and keep the yanked split when the contents
// still match, so multiple cursors paste back their own pieces.
func (e *Editor) readRegister(reg rune) ([]string, bool) {
	switch reg {
	case '_':
		return nil, false
	case clipboardRegister, primaryRegister:
		content, err := e.Clipboard().Get(reg == primaryRegister)
		if err != nil {
			e.SetError("%v", err)

			return nil, false
		}

		if cached := e.Registers[reg]; len(cached) > 0 && strings.Join(cached, "\n") == content {
			return cached, true
		}

		if content == "" {
			return nil, false
		}

		return []string{content}, true
	case '%':
		return []string{e.docName(e.Doc())}, true
	case '.':
		doc := e.Doc()

		return doc.Selection().Fragments(doc.Text()), true
	case '#':
		n := e.Doc().Selection().Len()
		out := make([]string, n)
		for i := range n {
			out[i] = strconv.Itoa(i + 1)
		}

		return out, true
	}

	values, ok := e.Registers[reg]

	return values, ok && len(values) > 0
}

func init() {
	register("copy_between_registers", "Copy between two registers", copyBetweenRegisters)
}

// copyBetweenRegisters reads a source and a destination register key.
func copyBetweenRegisters(cx *Context) {
	e := cx.Editor
	e.SetStatus("copy from register:")
	cx.OnNextKey(func(cx *Context, key keymap.Key) {
		src, ok := key.Char()
		if !ok {
			return
		}

		values, ok := e.readRegister(src)
		if !ok {
			e.SetError("register %c is empty", src)

			return
		}

		e.SetStatus("copy register %c to:", src)
		cx.OnNextKey(func(cx *Context, key keymap.Key) {
			dst, ok := key.Char()
			if !ok {
				return
			}

			if err := e.writeRegister(dst, values); err != nil {
				e.SetError("%v", err)

				return
			}

			e.SetStatus("copied register %c to %c", src, dst)
		})
	})
}
