package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/editor"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// View implements tea.Model.
func (m Model) View() tea.View {
	if m.width == 0 || m.height == 0 {
		return tea.NewView("")
	}

	ed := m.editor
	blank := m.theme.Render(m.theme.Base(), strings.Repeat(" ", m.width))
	root := lipgloss.NewLayer(strings.TrimSuffix(strings.Repeat(blank+"\n", m.height), "\n"))
	top := m.bufferlineRows()
	if top > 0 {
		root.AddLayers(lipgloss.NewLayer(ui.RenderBufferline(m.bufferTabs(), m.width, m.theme)).Y(0).Z(1))
	}

	for _, id := range ed.Tree.Views() {
		v := ed.Views[id]
		if v.Area.W <= 0 || v.Area.H <= 0 {
			continue
		}

		root.AddLayers(lipgloss.NewLayer(m.renderView(v, id == ed.Focus && !ed.FileTreeFocused())).X(v.Area.X).Y(v.Area.Y + top).Z(1))
		root.AddLayers(m.cursorDiagnostics(v, top)...)
	}

	root.AddLayers(m.renderFileTree(top)...)

	for _, b := range ed.Tree.Borders() {
		border := strings.TrimSuffix(strings.Repeat(m.theme.Render(m.theme.Background.Patch(m.theme.Window), "│")+"\n", b.H), "\n")
		root.AddLayers(lipgloss.NewLayer(border).X(b.X).Y(b.Y + top).Z(2))
	}

	cl := m.commandLine()
	area := m.promptArea()
	if rows := ui.MessageRows(cl, area.W, max(min(m.height/2, area.Y+1), 1)); len(rows) > 1 {
		// A message of several lines grows upwards over the view.
		root.AddLayers(lipgloss.NewLayer(ui.RenderMessage(cl, rows, area.W, m.theme)).X(area.X).Y(max(area.Y-len(rows)+1, 0)).Z(4))
	} else if m.commandRows() > 0 || cl.Prompt != "" {
		root.AddLayers(lipgloss.NewLayer(ui.RenderCommandLine(cl, area.W, m.theme)).X(area.X).Y(area.Y).Z(6))
	}

	if ed.Prompt != nil && ed.Picker == nil {
		root.AddLayers(m.renderPromptCompletions(ed.Prompt)...)
	}

	if ed.Info != nil && ed.Picker == nil {
		root.AddLayers(m.renderInfo(ed.Info))
	}

	cursor := m.textCursor()
	if ed.FileTreeFocused() {
		// The selected row of the panel shows where the keys go.
		cursor = nil
	}

	// The signature sits above the cursor row, or below it, but never on
	// the side the completion menu took.
	sigSides := []overlaySide{sideAbove, sideBelow}
	if ed.Completion != nil && cursor != nil {
		if layer, side := m.renderCompletion(ed.Completion, cursor); layer != nil {
			root.AddLayers(layer)
			if doc := m.renderCompletionDoc(ed.Completion, layer); doc != nil {
				root.AddLayers(doc)
			}

			sigSides = []overlaySide{sideAbove}
			if side == sideAbove {
				sigSides = []overlaySide{sideBelow}
			}
		}
	}

	if ed.SignatureHelp != nil && cursor != nil && ed.Mode == editor.Insert {
		if layer := m.renderSignatureHelp(ed.SignatureHelp, cursor, sigSides); layer != nil {
			root.AddLayers(layer)
		}
	}

	if ed.Popup != nil && cursor != nil {
		if layer := m.renderPopup(ed.Popup, cursor); layer != nil {
			root.AddLayers(layer)
		}
	}

	if ed.Menu != nil && cursor != nil {
		if layer := m.renderMenu(ed.Menu, cursor); layer != nil {
			root.AddLayers(layer)
		}
	}

	if p := ed.Picker; p != nil {
		layer, pc := m.renderPicker(p)
		root.AddLayers(layer)
		cursor = pc
	}

	if d := ed.Dialog; d != nil {
		layer, dc := m.renderDialog(d)
		root.AddLayers(layer)
		cursor = dc
	}

	if k := ed.KeyHelp; k != nil {
		layer, kc := m.renderKeyHelp(k)
		root.AddLayers(layer)
		cursor = kc
	}

	canvas := lipgloss.NewCanvas(m.width, m.height)
	canvas.Compose(lipgloss.NewCompositor(root))

	v := tea.NewView(canvas.Render())
	v.AltScreen = true
	if ed.Config.Editor.Mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}

	v.ReportFocus = true
	v.BackgroundColor = m.theme.BackgroundColor()

	if ed.Prompt != nil && ed.Picker == nil && ed.Dialog == nil && ed.KeyHelp == nil {
		area := m.promptArea()
		col := lipgloss.Width(ed.Prompt.Prefix) + lipgloss.Width(ed.Prompt.DisplayCursor()) - m.promptShift()
		v.Cursor = tea.NewCursor(area.X+col, area.Y)
		v.Cursor.Shape = tea.CursorBar

		return v
	}

	v.Cursor = cursor

	return v
}

