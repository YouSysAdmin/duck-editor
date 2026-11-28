package host

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPruneAgents removes agents unused for longer than the keep time
// and keeps the running one and recently started ones.
func TestPruneAgents(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".cache", "duck", "agent")
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	for _, id := range []string{"own", "recent", "stale", "partial"} {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		name := "dk"
		if id == "partial" {
			name = "dk.tmp"
		}

		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o755); err != nil {
			t.Fatal(err)
		}

		if id != "recent" {
			_ = os.Chtimes(filepath.Join(dir, name), old, old)
			_ = os.Chtimes(dir, old, old)
		}
	}

	exe := filepath.Join(root, "own", "dk")
	pruneAgents(exe, now, 24*time.Hour)

	for id, want := range map[string]bool{"own": true, "recent": true, "stale": false, "partial": false} {
		_, err := os.Stat(filepath.Join(root, id))
		if got := err == nil; got != want {
			t.Errorf("%s kept %v, want %v", id, got, want)
		}
	}

	info, err := os.Stat(exe)
	if err != nil || now.Sub(info.ModTime()) > time.Minute {
		t.Errorf("running agent not marked as used")
	}
}

// TestPruneAgentsElsewhere leaves a binary outside the agent cache alone.
func TestPruneAgentsElsewhere(t *testing.T) {
	root := t.TempDir()
	other := filepath.Join(root, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(other, old, old)
	pruneAgents(filepath.Join(root, "bin", "dk"), time.Now(), time.Hour)
	if _, err := os.Stat(other); err != nil {
		t.Errorf("removed a directory outside the agent cache")
	}
}
