package editor

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/lsp"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

func init() {
	register("select_references_to_symbol_under_cursor", "Select symbol references", selectReferences)
	register("goto_definition", "Goto definition", func(cx *Context) {
		gotoLocations(cx, "textDocument/definition", featGotoDefinition)
	})
	register("goto_definition_hsplit", "Goto definition in a split below", func(cx *Context) {
		gotoLocationsIn(cx, "textDocument/definition", featGotoDefinition, ActionHorizontalSplit)
	})
	register("goto_definition_vsplit", "Goto definition in a split to the right", func(cx *Context) {
		gotoLocationsIn(cx, "textDocument/definition", featGotoDefinition, ActionVerticalSplit)
	})
	register("goto_declaration", "Goto declaration", func(cx *Context) {
		gotoLocations(cx, "textDocument/declaration", featGotoDeclaration)
	})
	register("goto_type_definition", "Goto type definition", func(cx *Context) {
		gotoLocations(cx, "textDocument/typeDefinition", featGotoType)
	})
	register("goto_implementation", "Goto implementation", func(cx *Context) {
		gotoLocations(cx, "textDocument/implementation", featGotoImpl)
	})
	register("goto_reference", "Goto references", func(cx *Context) {
		e := cx.Editor
		doc, client, ok := requireClient(cx, featGotoReference)
		if !ok {
			return
		}

		params := lsp.ReferenceParams{TextDocumentPositionParams: e.lspPosition(doc, client)}
		params.Context.IncludeDeclaration = true
		client.Locations("textDocument/references", params, func(locs []lsp.Location, err error) {
			showLocations(e, client, "References", locs, err)
		})
	})
	register("hover", "Show docs for item under cursor", hover)
	register("rename_symbol", "Rename symbol", renameSymbol)
	register("code_action", "Perform code action", codeAction)

	typedCommands = append(typedCommands, typedCommand{
		names: []string{"lsp-stop"},
		doc:   "Stops the language servers that are used by the current doc",
		run: func(cx *Context, _ []string) error {
			e := cx.Editor
			if _, stopped := e.stopDocServers(e.Doc()); !stopped {
				return cmdError("no language server running for this buffer")
			}

			return nil
		},
	}, typedCommand{
		names: []string{"lsp-restart"},
		doc:   "Restarts the language servers used by the current doc, also after they stopped or failed",
		run: func(cx *Context, _ []string) error {
			e := cx.Editor
			doc := e.Doc()
			if doc.language == nil || len(doc.language.LanguageServers) == 0 {
				return cmdError("no language server configured for this buffer")
			}

			if e.lspDisabled || !e.Config.Editor.LSP.Enable {
				return cmdError("language servers are disabled, lsp.enable is off")
			}

			affected, _ := e.stopDocServers(doc)
			// Documents of the language whose servers went away earlier
			// get them back too.
			for _, d := range e.documentsByID() {
				if d.language == doc.language && len(d.clients) == 0 && !slices.Contains(affected, d) {
					affected = append(affected, d)
				}
			}

			for _, name := range doc.language.LanguageServers {
				delete(e.serverStops, name)
			}

			for _, d := range affected {
				e.attachLSP(d)
			}

			return nil
		},
	})
}

// stopDocServers shuts down the servers of a document and detaches them
// from every document, returning the documents that lost one and
// whether there was any.
func (e *Editor) stopDocServers(doc *Document) ([]*Document, bool) {
	clients := doc.Clients()
	var affected []*Document
	for _, client := range clients {
		for _, d := range e.documentsByID() {
			if slices.ContainsFunc(d.clients, func(dc docClient) bool { return dc.client == client }) && !slices.Contains(affected, d) {
				affected = append(affected, d)
			}
		}

		found := false
		for key, c := range e.lspClients {
			if c == client {
				e.stopClient(key, client)
				found = true
			}
		}

		if !found {
			// A client the exit handler already forgot still has to go.
			for _, d := range e.documentsByID() {
				d.removeClient(client)
			}

			client.Stop()
		}
	}

	return affected, len(clients) > 0
}

// requireClient returns the server offering a feature for the current
// document, reporting when there is none.
func requireClient(cx *Context, feature string) (*Document, *lsp.Client, bool) {
	doc := cx.Editor.Doc()
	client := cx.Editor.clientFor(doc, feature)
	if client == nil {
		switch {
		case len(doc.clients) == 0:
			cx.Editor.SetError("no language server available for this buffer")
		case !slices.ContainsFunc(doc.clients, func(dc docClient) bool { return dc.client.Ready() }):
			cx.Editor.SetError("language server is still starting")
		default:
			cx.Editor.SetError("no language server supports %s", feature)
		}

		return nil, nil, false
	}

	return doc, client, true
}

