package editor

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the global git config and ignore file of the user out
// of the tests.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "dk-test-config")
	if err != nil {
		panic(err)
	}

	for key, value := range map[string]string{"XDG_CONFIG_HOME": dir, "GIT_CONFIG_GLOBAL": filepath.Join(dir, "gitconfig")} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
