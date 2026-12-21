package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
	"github.com/YouSysAdmin/duck-editor/internal/editor"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// statuslineLayout converts the config to the renderer layout.
func (m Model) statuslineLayout() ui.StatuslineLayout {
	cfg := m.editor.Config.Editor
	st := cfg.Statusline

	return ui.StatuslineLayout{
		Left: st.Left, Center: st.Center, Right: st.Right, Separator: st.Separator,
		Diagnostics: st.Diagnostics, WorkspaceDiagnostics: st.WorkspaceDiagnostics,
		ColorModes: cfg.ColorModes,
	}
}

// bufferTabs lists the open documents for the bufferline.
func (m Model) bufferTabs() []ui.BufferTab {
	ed := m.editor
	docs := ed.Documents()
	paths := make([]string, len(docs))
	for i, doc := range docs {
		paths[i] = doc.Title()
	}

	names := uniqueNames(paths)
	tabs := make([]ui.BufferTab, 0, len(docs))
	for i, doc := range docs {
		tabs = append(tabs, ui.BufferTab{Name: names[i], Active: doc.ID == ed.Doc().ID, Modified: doc.IsModified()})
	}

	return tabs
}

// uniqueNames shortens paths to their file names, adding parent
// directories only where two names would be the same. An empty path is
// a scratch buffer.
func uniqueNames(paths []string) []string {
	parts := make([][]string, len(paths))
	depth := make([]int, len(paths))
	for i, p := range paths {
		if p != "" {
			parts[i] = strings.Split(filepath.ToSlash(filepath.Clean(p)), "/")
			depth[i] = 1
		}
	}

	name := func(i int) string {
		if parts[i] == nil {
			return "[scratch]"
		}

		n := len(parts[i])

		return strings.Join(parts[i][n-min(depth[i], n):], "/")
	}

	for {
		byName := map[string][]int{}
		for i := range paths {
			if parts[i] != nil {
				byName[name(i)] = append(byName[name(i)], i)
			}
		}

		grew := false
		for _, group := range byName {
			if len(group) < 2 {
				continue
			}

			for _, i := range group {
				if depth[i] < len(parts[i]) {
					depth[i]++
					grew = true
				}
			}
		}

		if !grew {
			break
		}
	}

	out := make([]string, len(paths))
	for i := range paths {
		out[i] = name(i)
	}

	return out
}

// status collects what the statusline of a view shows.
func (m Model) status(v *editor.View, doc *editor.Document, focused bool) ui.Status {
	ed := m.editor
	text := doc.Text()
	cursor := doc.SelectionFor(v.ID).Primary().Cursor(text)
	pos := edit.CoordsAtPos(text, cursor)

	names := ed.Config.Editor.Statusline.Mode
	mode := names.Normal
	kind := ui.ModeNormal
	switch ed.Mode {
	case editor.Insert:
		mode, kind = names.Insert, ui.ModeInsert
	case editor.Select:
		mode, kind = names.Select, ui.ModeSelect
	}

	sel := doc.SelectionFor(v.ID)
	indent := doc.Indent()
	indentStyle := "tabs"
	if !indent.Tabs {
		indentStyle = strconv.Itoa(indent.Width) + " spaces"
	}

	fileType := "text"
	if lang := doc.Language(); lang != nil {
		fileType = lang.Name
	}

	cwd := m.editor.WorkingDir()
	path := doc.Path()
	if rel, ok := editor.RelativeTo(cwd, path); ok && path != "" {
		path = rel
	}

	if tail := doc.TailPath(); tail != "" {
		if rel, ok := editor.RelativeTo(cwd, tail); ok {
			tail = rel
		}

		path = "tail:" + tail
	} else if path == "" {
		path = doc.Title()
	}

	var workspace [4]int
	for _, d := range ed.Documents() {
		counts := d.DiagnosticsBySeverity()
		for i := range counts {
			workspace[i] += counts[i]
		}
	}

	register := ""
	if ed.SelectedRegister != 0 {
		register = string(ed.SelectedRegister)
	}

	var message ui.Status
	if focused && m.commandRows() == 0 {
		st := ed.Status()
		message = ui.Status{Message: st.Text, MessageError: st.IsError, PendingKeys: m.pendingKeys()}
	}

	return ui.Status{
		PendingKeys:          message.PendingKeys,
		Message:              message.Message,
		MessageError:         message.MessageError,
		Mode:                 mode,
		ModeKind:             kind,
		Focused:              focused,
		Path:                 path,
		BaseName:             filepath.Base(doc.Path()),
		AbsPath:              doc.Path(),
		Modified:             doc.IsModified(),
		ReadOnly:             doc.ReadOnly(),
		AsRoot:               doc.AsRoot(),
		Encoding:             "utf-8",
		LineEnding:           doc.LineEnding().Name(),
		IndentStyle:          indentStyle,
		FileType:             fileType,
		Selections:           sel.Len(),
		PrimaryLen:           sel.Primary().Len(),
		Line:                 pos.Row + 1,
		Col:                  pos.Col + 1,
		TotalLines:           doc.LineCount(),
		Diagnostics:          doc.DiagnosticsBySeverity(),
		WorkspaceDiagnostics: workspace,
		Register:             register,
		Cwd:                  cwd,
		Branch:               doc.Branch(),
		Spinner:              ed.Spinner(),
		Host:                 doc.HostName(),
		HostDown:             !doc.HostStatus().Connected,
		Tasks:                ed.RunningTasks(),
	}
}

// promptShift is how far a prompt line longer than the screen scrolls
// left so its cursor stays in the last column.
func (m Model) promptShift() int {
	p := m.editor.Prompt
	if p == nil {
		return 0
	}

	return max(lipgloss.Width(p.Prefix)+lipgloss.Width(p.DisplayCursor())-(m.promptArea().W-1), 0)
}

// commandLine returns the content of the bottom row: the prompt when
// one is open, the status message otherwise.
func (m Model) commandLine() ui.CommandLine {
	ed := m.editor
	c := ui.CommandLine{}
	if ed.Prompt != nil {
		c.Prompt = ed.Prompt.Prefix
		c.Input = ed.Prompt.Display()
		c.Shift = m.promptShift()
	} else {
		st := ed.Status()
		c.Message = st.Text
		c.IsError = st.IsError
	}

	if m.commandRows() > 0 {
		c.PendingKeys = m.pendingKeys()
	}

	return c
}

// pendingKeys shows the keys of an unfinished binding or the count.
func (m Model) pendingKeys() string {
	ed := m.editor
	if keys := ed.PendingKeys(); len(keys) > 0 {
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k.String()
		}

		return strings.Join(parts, "")
	}

	if ed.Count() > 0 {
		return strconv.Itoa(ed.Count())
	}

	return ""
}