// jumpToLocation opens the location and selects its range.
func (e *Editor) jumpToLocation(loc lsp.Location, client *lsp.Client, action Action) {
	path := lsp.URIToPath(loc.URI)
	if path == "" {
		e.SetError("unsupported location %s", loc.URI)

		return
	}

	e.pushJump()
	if _, err := e.Open(path, action); err != nil {
		e.SetError("%v", err)

		return
	}

	doc := e.Doc()
	r, ok := lsp.LSPToRange(doc.Text(), loc.Range, client.Encoding)
	if !ok {
		return
	}

	doc.SetSelection(edit.SingleSelection(r.Anchor, r.Head))
	e.ensureCursorInViewCenter()
}

// locationLabel formats a location as a picker row: the path relative
// to the working directory, line, column and the text of the line.
func locationLabel(e *Editor, loc lsp.Location) string {
	path := lsp.URIToPath(loc.URI)
	rel := path
	if cwd := e.WorkingDir(); strings.HasPrefix(path, cwd+"/") {
		rel = strings.TrimPrefix(path, cwd+"/")
	}

	snippet := ""
	if doc, ok := e.DocumentByPath(path); ok && loc.Range.Start.Line < doc.LineCount() {
		snippet = strings.TrimSpace(doc.Line(loc.Range.Start.Line))
	} else if preview := e.PreviewDocument(path); preview != nil && loc.Range.Start.Line < preview.LineCount() {
		snippet = strings.TrimSpace(preview.Line(loc.Range.Start.Line))
	}

	return fmt.Sprintf("%s:%d:%d %s", rel, loc.Range.Start.Line+1, loc.Range.Start.Character+1, snippet)
}

// showLocations jumps to a single location or opens a picker.
func showLocations(e *Editor, client *lsp.Client, title string, locs []lsp.Location, err error) {
	showLocationsIn(e, client, title, locs, err, ActionReplace)
}

// showLocationsIn is showLocations with the action for a single one.
func showLocationsIn(e *Editor, client *lsp.Client, title string, locs []lsp.Location, err error, action Action) {
	if err != nil {
		e.SetError("%v", err)

		return
	}

	switch len(locs) {
	case 0:
		e.SetError("no %s found", strings.ToLower(title))
	case 1:
		e.jumpToLocation(locs[0], client, action)
	default:
		items := make([]PickerItem, 0, len(locs))
		for i, loc := range locs {
			path := lsp.URIToPath(loc.URI)
			items = append(items, PickerItem{Label: locationLabel(e, loc), Path: path, Line: loc.Range.Start.Line, Index: i})
		}

		p := NewPicker(title, items, func(cx *Context, item PickerItem, action PickerAction) {
			cx.Editor.jumpToLocation(locs[item.Index], client, actionFor(action))
		})
		e.openPicker(p)
	}
}

// gotoLocations asks the server for locations of the symbol under the
// cursor and jumps in the focused view.
func gotoLocations(cx *Context, method, feature string) {
	gotoLocationsIn(cx, method, feature, ActionReplace)
}

// gotoLocationsIn jumps to a single location as action says, several
// open in a picker.
func gotoLocationsIn(cx *Context, method, feature string, action Action) {
	e := cx.Editor
	doc, client, ok := requireClient(cx, feature)
	if !ok {
		return
	}

	// The answer lands in the view that asked, also when the focus moved
	// to another split meanwhile.
	title := strings.TrimPrefix(method, "textDocument/")
	origin := e.Focus
	client.Locations(method, e.lspPosition(doc, client), func(locs []lsp.Location, err error) {
		if _, ok := e.Views[origin]; !ok {
			return
		}

		e.focusView(origin)
		showLocationsIn(e, client, title, locs, err, action)
	})
}

