package editor

import (
	"errors"
	"fmt"

	"github.com/YouSysAdmin/duck-editor/internal/lsp"
)

func init() {
	register("symbol_picker", "Open symbol picker", symbolPicker)
	register("lsp_or_syntax_symbol_picker", "Open symbol picker", func(cx *Context) {
		// Without a server the tags of the syntax tree stand in.
		if cx.Editor.clientFor(cx.Editor.Doc(), featDocumentSymbols) == nil {
			syntaxSymbolPicker(cx)

			return
		}

		symbolPicker(cx)
	})
	register("workspace_symbol_picker", "Open workspace symbol picker", workspaceSymbolPicker)
	register("lsp_or_syntax_workspace_symbol_picker", "Open workspace symbol picker", func(cx *Context) {
		if cx.Editor.clientFor(cx.Editor.Doc(), featWorkspaceSymbols) == nil {
			syntaxWorkspaceSymbolPicker(cx)

			return
		}

		workspaceSymbolPicker(cx)
	})
}

// symbolPicker lists the symbols of the document.
func symbolPicker(cx *Context) {
	e := cx.Editor
	doc, client, ok := requireClient(cx, featDocumentSymbols)
	if !ok {
		return
	}

	client.DocumentSymbols(doc.uri, func(symbols []lsp.SymbolInformation, err error) {
		if err != nil {
			e.SetError("%v", err)

			return
		}

		entries := make([]symbolEntry, len(symbols))
		for i, s := range symbols {
			entries[i] = symbolEntry{info: s, client: client}
		}

		showSymbols(e, "Symbols", entries)
	})
}

// symbolEntry is a symbol with the server that reported it, positions
// are in that server's encoding.
type symbolEntry struct {
	info   lsp.SymbolInformation
	client *lsp.Client
}

// showSymbols opens a picker over entries that jumps to the chosen
// symbol.
func showSymbols(e *Editor, title string, entries []symbolEntry) {
	items := make([]PickerItem, 0, len(entries))
	cwd := e.WorkingDir()
	for i, entry := range entries {
		s := entry.info
		path := lsp.URIToPath(s.Location.URI)
		label := s.Name
		if s.ContainerName != "" {
			label = s.ContainerName + "." + s.Name
		}

		rel := path
		if r, ok := RelativeTo(cwd, path); ok {
			rel = r
		}

		items = append(items, PickerItem{
			Label: fmt.Sprintf("%-6s %s  %s:%d", symbolKind(s.Kind), label, rel, s.Location.Range.Start.Line+1),
			Path:  path,
			Line:  s.Location.Range.Start.Line,
			Index: i,
		})
	}

	p := NewPicker(title, items, func(cx *Context, item PickerItem, action PickerAction) {
		entry := entries[item.Index]
		cx.Editor.jumpToLocation(entry.info.Location, entry.client, actionFor(action))
	})
	e.openPicker(p)
}

// workspaceSymbolPicker asks every server that offers workspace symbols
// and shows the merged answers once all of them replied.
func workspaceSymbolPicker(cx *Context) {
	e := cx.Editor
	doc, _, ok := requireClient(cx, featWorkspaceSymbols)
	if !ok {
		return
	}

	clients := doc.clientsFor(featWorkspaceSymbols)
	e.openPrompt("symbol:", func(cx *Context, input string, ev PromptEvent) {
		if ev != PromptValidate {
			return
		}

		var entries []symbolEntry
		var errs []error
		seen := map[string]bool{}
		pending := len(clients)
		for _, client := range clients {
			client.WorkspaceSymbols(input, func(symbols []lsp.SymbolInformation, err error) {
				pending--
				if err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", client.Name, err))
				}

				for _, s := range symbols {
					// Two servers often know the same symbol.
					key := fmt.Sprintf("%s|%s|%d|%d", s.Name, s.Location.URI, s.Location.Range.Start.Line, s.Location.Range.Start.Character)
					if !seen[key] {
						seen[key] = true
						entries = append(entries, symbolEntry{info: s, client: client})
					}
				}

				if pending > 0 {
					return
				}

				if len(entries) == 0 && len(errs) > 0 {
					e.SetError("%v", errors.Join(errs...))

					return
				}

				showSymbols(e, "Workspace symbols", entries)
			})
		}
	})
}

var symbolKinds = []string{"", "file", "module", "ns", "pkg", "class", "method", "prop", "field", "ctor", "enum", "iface", "func", "var", "const", "str", "num", "bool", "array", "obj", "key", "null", "member", "struct", "event", "op", "tparam"}

// symbolKind returns the name of an LSP symbol kind.
func symbolKind(k int) string {
	if k > 0 && k < len(symbolKinds) {
		return symbolKinds[k]
	}

	return "?"
}
