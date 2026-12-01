package editor

import (
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// openMessages shows the recent messages in a scratch buffer, the newest
// last with the cursor on it.
func openMessages(cx *Context, _ []string) error {
	e := cx.Editor
	if len(e.messages) == 0 {
		return cmdError("no messages")
	}

	var sb strings.Builder
	for _, m := range e.messages {
		if m.IsError {
			sb.WriteString("error: ")
		}

		sb.WriteString(strings.TrimRight(m.Text, "\n"))
		sb.WriteByte('\n')
	}

	doc := e.NewScratch(ActionReplace)
	tx := edit.ChangeText(doc.Text(), []edit.Change{{From: 0, To: 0, Text: sb.String()}})
	doc.Apply(&tx)
	doc.AppendChangesToHistory()
	text := doc.Text()
	doc.SetSelection(edit.PointSelection(text.LineToChar(max(text.LenLines()-2, 0))))
	doc.markSaved()

	return nil
}