func hover(cx *Context) {
	e := cx.Editor
	doc := e.Doc()
	diags := diagnosticLines(doc)
	client := e.clientFor(doc, featHover)
	if client == nil {
		// Without a server the diagnostics under the cursor still show.
		if len(diags) > 0 {
			e.Popup = &Popup{Lines: ui.PlainLines(diags)}

			return
		}

		requireClient(cx, featHover)

		return
	}

	client.Hover(e.lspPosition(doc, client), func(h *lsp.Hover, err error) {
		if err != nil {
			e.SetError("%v", err)

			return
		}

		var text []ui.Line
		if h != nil {
			text = hoverLines(h)
		}

		lines := ui.PlainLines(diags)
		if len(text) > 0 {
			if len(lines) > 0 {
				lines = append(lines, ui.Line{})
			}

			lines = append(lines, text...)
		}

		if len(lines) == 0 {
			e.SetStatus("no hover information")

			return
		}

		e.Popup = &Popup{Lines: lines}
	})
}

// hoverLines lays the hover contents out for the popup: markdown is
// rendered, plain text and marked code are shown as they are.
func hoverLines(h *lsp.Hover) []ui.Line {
	var out []ui.Line
	var mc lsp.MarkupContent
	var str string
	var many []jsontext.Value
	switch {
	case json.Unmarshal(h.Contents, &mc) == nil && mc.Value != "":
		if mc.Kind == "plaintext" {
			out = ui.PlainLines(strings.Split(mc.Value, "\n"))
		} else {
			out = ui.Markdown(mc.Value)
		}
	case json.Unmarshal(h.Contents, &str) == nil:
		out = ui.Markdown(str)
	case json.Unmarshal(h.Contents, &many) == nil:
		for _, raw := range many {
			var s string
			var marked struct {
				Language string `json:"language"`
				Value    string `json:"value"`
			}
			switch {
			case json.Unmarshal(raw, &s) == nil:
				out = append(out, ui.Markdown(s)...)
			case json.Unmarshal(raw, &marked) == nil:
				out = append(out, ui.Code(marked.Value)...)
			}
		}
	}

	for len(out) > 0 && out[len(out)-1].String() == "" && !out[len(out)-1].Rule {
		out = out[:len(out)-1]
	}

	return out
}

// renameSymbol asks for a new name in a prompt, filled with the current
// one, and applies the workspace edit of the server.
func renameSymbol(cx *Context) {
	e := cx.Editor
	doc, client, ok := requireClient(cx, featRename)
	if !ok {
		return
	}

	text := doc.Text()
	word := edit.TextObjectWord(text, doc.Selection().Primary(), edit.Inside, false)
	current := word.Fragment(text)
	position := e.lspPosition(doc, client)
	if client.PrepareRenameSupported(doc.uri, doc.languageID()) {
		// Let the server say what is being renamed before asking.
		client.PrepareRename(position, func(pr *lsp.PrepareRename, err error) {
			if err != nil {
				e.SetError("%v", err)

				return
			}

			if pr == nil {
				e.SetError("nothing to rename at the cursor")

				return
			}

			placeholder := pr.Placeholder
			if placeholder == "" && pr.Range != nil {
				if r, ok := lsp.LSPToRange(doc.Text(), *pr.Range, client.Encoding); ok {
					placeholder = r.Fragment(doc.Text())
				}
			}

			if placeholder == "" {
				placeholder = current
			}

			renamePrompt(e, client, position, placeholder)
		})

		return
	}

	renamePrompt(e, client, position, current)
}

// renamePrompt asks for the new name and sends the rename.
func renamePrompt(e *Editor, client *lsp.Client, position lsp.TextDocumentPositionParams, current string) {
	e.openPrompt("rename-to:", func(cx *Context, input string, ev PromptEvent) {
		if ev != PromptValidate || input == "" {
			return
		}

		client.Rename(lsp.RenameParams{TextDocumentPositionParams: position, NewName: input}, func(we *lsp.WorkspaceEdit, err error) {
			if err != nil {
				e.SetError("%v", err)

				return
			}

			if we == nil {
				e.SetError("rename produced no edits")

				return
			}

			if _, err := e.applyWorkspaceEdit(client, *we); err != nil {
				e.SetError("%v", err)
			}
		})
	})
	for _, r := range current {
		e.Prompt.input = append(e.Prompt.input, r)
	}

	e.Prompt.cursor = len(e.Prompt.input)
}

