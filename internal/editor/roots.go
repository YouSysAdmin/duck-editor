package editor

import (
	"path/filepath"

	"github.com/YouSysAdmin/duck-editor/internal/host"
)

// ancestors returns dir and its parents up to the file system root,
// nearest first.
func ancestors(dir string) []string {
	var dirs []string
	for d := dir; d != ""; d = filepath.Dir(d) {
		dirs = append(dirs, d)
		if filepath.Dir(d) == d {
			break
		}
	}

	return dirs
}

// markersIn reports for every dir which of names exist in it, with one
// lookup on the host. A failed lookup finds nothing.
func markersIn(h host.Host, dirs, names []string) [][]bool {
	candidates := make([]string, 0, len(dirs)*len(names))
	for _, dir := range dirs {
		for _, name := range names {
			candidates = append(candidates, filepath.Join(dir, name))
		}
	}

	found, _ := h.Exists(candidates)
	rows := make([][]bool, len(dirs))
	for i := range rows {
		if (i+1)*len(names) <= len(found) {
			rows[i] = found[i*len(names) : (i+1)*len(names)]
		} else {
			rows[i] = make([]bool, len(names))
		}
	}

	return rows
}
