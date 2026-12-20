package editor

import (
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/lsp"
)

// runCodeActionsOnSave requests and applies the configured code action
// kinds from every server that offers code actions, one request after
// another so each sees the text the previous one left, then calls then.
func (e *Editor) runCodeActionsOnSave(doc *Document, kinds []string, then func()) {
	if !doc.lspAttached {
		e.attachLSP(doc)
	}

	type step struct {
		kind   string
		client *lsp.Client
	}

	var steps []step
	for _, kind := range kinds {
		for _, client := range doc.clientsFor(featCodeAction) {
			steps = append(steps, step{kind, client})
		}
	}

	var next func(i int)
	next = func(i int) {
		if i == len(steps) {
			then()

			return
		}

		e.requestCodeActionOnSave(doc, steps[i].client, steps[i].kind, func() { next(i + 1) })
	}
	next(0)
}

// requestCodeActionOnSave applies the actions of one kind a server offers
// for the whole document, then calls then.
func (e *Editor) requestCodeActionOnSave(doc *Document, client *lsp.Client, kind string, then func()) {
	text := doc.Text()
	params := lsp.CodeActionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: doc.uri},
		Range:        lsp.RangeToLSP(text, edit.NewRange(0, text.Len()), client.Encoding),
	}
	params.Context.Diagnostics = []lsp.Diagnostic{}
	params.Context.Only = []string{kind}
	client.CodeActions(params, func(actions []lsp.CodeAction, err error) {
		if err != nil {
			e.SetError("%s: code action %s failed: %v", client.Name, kind, err)
		}

		for _, a := range actions {
			if a.Disabled == nil && (a.Kind == kind || strings.HasPrefix(a.Kind, kind+".")) {
				applyCodeAction(e, client, a)
			}
		}

		then()
	})
}
