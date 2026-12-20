package editor

import (
	"path/filepath"
	"strings"
)

// RelativeTo returns path relative to base when it lies inside base.
func RelativeTo(base, path string) (string, bool) {
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}

	return rel, true
}
