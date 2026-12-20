package lsp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// request sends a request once the server is ready and decodes the
// result into out, delivering the callback on the editor thread.
func request[T any](c *Client, method string, params any, cb func(result T, err error)) {
	requestWith(c, method, params, func(raw jsontext.Value) (T, error) {
		var out T
		err := json.Unmarshal(raw, &out)

		return out, err
	}, cb)
}

// requestWith is request with a decoder of its own for results that
// come in more than one shape. A missing or null result is the zero
// value and skips the decoder.
func requestWith[T any](c *Client, method string, params any, decode func(jsontext.Value) (T, error), cb func(result T, err error)) {
	c.whenReady(func() {
		c.conn.Request(method, params, func(raw jsontext.Value, err error) {
			var out T
			if err == nil && !isNull(raw) {
				out, err = decode(raw)
			}

			c.dispatch(func() { cb(out, err) })
		})
	}, failTo(c, cb))
}

// isNull reports a missing or null JSON value.
func isNull(raw jsontext.Value) bool {
	return len(raw) == 0 || string(raw) == "null"
}

// Completion requests completions.
func (c *Client) Completion(params CompletionParams, cb func(CompletionList, error)) {
	requestWith(c, "textDocument/completion", params, func(raw jsontext.Value) (CompletionList, error) {
		var list CompletionList
		// The result is a CompletionList or a bare item array.
		if raw[0] == '[' {
			return list, json.Unmarshal(raw, &list.Items)
		}

		return list, json.Unmarshal(raw, &list)
	}, cb)
}

// ResolveCompletion asks for the rest of a completion item, such as its
// documentation and additional edits.
func (c *Client) ResolveCompletion(item CompletionItem, cb func(CompletionItem, error)) {
	request(c, "completionItem/resolve", item, cb)
}

// Hover requests hover information.
func (c *Client) Hover(params TextDocumentPositionParams, cb func(*Hover, error)) {
	request(c, "textDocument/hover", params, cb)
}

// PrepareCallHierarchy asks for the function at a position, the start of
// the incoming and outgoing call requests.
func (c *Client) PrepareCallHierarchy(params TextDocumentPositionParams, cb func([]CallHierarchyItem, error)) {
	request(c, "textDocument/prepareCallHierarchy", params, cb)
}

// Calls asks for the callers of item, or its callees when incoming is
// false.
func (c *Client) Calls(item CallHierarchyItem, incoming bool, cb func([]CallHierarchyCall, error)) {
	method := "callHierarchy/outgoingCalls"
	if incoming {
		method = "callHierarchy/incomingCalls"
	}

	request(c, method, map[string]any{"item": item}, cb)
}

// Locations requests definition like results, normalizing LocationLink
// and single Location responses to a slice.
func (c *Client) Locations(method string, params any, cb func([]Location, error)) {
	requestWith(c, method, params, decodeLocations, cb)
}

func decodeLocations(raw jsontext.Value) ([]Location, error) {
	if raw[0] == '{' {
		var loc Location
		if err := json.Unmarshal(raw, &loc); err != nil {
			return nil, err
		}

		return []Location{loc}, nil
	}

	var links []LocationLink
	if err := json.Unmarshal(raw, &links); err == nil && len(links) > 0 && links[0].TargetURI != "" {
		out := make([]Location, len(links))
		for i, l := range links {
			out[i] = Location{URI: l.TargetURI, Range: l.TargetSelectionRange}
		}

		return out, nil
	}

	var locs []Location
	err := json.Unmarshal(raw, &locs)

	return locs, err
}

// Rename requests a workspace edit renaming the symbol.
func (c *Client) Rename(params RenameParams, cb func(*WorkspaceEdit, error)) {
	request(c, "textDocument/rename", params, cb)
}

// PrepareRename asks whether the symbol at a position can be renamed
// and what its current text is.
func (c *Client) PrepareRename(params TextDocumentPositionParams, cb func(*PrepareRename, error)) {
	request(c, "textDocument/prepareRename", params, cb)
}

