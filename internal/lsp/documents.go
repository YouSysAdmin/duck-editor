package lsp

// DidOpen announces a document when the server takes open and close
// notifications for it, once. The document is remembered either way, a
// later registration may open it.
func (c *Client) DidOpen(uri, languageID string, version int, text string) {
	c.whenReady(func() {
		if c.docs == nil {
			c.docs = map[string]docState{}
		}

		d := docState{languageID: languageID, opened: c.docs[uri].opened}
		if !d.opened && c.syncFor(uri).OpenClose {
			d.opened = true
			_ = c.conn.Notify("textDocument/didOpen", map[string]any{
				"textDocument": TextDocumentItem{URI: uri, LanguageID: languageID, Version: version, Text: text},
			})
		}

		c.docs[uri] = d
	}, nil)
}

// Opened reports whether the server was told about a document.
func (c *Client) Opened(uri string) bool {
	return c.docs[uri].opened
}

// DidChange sends an edit of an opened document the way the server asked
// for: the incremental changes, the whole text, or nothing. Both are
// computed when sent, so positions use the encoding the server
// negotiated.
func (c *Client) DidChange(uri string, version int, changes func(Encoding) []ContentChange, text func() string) {
	c.whenReady(func() {
		var content []ContentChange
		switch sync := c.syncFor(uri); {
		case !c.docs[uri].opened:
			return
		case sync.Change == SyncFull:
			content = []ContentChange{{Text: text()}}
		case sync.Change == SyncIncremental:
			content = changes(c.Encoding)
		default:
			return
		}

		_ = c.conn.Notify("textDocument/didChange", DidChangeParams{
			TextDocument:   VersionedTextDocumentIdentifier{URI: uri, Version: version},
			ContentChanges: content,
		})
	}, nil)
}

// DidSave notifies a save of an opened document when the server asked
// for it, with the text when it wants that too.
func (c *Client) DidSave(uri string, text func() string) {
	c.whenReady(func() {
		sync := c.syncFor(uri)
		if !c.docs[uri].opened || !sync.Save {
			return
		}

		params := map[string]any{"textDocument": TextDocumentIdentifier{URI: uri}}
		if sync.IncludeText {
			params["text"] = text()
		}

		_ = c.conn.Notify("textDocument/didSave", params)
	}, nil)
}

// DidClose forgets a document, telling the server when it was opened.
func (c *Client) DidClose(uri string) {
	c.whenReady(func() {
		if c.docs[uri].opened {
			_ = c.conn.Notify("textDocument/didClose", map[string]any{"textDocument": TextDocumentIdentifier{URI: uri}})
		}

		delete(c.docs, uri)
	}, nil)
}
