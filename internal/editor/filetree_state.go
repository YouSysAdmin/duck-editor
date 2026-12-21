package editor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// fileTreeState is the file tree of a working directory kept between
// sessions.
type fileTreeState struct {
	Visible  bool     `json:"visible"`
	Root     string   `json:"root"`
	Expanded []string `json:"expanded"`
}

// fileTreeStatePath is the state file of the tree of the working
// directory on the workspace host.
func (e *Editor) fileTreeStatePath() string {
	sum := sha256.Sum256([]byte(e.Host.Name() + e.WorkingDir()))

	return filepath.Join(e.session.dir, "file-tree", hex.EncodeToString(sum[:16])+".json")
}

// saveFileTree records whether the tree is shown and the directories it
// has expanded. A session that never showed it leaves the state alone.
func (e *Editor) saveFileTree() {
	t := e.FileTree
	if t == nil || t.host.Name() != e.Host.Name() {
		return
	}

	state := fileTreeState{Visible: t.visible, Root: t.root.path}
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		for _, c := range n.children {
			if c.dir && c.expanded {
				state.Expanded = append(state.Expanded, c.path)
				walk(c)
			}
		}
	}
	walk(t.root)

	data, err := json.Marshal(state)
	if err == nil {
		err = writeFileAtomic(e.fileTreeStatePath(), data)
	}

	if err != nil {
		e.logf("file tree: %v", err)
	}
}

// RestoreFileTree shows the tree again when the last session in the
// working directory ended with it shown, with its directories expanded.
// It reports whether it did.
func (e *Editor) RestoreFileTree() bool {
	if !e.persisting() {
		return false
	}

	data, err := os.ReadFile(e.fileTreeStatePath())
	if err != nil {
		return false
	}

	var state fileTreeState
	if json.Unmarshal(data, &state) != nil || !state.Visible || state.Root == "" || !isDir(e.Host, state.Root) {
		return false
	}

	t := newFileTree(e.Host, state.Root)
	for _, path := range state.Expanded {
		t.restore[path] = true
	}

	e.FileTree = t
	e.ShowFileTree()

	return true
}