func codeAction(cx *Context) {
	e := cx.Editor
	doc, client, ok := requireClient(cx, featCodeAction)
	if !ok {
		return
	}

	text := doc.Text()
	primary := doc.Selection().Primary()
	params := lsp.CodeActionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: doc.uri},
		Range:        lsp.RangeToLSP(text, primary, client.Encoding),
	}
	params.Context.Diagnostics = []lsp.Diagnostic{}
	params.Context.TriggerKind = lsp.CodeActionInvoked
	for _, d := range doc.diagnostics {
		if d.Range.Overlaps(primary) || d.Range.Contains(primary.Cursor(text)) {
			params.Context.Diagnostics = append(params.Context.Diagnostics, d.raw)
		}
	}

	client.CodeActions(params, func(actions []lsp.CodeAction, err error) {
		if err != nil {
			e.SetError("%v", err)

			return
		}

		// except-code-actions of the server leaves kinds out.
		if e.Syntax != nil && e.Syntax.Languages() != nil {
			if srv, ok := e.Syntax.Languages().Server(client.Name); ok {
				actions = slices.DeleteFunc(actions, func(a lsp.CodeAction) bool { return srv.HidesCodeAction(a.Kind) })
			}
		}

		if len(actions) == 0 {
			e.SetStatus("no code actions available")

			return
		}

		// Fixes first, then refactorings, then actions on the whole
		// file or package, the order of the server within each group.
		slices.SortStableFunc(actions, func(a, b lsp.CodeAction) int {
			return cmp.Compare(actionRank(a), actionRank(b))
		})
		titles := make([]string, len(actions))
		kinds := make([]string, len(actions))
		for i, a := range actions {
			titles[i] = a.Title
			if a.Disabled != nil {
				titles[i] += " (disabled)"
			}

			kinds[i] = actionGroup(a.Kind)
		}

		e.openMenu(titles, func(cx *Context, index int) {
			applyCodeAction(cx.Editor, client, actions[index])
		})
		e.Menu.Kinds = kinds
	})
}

// actionGroup names the group of a code action kind for the menu.
func actionGroup(kind string) string {
	group, _, _ := strings.Cut(kind, ".")
	if group == "quickfix" {
		return "fix"
	}

	return group
}

// actionRank orders code actions: preferred fixes, fixes, refactorings,
// the rest, then source actions that work on the whole file or package.
func actionRank(a lsp.CodeAction) int {
	switch actionGroup(a.Kind) {
	case "fix":
		if a.IsPreferred {
			return 0
		}

		return 1
	case "refactor":
		return 2
	case "source":
		return 4
	}

	return 3
}

// applyCodeAction applies the edit of a code action and runs its
// command, resolving the action first when the server left them out.
func applyCodeAction(e *Editor, client *lsp.Client, action lsp.CodeAction) {
	run := func(action lsp.CodeAction) {
		if action.Edit != nil {
			if _, err := e.applyWorkspaceEdit(client, *action.Edit); err != nil {
				e.SetError("%v", err)

				return
			}
		}

		if action.Command != nil {
			client.ExecuteCommand(*action.Command, func(err error) {
				if err != nil {
					e.SetError("%v", err)
				}
			})
		}
	}
	if action.Edit == nil && action.Command == nil {
		client.ResolveCodeAction(action, func(resolved lsp.CodeAction, err error) {
			if err != nil {
				e.SetError("%v", err)

				return
			}

			run(resolved)
		})

		return
	}

	run(action)
}

// firstLines cuts s to n lines and marks the cut with dots.
func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = append(lines[:n], "...")
	}

	return strings.Join(lines, "\n")
}

// selectReferences selects every occurrence of the symbol under the
// cursor reported by the language server.
func selectReferences(cx *Context) {
	e := cx.Editor
	doc, client, ok := requireClient(cx, featDocumentHighlight)
	if !ok {
		return
	}

	docID := doc.ID
	client.DocumentHighlights(e.lspPosition(doc, client), func(highlights []lsp.DocumentHighlight, err error) {
		if err != nil {
			e.SetError("%v", err)

			return
		}

		cur, ok := e.Docs[docID]
		if !ok || len(highlights) == 0 {
			return
		}

		text := cur.Text()
		cursor := cur.Selection().Primary().Cursor(text)
		var ranges []edit.Range
		primary := 0
		for _, h := range highlights {
			r, ok := lsp.LSPToRange(text, h.Range, client.Encoding)
			if !ok {
				continue
			}

			if r.Contains(cursor) {
				primary = len(ranges)
			}

			ranges = append(ranges, r)
		}

		if len(ranges) == 0 {
			return
		}

		cur.SetSelection(edit.NewSelection(ranges, primary))
	})
}
