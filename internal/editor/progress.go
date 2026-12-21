package editor

import (
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/YouSysAdmin/duck-editor/internal/lsp"
)

// progressKey identifies a task, tokens are unique per server only.
type progressKey struct {
	client *lsp.Client
	token  string
}

// progressItem is one running server task.
type progressItem struct {
	Title      string
	Message    string
	Percentage int
}

// handleProgress tracks $/progress reports for the statusline spinner.
func (e *Editor) handleProgress(client *lsp.Client, token string, p lsp.WorkDoneProgress) {
	if e.lsp.progress == nil {
		e.lsp.progress = map[progressKey]progressItem{}
	}

	key := progressKey{client: client, token: token}
	switch p.Kind {
	case "begin":
		e.lsp.progress[key] = progressItem{Title: p.Title, Message: p.Message, Percentage: p.Percentage}
	case "report":
		item := e.lsp.progress[key]
		if p.Message != "" {
			item.Message = p.Message
		}

		if p.Percentage > 0 {
			item.Percentage = p.Percentage
		}

		e.lsp.progress[key] = item
	case "end":
		delete(e.lsp.progress, key)
		if e.Config.Editor.LSP.DisplayProgressMessages && p.Message != "" {
			e.SetStatus("%s: %s", client.Name, p.Message)
		}

		return
	}

	if e.Config.Editor.LSP.DisplayProgressMessages {
		item := e.lsp.progress[key]
		text := item.Title
		if item.Message != "" {
			text += " " + item.Message
		}

		if item.Percentage > 0 {
			text += " " + strconv.Itoa(item.Percentage) + "%"
		}

		e.SetStatus("%s: %s", client.Name, strings.TrimSpace(text))
	}
}

// clearProgress drops the progress reports of a client.
func (e *Editor) clearProgress(client *lsp.Client) {
	maps.DeleteFunc(e.lsp.progress, func(key progressKey, _ progressItem) bool { return key.client == client })
}

// spinnerFrames animate while a server works.
var spinnerFrames = []string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}

// Spinner returns the current spinner frame, empty when no server
// reports progress.
func (e *Editor) Spinner() string {
	if len(e.lsp.progress) == 0 {
		return ""
	}

	return spinnerFrames[(time.Now().UnixMilli()/100)%int64(len(spinnerFrames))]
}
