// Package app wires the editor state into a Bubble Tea program.
package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/YouSysAdmin/duck-editor/internal/editor"
	"github.com/YouSysAdmin/duck-editor/internal/keymap"
	"github.com/YouSysAdmin/duck-editor/internal/termux"
	"github.com/YouSysAdmin/duck-editor/internal/theme"
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// Model is the root Bubble Tea model.
type Model struct {
	editor *editor.Editor

	// alt holds an Alt plus character key back, see altBurstWindow. A
	// pointer so the copies Update returns share it.
	alt    *altState
	theme  *ui.Theme
	themes *theme.Loader
	width  int
	height int
}

// WithThemeLoader lets :theme and config reloads switch themes.
func (m Model) WithThemeLoader(l *theme.Loader) Model {
	m.themes = l

	return m
}

// applyThemePreview shows a theme without making it current. A theme
// that does not load leaves the shown one.
func (m Model) applyThemePreview() Model {
	name, ok := m.editor.TakeThemePreview()
	if !ok {
		return m
	}

	if name == "" || name == "default" {
		th := ui.DefaultTheme()
		m.theme = &th

		return m
	}

	if m.themes == nil {
		return m
	}

	if t, err := m.themes.Load(name); err == nil {
		return m.WithTheme(t)
	}

	return m
}

// applyThemeRequest loads a theme the editor asked for.
func (m Model) applyThemeRequest() Model {
	name, ok := m.editor.TakeThemeRequest()
	if !ok {
		return m
	}

	if name == "" {
		th := ui.DefaultTheme()
		m.theme = &th

		return m
	}

	if m.themes == nil {
		m.editor.SetError("no theme loader available")

		return m
	}

	t, err := m.themes.Load(name)
	if err != nil {
		m.editor.SetError("%v", err)

		return m
	}

	if len(t.Warnings) > 0 {
		m.editor.SetError("theme %s: %s", name, strings.Join(t.Warnings, ", "))
	}

	m.editor.Config.Theme = name

	return m.WithTheme(t)
}

// New creates a model around an editor with the default theme.
func New(ed *editor.Editor) Model {
	th := ui.DefaultTheme()

	return Model{editor: ed, theme: &th, alt: &altState{}}
}

// WithTheme uses a loaded theme.
func (m Model) WithTheme(t *theme.Theme) Model {
	th := ui.FromTheme(t)
	m.theme = &th

	return m
}

// Editor exposes the editor for tests.
func (m Model) Editor() *editor.Editor {
	return m.editor
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(waitEvent(m.editor.Events()), m.pendingCmd())
}

// eventMsg carries one editor event from a background goroutine.
type eventMsg struct {
	result editor.JobResult
	ch     <-chan editor.JobResult
}

func waitEvent(ch <-chan editor.JobResult) tea.Cmd {
	return func() tea.Msg {
		r, ok := <-ch
		if !ok {
			return nil
		}

		return eventMsg{result: r, ch: ch}
	}
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		return m.afterEditor()
	case tea.KeyPressMsg:
		return m.keyPress(msg)
	case altTimeoutMsg:
		return m.altTimeout(msg)
	case statusTimeoutMsg:
		m.editor.ClearStatus(msg.seq)

		return m.afterEditor()
	case tea.PasteMsg:
		m.editor.HandlePaste(msg.Content)

		return m.afterEditor()
	case tea.MouseClickMsg:
		m.mouse(tea.Mouse(msg), editor.MousePress)

		return m.afterEditor()
	case tea.MouseReleaseMsg:
		m.mouse(tea.Mouse(msg), editor.MouseRelease)

		return m.afterEditor()
	case tea.MouseMotionMsg:
		m.mouse(tea.Mouse(msg), editor.MouseMotion)

		return m.afterEditor()
	case tea.MouseWheelMsg:
		m.mouse(tea.Mouse(msg), editor.MouseWheel)

		return m.afterEditor()
	case execDoneMsg:
		m.editor.ExecDone(msg.err)

		return m.afterEditor()
	case tea.FocusMsg:
		m.editor.FocusGained()

		return m.afterEditor()
	case tea.BlurMsg:
		m.editor.SaveOnBlur()

		return m.afterEditor()
	case tea.InterruptMsg:
		return m, tea.Quit
	case jobMsg:
		if msg.done {
			return m.afterEditor()
		}

		m.editor.ApplyResult(msg.result)

		return m.afterEditor(waitJob(msg.ch))
	case eventMsg:
		m.editor.ApplyResult(msg.result)

		return m.afterEditor(waitEvent(msg.ch))
	}

	return m, nil
}

// afterEditor follows every message that may have changed the editor. It
// quits or suspends when asked, applies theme and option changes, keeps
// the layout in sync and starts queued jobs, so View only reads state.
func (m Model) afterEditor(next ...tea.Cmd) (tea.Model, tea.Cmd) {
	if m.editor.ShouldQuit() {
		return m, tea.Quit
	}

	m = m.applyThemePreview()
	m = m.applyThemeRequest()
	m.theme.SetUndercurl(m.editor.Config.Editor.Undercurl)
	m.syncLayout()
	if p := m.editor.Picker; p != nil {
		p.EnsureVisible(m.pickerLayout(p).ListHeight)
	}

	m.preparePreview()
	cmds := append([]tea.Cmd{m.pendingCmd()}, next...)
	if m.editor.TakeSuspend() {
		cmds = append(cmds, tea.Suspend)
	}

	if m.editor.TakeRedraw() {
		cmds = append(cmds, tea.ClearScreen)
	}

	if seq, ok := m.editor.TakeStatusTimer(); ok && m.editor.Config.Editor.MessageTimeout > 0 {
		wait := time.Duration(m.editor.Config.Editor.MessageTimeout) * time.Millisecond
		cmds = append(cmds, tea.Tick(wait, func(time.Time) tea.Msg { return statusTimeoutMsg{seq: seq} }))
	}

	if req := m.editor.TakeExec(); req != nil {
		cmd := termux.Command(context.Background(), req.Argv[0], req.Argv[1:]...)
		cmd.Dir = req.Dir
		cmds = append(cmds, tea.ExecProcess(cmd, func(err error) tea.Msg { return execDoneMsg{err} }))
	}

	return m, tea.Batch(cmds...)
}

