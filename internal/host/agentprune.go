package host

import (
	"os"
	"path/filepath"
	"time"
)

// agentKeep is how long an installed agent that no connection started
// stays on a remote host.
const agentKeep = 7 * 24 * time.Hour

// PruneAgents marks the agent at exe as used and removes the other
// agents installed next to it that were not started within agentKeep.
// It does nothing unless exe lives in .cache/duck/agent/<id>/dk.
func PruneAgents(exe string) {
	pruneAgents(exe, time.Now(), agentKeep)
}

func pruneAgents(exe string, now time.Time, keep time.Duration) {
	own := filepath.Dir(exe)
	root := filepath.Dir(own)
	if filepath.Base(exe) != "dk" || filepath.Base(root) != "agent" ||
		filepath.Base(filepath.Dir(root)) != "duck" || filepath.Base(filepath.Dir(filepath.Dir(root))) != ".cache" {
		return
	}

	_ = os.Chtimes(exe, now, now)

	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}

	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if !e.IsDir() || dir == own {
			continue
		}

		// A directory without a binary is an upload that never finished.
		info, err := os.Stat(filepath.Join(dir, "dk"))
		if err != nil {
			info, err = os.Stat(dir)
		}

		if err == nil && now.Sub(info.ModTime()) > keep {
			_ = os.RemoveAll(dir)
		}
	}
}
