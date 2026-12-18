package walk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCoreExcludesFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		want string
		ok   bool
	}{
		{"[core]\n\texcludesfile = ~/.gitexclude\n", "~/.gitexclude", true},
		{"[Core]\n  excludesFile = \"/a b/ignore\" ; comment\n", "/a b/ignore", true},
		{"[user]\n\texcludesfile = /x\n", "", false},
		{"[core]\n\texcludesfile = /a\n[core]\n\texcludesfile = /b # last\n", "/b", true},
	}
	for _, tt := range tests {
		got, ok := coreExcludesFile(tt.text)
		if got != tt.want || ok != tt.ok {
			t.Errorf("coreExcludesFile(%q) = %q %v want %q %v", tt.text, got, ok, tt.want, tt.ok)
		}
	}
}

func TestGlobalExcludes(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	writeFiles(t, home, map[string]string{
		".gitconfig":          "[core]\n\texcludesfile = ~/.gitexclude\n",
		".gitexclude":         "/vendor/\n*.tmp\n",
		".config/git/ignore":  "*.never\n",
		"repo/.git/HEAD":      "ref: refs/heads/master\n",
		"repo/.gitignore":     "!keep.tmp\n",
		"repo/.git/info/x":    "",
		"repo/sub/.gitignore": "",
	})
	src := localSource()
	src.Home, src.ConfigHome, src.GlobalConfig = home, "", ""
	f := NewDirFilter(repo, DefaultOptions(), src)
	cases := map[string]bool{"a.tmp": true, "keep.tmp": false, "a.never": false, "vendor": true, "main.go": false}
	for name, want := range cases {
		if got := f.Skip(name, name == "vendor"); got != want {
			t.Errorf("Skip(%q) = %v want %v", name, got, want)
		}
	}

	off := DefaultOptions()
	off.GitGlobal = false
	if NewDirFilter(repo, off, src).Skip("a.tmp", false) {
		t.Error("git-global off still reads the global excludes file")
	}

	// Without core.excludesFile the default location counts.
	src.GlobalConfig = filepath.Join(home, "missing")
	if !NewDirFilter(repo, DefaultOptions(), src).Skip("a.never", false) {
		t.Error("default global ignore file not read")
	}
}

func TestWorktreeExclude(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"main/.git/info/exclude":           "*.local\n",
		"main/.git/worktrees/wt/commondir": "../..\n",
		"wt/.git":                          "gitdir: ../main/.git/worktrees/wt\n",
		"wt/a.local":                       "",
		"wt/b.go":                          "",
	})

	var got []string
	err := Files(context.Background(), filepath.Join(root, "wt"), Options{GitExclude: true}, func(rel string) bool {
		got = append(got, rel)

		return true
	})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, []string{"b.go"}) {
		t.Errorf("worktree files = %v, want info/exclude of the main repository applied", got)
	}
}