// statusTimeoutMsg clears the message seq when it is still shown.
type statusTimeoutMsg struct{ seq uint64 }

// execDoneMsg reports that a program gave the terminal back.
type execDoneMsg struct{ err error }

// toKey converts a Bubble Tea key press into an editor key.
func toKey(msg tea.KeyPressMsg) keymap.Key {
	var mods keymap.Modifier
	if msg.Mod&tea.ModCtrl != 0 {
		mods |= keymap.ModCtrl
	}

	if msg.Mod&tea.ModAlt != 0 {
		mods |= keymap.ModAlt
	}

	if msg.Mod&tea.ModShift != 0 {
		mods |= keymap.ModShift
	}

	if msg.Mod&(tea.ModSuper|tea.ModMeta) != 0 {
		mods |= keymap.ModSuper
	}

	var code rune
	switch msg.Code {
	case tea.KeyEnter:
		code = keymap.KeyEnter
	case tea.KeyTab:
		code = keymap.KeyTab
	case tea.KeyBackspace:
		code = keymap.KeyBackspace
	case tea.KeyDelete:
		code = keymap.KeyDelete
	case tea.KeyInsert:
		code = keymap.KeyInsert
	case tea.KeyUp:
		code = keymap.KeyUp
	case tea.KeyDown:
		code = keymap.KeyDown
	case tea.KeyLeft:
		code = keymap.KeyLeft
	case tea.KeyRight:
		code = keymap.KeyRight
	case tea.KeyHome:
		code = keymap.KeyHome
	case tea.KeyEnd:
		code = keymap.KeyEnd
	case tea.KeyPgUp:
		code = keymap.KeyPageUp
	case tea.KeyPgDown:
		code = keymap.KeyPageDown
	case tea.KeyEscape:
		code = keymap.KeyEsc
	case tea.KeySpace:
		code = ' '
	default:
		if msg.Code >= tea.KeyF1 && msg.Code <= tea.KeyF1+23 {
			code = keymap.KeyF(int(msg.Code-tea.KeyF1) + 1)

			break
		}

		if msg.Text != "" && mods&(keymap.ModCtrl|keymap.ModAlt|keymap.ModSuper) == 0 {
			// The text already reflects shift and layout.
			code, _ = utf8.DecodeRuneInString(msg.Text)
			mods &^= keymap.ModShift
		} else {
			code = msg.Code
		}
	}

	return keymap.Key{Code: code, Mods: mods}.Normalize()
}

// bufferlineRows is 1 when the bufferline is shown.
func (m Model) bufferlineRows() int {
	switch m.editor.Config.Editor.Bufferline {
	case "always":
		return 1
	case "multiple":
		if len(m.editor.Docs) > 1 {
			return 1
		}
	}

	return 0
}

// commandRows is how many terminal rows the command line keeps, none
// when the prompt and messages go over the statusline.
func (m Model) commandRows() int {
	if m.editor.Config.Editor.CommandLine == "bottom" {
		return 1
	}

	return 0
}

// promptArea is the row of the prompt and messages: the last terminal
// row, or the statusline of the focused view.
func (m Model) promptArea() editor.Rect {
	v := m.editor.View()
	if m.commandRows() > 0 || v == nil || v.Area.H <= 0 {
		return editor.Rect{Y: max(m.height-1, 0), W: m.width, H: 1}
	}

	return editor.Rect{X: v.Area.X, Y: v.Area.Y + v.Area.H - 1 + m.bufferlineRows(), W: v.Area.W, H: 1}
}

// syncLayout gives the editor the rows left after the command line and
// the bufferline.
func (m Model) syncLayout() {
	if m.width == 0 || m.height == 0 {
		return
	}

	w, h := m.editor.Size()
	want := max(m.height-m.commandRows()-m.bufferlineRows(), 0)
	if w != m.width || h != want {
		m.editor.Resize(m.width, want)
	}
}

// mouse forwards a terminal mouse event to the editor in editor area
// coordinates.
func (m Model) mouse(ev tea.Mouse, kind editor.MouseKind) {
	button := editor.MouseNone
	switch ev.Button {
	case tea.MouseLeft:
		button = editor.MouseLeft
	case tea.MouseMiddle:
		button = editor.MouseMiddle
	case tea.MouseRight:
		button = editor.MouseRight
	case tea.MouseWheelUp:
		button = editor.MouseWheelUp
	case tea.MouseWheelDown:
		button = editor.MouseWheelDown
	}

	m.editor.HandleMouse(editor.MouseEvent{
		X: ev.X, Y: ev.Y - m.bufferlineRows(), Button: button, Kind: kind,
		Shift: ev.Mod&tea.ModShift != 0, Alt: ev.Mod&tea.ModAlt != 0,
	})
}