// viewCursor returns the row and column of the primary cursor of a view
// inside its area, ok is false when the cursor is scrolled out of it.
func (m Model) viewCursor(view *editor.View) (int, int, bool) {
	ed := m.editor
	doc, found := ed.Docs[view.DocID]
	if !found {
		return 0, 0, false
	}

	text := doc.Text()
	gutter := ed.GutterWidth(doc)
	cursor := doc.SelectionFor(view.ID).Primary().Cursor(text)
	pos := edit.VisualCoordsAtPos(text, cursor, doc.TabWidth())
	row := pos.Row - view.FirstLine
	col := gutter + pos.Col - view.FirstCol
	if inlays := m.inlays(doc, pos.Row, pos.Row+1); inlays != nil {
		col += ui.InlayWidth(inlays[pos.Row], cursor-text.LineToChar(pos.Row))
	}

	if r, c, ok := ed.CursorRow(view, doc, cursor); ok {
		row, col = r, gutter+c
	}

	if row < 0 || row >= view.TextHeight() || col < gutter || col >= view.Area.W {
		return 0, 0, false
	}

	return row, col, true
}

// textCursor positions the terminal cursor on the focused view.
func (m Model) textCursor() *tea.Cursor {
	view := m.editor.View()
	row, col, ok := m.viewCursor(view)
	if !ok {
		return nil
	}

	shape, hidden := m.cursorShape()
	if hidden {
		return nil
	}

	c := tea.NewCursor(view.Area.X+col, view.Area.Y+row+m.bufferlineRows())
	c.Shape = shape

	return c
}

// renderView draws one view: document rows plus its statusline.
func (m Model) renderView(v *editor.View, focused bool) string {
	ed := m.editor
	doc := ed.Docs[v.DocID]
	text := doc.Text()
	sel := doc.SelectionFor(v.ID)
	primary := sel.Primary()

	cfg := ed.Config.Editor
	layout, minWidth := ed.GutterLayout()
	vp := ui.Viewport{
		Marks:           m.diagnosticMarks(doc),
		DiffMarks:       m.diffMarks(doc),
		Overlays:        m.jumpOverlays(doc, v),
		Inlays:          m.inlays(doc, v.FirstLine, v.FirstLine+v.TextHeight()),
		FirstLine:       v.FirstLine,
		FirstRow:        v.FirstRow,
		FirstCol:        v.FirstCol,
		Width:           v.Area.W,
		Height:          v.TextHeight(),
		LineCount:       doc.LineCount(),
		Gutters:         layout,
		NumberMinWidth:  minWidth,
		RelativeNumbers: cfg.LineNumber == "relative" || cfg.LineNumber == "rel",
		CursorLine:      primary.CursorLine(text),
		Cursorline:      cfg.Cursorline,
		Cursorcolumn:    -1,
		Rulers:          ed.Rulers(doc),
		TabWidth:        doc.TabWidth(),
		Whitespace:      m.whitespaceGlyphs(),
		IndentGuides:    m.indentGuides(doc),
		Wrap:            ed.WrapOptions(v, doc),
		VirtualLines:    m.virtualLines(doc),
	}
	if vp.Wrap != nil {
		vp.Wrap.Style = m.theme.Wrap
		vp.FirstCol = 0
	}

	if cfg.Cursorline && sel.Len() > 1 {
		vp.OtherCursors = map[int]bool{}
		for _, r := range sel.Ranges() {
			vp.OtherCursors[r.CursorLine(text)] = true
		}
	}

	if cfg.Cursorcolumn {
		vp.Cursorcolumn = edit.VisualCoordsAtPos(text, primary.Cursor(text), doc.TabWidth()).Col
	}

	return ui.RenderDocument(doc, vp, m.theme, m.spans(v, doc, focused)) + "\n" +
		ui.RenderStatusline(m.status(v, doc, focused), m.statuslineLayout(), v.Area.W, m.theme)
}

// cursorShape maps the mode to the configured terminal cursor shape and
// reports whether the mode hides the terminal cursor.
func (m Model) cursorShape() (tea.CursorShape, bool) {
	mode := "normal"
	shape := tea.CursorBlock
	switch m.editor.Mode {
	case editor.Insert:
		mode, shape = "insert", tea.CursorBar
	case editor.Select:
		mode = "select"
	}

	switch m.editor.Config.Editor.CursorShape[mode] {
	case "block":
		return tea.CursorBlock, false
	case "bar":
		return tea.CursorBar, false
	case "underline":
		return tea.CursorUnderline, false
	case "hidden":
		return shape, true
	}

	return shape, false
}

// whitespaceGlyphs returns the whitespace rendering options or nil.
func (m Model) whitespaceGlyphs() *ui.WhitespaceGlyphs {
	ws := m.editor.Config.Editor.Whitespace
	g := &ui.WhitespaceGlyphs{
		Space: ws.Characters.Space, Nbsp: ws.Characters.Nbsp, Nnbsp: ws.Characters.Nnbsp,
		Tab: ws.Characters.Tab, Tabpad: ws.Characters.Tabpad, Newline: ws.Characters.Newline,
		RenderSpace: ws.RenderKind("space"), RenderNbsp: ws.RenderKind("nbsp"), RenderNnbsp: ws.RenderKind("nnbsp"),
		RenderTab: ws.RenderKind("tab"), RenderNewline: ws.RenderKind("newline"),
		Style: m.theme.Whitespace,
	}
	if !g.RenderSpace && !g.RenderNbsp && !g.RenderNnbsp && !g.RenderTab && !g.RenderNewline {
		return nil
	}

	return g
}

// indentGuides returns the indent guide options or nil.
func (m Model) indentGuides(doc *editor.Document) *ui.IndentGuideOptions {
	ig := m.editor.Config.Editor.IndentGuides
	if !ig.Render {
		return nil
	}

	ch := ig.Character
	if ch == "" {
		ch = "│"
	}

	return &ui.IndentGuideOptions{Char: ch, Skip: ig.SkipLevels, Width: doc.Indent().IndentWidth(doc.TabWidth()), Style: m.theme.IndentGuide}
}
