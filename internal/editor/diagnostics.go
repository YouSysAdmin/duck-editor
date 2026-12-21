package editor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/lsp"
)

func init() {
	register("goto_next_diag", "Goto next diagnostic", func(cx *Context) { gotoDiag(cx, edit.Forward) })
	register("goto_prev_diag", "Goto previous diagnostic", func(cx *Context) { gotoDiag(cx, edit.Backward) })
	register("goto_first_diag", "Goto first diagnostic", func(cx *Context) { gotoDiagEdge(cx, true) })
	register("goto_last_diag", "Goto last diagnostic", func(cx *Context) { gotoDiagEdge(cx, false) })
	register("diagnostics_picker", "Open diagnostic picker", func(cx *Context) { diagnosticsPicker(cx, false) })
	register("workspace_diagnostics_picker", "Open workspace diagnostic picker", func(cx *Context) {
		diagnosticsPicker(cx, true)
	})
}

// gotoDiag selects the next diagnostic in dir from the cursor.
func gotoDiag(cx *Context, dir edit.Direction) {
	e := cx.Editor
	doc := e.Doc()
	diags := doc.diagnostics
	if len(diags) == 0 {
		e.SetStatus("no diagnostics")

		return
	}

	text := doc.Text()
	cursor := doc.Selection().Primary().Cursor(text)
	var target *Diagnostic
	if dir == edit.Forward {
		for i := range diags {
			if diags[i].Range.From() > cursor {
				target = &diags[i]

				break
			}
		}

		if target == nil {
			target = &diags[0]
			e.SetStatus("wrapped around document")
		}
	} else {
		for i := len(diags) - 1; i >= 0; i-- {
			if diags[i].Range.From() < cursor {
				target = &diags[i]

				break
			}
		}

		if target == nil {
			target = &diags[len(diags)-1]
			e.SetStatus("wrapped around document")
		}
	}

	selectDiagnostic(e, *target)
}

// gotoDiagEdge selects the first or the last diagnostic of the buffer.
func gotoDiagEdge(cx *Context, first bool) {
	e := cx.Editor
	diags := e.Doc().diagnostics
	if len(diags) == 0 {
		e.SetStatus("no diagnostics")

		return
	}

	if first {
		selectDiagnostic(e, diags[0])
	} else {
		selectDiagnostic(e, diags[len(diags)-1])
	}
}

// selectDiagnostic selects the range of d, centers the view on it and
// shows the message.
func selectDiagnostic(e *Editor, d Diagnostic) {
	doc := e.Doc()
	r := d.Range
	if r.IsEmpty() {
		r = edit.NewRange(r.From(), r.From())
	}

	doc.SetSelection(edit.SingleSelection(r.Anchor, r.Head))
	e.ensureCursorInViewCenter()
	e.SetStatus("%s", d.Message)
}

// severityName names a severity in full.
func severityName(sev int) string {
	switch sev {
	case lsp.SeverityError:
		return "error"
	case lsp.SeverityWarning:
		return "warning"
	case lsp.SeverityInfo:
		return "info"
	default:
		return "hint"
	}
}

// severityLetter returns the one letter mark of a severity.
func severityLetter(sev int) string {
	switch sev {
	case lsp.SeverityError:
		return "E"
	case lsp.SeverityWarning:
		return "W"
	case lsp.SeverityInfo:
		return "I"
	default:
		return "H"
	}
}

// diagnosticsPicker lists the diagnostics of the buffer, or of every
// file the servers reported when workspace is set.
func diagnosticsPicker(cx *Context, workspace bool) {
	e := cx.Editor
	docs := []*Document{e.Doc()}
	if workspace {
		docs = e.documentsByID()
	}

	items := []PickerItem{}
	for _, doc := range docs {
		text := doc.Text()
		for _, d := range doc.diagnostics {
			line := text.CharToLine(min(d.Range.From(), text.Len()))
			label := fmt.Sprintf("%s %s:%d %s", severityLetter(d.Severity), e.docName(doc), line+1, strings.ReplaceAll(d.Message, "\n", " "))
			items = append(items, PickerItem{Label: label, DocID: doc.ID, Path: doc.Path(), Line: line, Range: &edit.Range{Anchor: d.Range.Anchor, Head: d.Range.Head}})
		}
	}

	if workspace {
		items = append(items, e.closedDiagnosticItems()...)
	}

	if len(items) == 0 {
		e.SetStatus("no diagnostics")

		return
	}

	title := "Diagnostics"
	if workspace {
		title = "Workspace diagnostics"
	}

	p := NewPicker(title, items, openItem)
	e.openPicker(p)
}

// closedDiagnosticItems lists the diagnostics of files that are not open,
// as the servers reported them.
func (e *Editor) closedDiagnosticItems() []PickerItem {
	var items []PickerItem
	for _, path := range slices.Sorted(maps.Keys(e.lsp.closedDiagnostics)) {
		if _, open := e.DocumentByPath(path); open {
			continue
		}

		for _, diags := range e.lsp.closedDiagnostics[path] {
			for _, d := range diags {
				line := d.Range.Start.Line
				label := fmt.Sprintf("%s %s:%d %s", severityLetter(d.Severity), e.displayDir(path), line+1, strings.ReplaceAll(d.Message, "\n", " "))
				items = append(items, PickerItem{Label: label, Path: path, Line: line})
			}
		}
	}

	return items
}