// CodeActions requests code actions. Commands returned instead of
// actions are wrapped as actions.
func (c *Client) CodeActions(params CodeActionParams, cb func([]CodeAction, error)) {
	requestWith(c, "textDocument/codeAction", params, func(raw jsontext.Value) ([]CodeAction, error) {
		var items []jsontext.Value
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}

		var actions []CodeAction
		for _, item := range items {
			var action CodeAction
			if json.Unmarshal(item, &action) == nil && (action.Edit != nil || action.Command != nil || action.Kind != "" || action.Data != nil) {
				actions = append(actions, action)

				continue
			}

			var cmd Command
			if json.Unmarshal(item, &cmd) == nil && cmd.Command != "" {
				actions = append(actions, CodeAction{Title: cmd.Title, Command: &cmd})
			}
		}

		return actions, nil
	}, cb)
}

// ResolveCodeAction fills in a lazy code action.
func (c *Client) ResolveCodeAction(action CodeAction, cb func(CodeAction, error)) {
	request(c, "codeAction/resolve", action, cb)
}

// ExecuteCommand runs a server command.
func (c *Client) ExecuteCommand(cmd Command, cb func(error)) {
	c.whenReady(func() {
		c.conn.Request("workspace/executeCommand", map[string]any{
			"command":   cmd.Command,
			"arguments": cmd.Arguments,
		}, func(_ jsontext.Value, err error) {
			c.dispatch(func() { cb(err) })
		})
	}, func(err error) { c.dispatch(func() { cb(err) }) })
}

// Formatting requests whole document formatting edits.
func (c *Client) Formatting(params DocumentFormattingParams, cb func([]TextEdit, error)) {
	request(c, "textDocument/formatting", params, cb)
}

// DocumentSymbols requests the symbols of a document, flattening
// hierarchical results.
func (c *Client) DocumentSymbols(uri string, cb func([]SymbolInformation, error)) {
	params := map[string]any{"textDocument": TextDocumentIdentifier{URI: uri}}
	requestWith(c, "textDocument/documentSymbol", params, func(raw jsontext.Value) ([]SymbolInformation, error) {
		var out []SymbolInformation
		var nested []DocumentSymbol
		hierarchical := json.Unmarshal(raw, &nested) == nil && len(nested) > 0 &&
			(nested[0].SelectionRange != (Range{}) || nested[0].Range != (Range{}))
		if hierarchical {
			flatten(uri, "", nested, &out)

			return out, nil
		}

		return out, json.Unmarshal(raw, &out)
	}, cb)
}

func flatten(uri, container string, symbols []DocumentSymbol, out *[]SymbolInformation) {
	for _, s := range symbols {
		*out = append(*out, SymbolInformation{
			Name:          s.Name,
			Kind:          s.Kind,
			Location:      Location{URI: uri, Range: s.SelectionRange},
			ContainerName: container,
		})
		flatten(uri, s.Name, s.Children, out)
	}
}

// WorkspaceSymbols queries symbols across the workspace.
func (c *Client) WorkspaceSymbols(query string, cb func([]SymbolInformation, error)) {
	request(c, "workspace/symbol", map[string]any{"query": query}, cb)
}

// SignatureHelp requests the signatures at a position.
func (c *Client) SignatureHelp(params SignatureHelpParams, cb func(*SignatureHelp, error)) {
	request(c, "textDocument/signatureHelp", params, cb)
}

// SemanticTokensFull requests the semantic tokens of a whole document.
func (c *Client) SemanticTokensFull(uri string, cb func(*SemanticTokens, error)) {
	request(c, "textDocument/semanticTokens/full", map[string]any{"textDocument": TextDocumentIdentifier{URI: uri}}, cb)
}

// InlayHints requests the hints of a range.
func (c *Client) InlayHints(params InlayHintParams, cb func([]InlayHint, error)) {
	request(c, "textDocument/inlayHint", params, cb)
}

// DocumentLinks requests the links of a document.
func (c *Client) DocumentLinks(uri string, cb func([]DocumentLink, error)) {
	request(c, "textDocument/documentLink", map[string]any{"textDocument": TextDocumentIdentifier{URI: uri}}, cb)
}

// DocumentHighlights requests the occurrences of the symbol at a position.
func (c *Client) DocumentHighlights(params TextDocumentPositionParams, cb func([]DocumentHighlight, error)) {
	request(c, "textDocument/documentHighlight", params, cb)
}

// LinkedEditingRanges asks for the ranges that change together with the
// one at a position, such as the names of an opening and closing tag.
func (c *Client) LinkedEditingRanges(params TextDocumentPositionParams, cb func(*LinkedEditingRanges, error)) {
	request(c, "textDocument/linkedEditingRange", params, cb)
}
