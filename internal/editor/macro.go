package editor

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/YouSysAdmin/duck-editor/internal/keymap"
)

func init() {
	register("record_macro", "Record macro", recordMacro)
	register("replay_macro", "Replay macro", replayMacro)
}

// macroString writes keys in the notation ParseMacro reads.
func macroString(keys []keymap.Key) string {
	var sb strings.Builder
	for _, k := range keys {
		s := k.String()
		if utf8.RuneCountInString(s) == 1 && s != "<" && s != ">" {
			sb.WriteString(s)
		} else {
			sb.WriteString("<" + s + ">")
		}
	}

	return sb.String()
}

// recordMacro starts recording keys into a register or stops and stores
// the recording.
func recordMacro(cx *Context) {
	e := cx.Editor
	if rec := e.macro.recording; rec != nil {
		e.macro.recording = nil
		// The key that ended the recording is not part of it.
		keys := rec.keys
		if len(keys) > 0 {
			keys = keys[:len(keys)-1]
		}

		if err := e.writeRegister(rec.register, []string{macroString(keys)}); err != nil {
			e.SetError("%v", err)

			return
		}

		e.SetStatus("recorded to register [%c]", rec.register)

		return
	}

	reg := cx.Register('@')
	e.macro.recording = &macroRecording{register: reg}
	e.SetStatus("recording to register [%c]", reg)
}

// replayMacro feeds the keys stored in a register count times.
func replayMacro(cx *Context) {
	e := cx.Editor
	reg := cx.Register('@')
	if slices.Contains(e.macro.replaying, reg) {
		e.SetError("cannot replay from register [%c] because already replaying from same register", reg)

		return
	}

	values, ok := e.readRegister(reg)
	if !ok || len(values) != 1 {
		e.SetError("register [%c] empty", reg)

		return
	}

	keys, err := keymap.ParseMacro(values[0])
	if err != nil {
		e.SetError("invalid macro: %v", err)

		return
	}

	count := cx.Count()
	e.macro.replaying = append(e.macro.replaying, reg)
	defer func() { e.macro.replaying = e.macro.replaying[:len(e.macro.replaying)-1] }()
	// The whole replay is one undo step in every document it changes.
	held := e.documentsByID()
	for _, doc := range held {
		doc.historyHold++
	}

	defer func() {
		for _, doc := range held {
			doc.historyHold--
			doc.AppendChangesToHistory()
		}
	}()

	for range count {
		for _, k := range keys {
			e.HandleKey(k)
		}
	}
}