// diagnosticLines describes the diagnostics under the primary cursor for
// the hover popup, one "severity: message (source)" entry each.
func diagnosticLines(doc *Document) []string {
	cursor := doc.Selection().Primary().Cursor(doc.Text())
	var lines []string
	for _, d := range doc.diagnostics {
		if d.Range.From() > cursor || cursor > d.Range.To() {
			continue
		}

		msg := severityName(d.Severity) + ": " + strings.TrimSpace(d.Message)
		if d.Source != "" {
			msg += " (" + d.Source + ")"
		}

		lines = append(lines, strings.Split(msg, "\n")...)
	}

	return lines
}

// Diagnostic is a server reported problem positioned in chars.
type Diagnostic struct {
	Range    edit.Range
	Severity int
	Message  string
	Source   string
	Code     string
	raw      lsp.Diagnostic
	client   *lsp.Client
}

// handleDiagnostics replaces the diagnostics a server published before.
func (e *Editor) handleDiagnostics(client *lsp.Client, params lsp.PublishDiagnosticsParams) {
	path := lsp.URIToPath(params.URI)
	doc, ok := e.documentOn(e.clientHost(client), path)
	if !ok {
		e.setClosedDiagnostics(path, client, params.Diagnostics)

		return
	}

	// What the server said while the file was closed is replaced by the
	// diagnostics of the document.
	e.setClosedDiagnostics(path, client, nil)
	if !slices.ContainsFunc(doc.clients, func(dc docClient) bool { return dc.client == client && dc.allows(featDiagnostics) }) {
		return
	}

	if params.Version != nil && *params.Version != doc.version {
		return
	}

	text := doc.Text()
	diags := slices.DeleteFunc(doc.diagnostics, func(d Diagnostic) bool { return d.client == client })
	for _, d := range params.Diagnostics {
		r, ok := lsp.LSPToRange(text, d.Range, client.Encoding)
		if !ok {
			continue
		}

		diags = append(diags, Diagnostic{
			Range:    pullBackFromEOF(text, r),
			Severity: d.Severity,
			Message:  d.Message,
			Source:   d.Source,
			Code:     strings.Trim(string(d.Code), "\""),
			raw:      d,
			client:   client,
		})
	}

	sortDiagnostics(diags)
	doc.diagnostics = diags
}

// setClosedDiagnostics keeps what a server reported for a file that is
// not open, for the workspace picker. An empty report drops the entry.
func (e *Editor) setClosedDiagnostics(path string, client *lsp.Client, diags []lsp.Diagnostic) {
	if len(diags) == 0 {
		delete(e.lsp.closedDiagnostics[path], client)
		if len(e.lsp.closedDiagnostics[path]) == 0 {
			delete(e.lsp.closedDiagnostics, path)
		}

		return
	}

	if e.lsp.closedDiagnostics == nil {
		e.lsp.closedDiagnostics = map[string]map[*lsp.Client][]lsp.Diagnostic{}
	}

	if e.lsp.closedDiagnostics[path] == nil {
		e.lsp.closedDiagnostics[path] = map[*lsp.Client][]lsp.Diagnostic{}
	}

	e.lsp.closedDiagnostics[path][client] = diags
}

// dropClosedDiagnostics forgets what a client that is gone reported for
// closed files.
func (e *Editor) dropClosedDiagnostics(client *lsp.Client) {
	for path := range e.lsp.closedDiagnostics {
		e.setClosedDiagnostics(path, client, nil)
	}
}

// sortDiagnostics orders diags by start position and keeps the order of
// those starting at the same char.
func sortDiagnostics(diags []Diagnostic) {
	slices.SortStableFunc(diags, func(a, b Diagnostic) int {
		return cmp.Compare(a.Range.From(), b.Range.From())
	})
}

// Diagnostics returns the stored diagnostics sorted by position.
func (d *Document) Diagnostics() []Diagnostic {
	return d.diagnostics
}

// DiagnosticsBySeverity counts diagnostics as hint, info, warning,
// error.
func (d *Document) DiagnosticsBySeverity() [4]int {
	var out [4]int
	for _, diag := range d.diagnostics {
		switch diag.Severity {
		case lsp.SeverityError:
			out[3]++
		case lsp.SeverityWarning:
			out[2]++
		case lsp.SeverityInfo:
			out[1]++
		default:
			out[0]++
		}
	}

	return out
}

// pullBackFromEOF moves a range that lies at the very end of a text
// ending in a line break onto that break. Servers report errors such as
// a missing closing quote there, on the empty line after the last one,
// where nothing can be seen or edited.
func pullBackFromEOF(text buffer.Rope, r edit.Range) edit.Range {
	end := text.Len()
	if r.From() < end || end == 0 || text.Char(end-1) != '\n' {
		return r
	}

	last := text.LenLines() - 2
	pos := text.LineEndCharIndex(last)

	return edit.NewRange(pos, pos)
}
