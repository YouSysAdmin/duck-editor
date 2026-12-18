package walk

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// DirSource reads the files ignore rules come from, on the host that
// holds the directory.
type DirSource struct {
	// Exists reports which of the paths exist.
	Exists func(paths []string) []bool

	// Read returns the content of a file.
	Read func(path string) ([]byte, error)

	// Home is the home directory of the user on the host, empty skips the
	// global git ignore file.
	Home string

	// ConfigHome is XDG_CONFIG_HOME on the host, empty means Home/.config.
	ConfigHome string

	// GlobalConfig is GIT_CONFIG_GLOBAL on the host, the one global git
	// config file read in place of the usual ones.
	GlobalConfig string
}

// localSource reads the files of this machine.
func localSource() DirSource {
	home, _ := os.UserHomeDir()

	return DirSource{
		Exists: func(paths []string) []bool {
			found := make([]bool, len(paths))
			for i, p := range paths {
				_, err := os.Stat(p)
				found[i] = err == nil
			}

			return found
		},
		Read:         os.ReadFile,
		Home:         home,
		ConfigHome:   os.Getenv("XDG_CONFIG_HOME"),
		GlobalConfig: os.Getenv("GIT_CONFIG_GLOBAL"),
	}
}

// repoRules loads the rules of a repository that come before its
// .gitignore files, in the order git applies them: the global excludes
// file, then info/exclude.
func repoRules(gitRoot string, opts Options, src DirSource) []*Matcher {
	common := commonGitDir(gitRoot, src.Read)
	var out []*Matcher
	load := func(path string) {
		if data, err := src.Read(path); err == nil {
			out = append(out, ParseIgnore(string(data), gitRoot))
		}
	}

	if opts.GitGlobal {
		if path := globalExcludesFile(common, src); path != "" {
			load(path)
		}
	}

	if opts.GitExclude {
		load(filepath.Join(common, "info", "exclude"))
	}

	return out
}

// commonGitDir finds the git directory that holds info/exclude and the
// config. In a worktree or a submodule .git is a file naming the git
// directory, and a worktree shares the common one of its repository.
func commonGitDir(gitRoot string, read func(string) ([]byte, error)) string {
	dir := filepath.Join(gitRoot, ".git")
	data, err := read(dir)
	if err != nil {
		return dir
	}

	target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return dir
	}

	dir = resolve(gitRoot, strings.TrimSpace(target))
	if data, err := read(filepath.Join(dir, "commondir")); err == nil {
		dir = resolve(dir, strings.TrimSpace(string(data)))
	}

	return dir
}

func resolve(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}

	return filepath.Join(base, path)
}

// globalExcludesFile returns the core.excludesFile of the git config,
// the repository config over the global ones, or the default location.
func globalExcludesFile(gitDir string, src DirSource) string {
	if src.Home == "" {
		return ""
	}

	configHome := src.ConfigHome
	if configHome == "" {
		configHome = filepath.Join(src.Home, ".config")
	}

	path := filepath.Join(configHome, "git", "ignore")
	configs := []string{filepath.Join(configHome, "git", "config"), filepath.Join(src.Home, ".gitconfig")}
	if src.GlobalConfig != "" {
		configs = []string{src.GlobalConfig}
	}

	for _, cfg := range append(configs, filepath.Join(gitDir, "config")) {
		data, err := src.Read(cfg)
		if err != nil {
			continue
		}

		if v, ok := coreExcludesFile(string(data)); ok {
			path = v
		}
	}

	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(src.Home, rest)
	}

	if !filepath.IsAbs(path) {
		return ""
	}

	return path
}

// coreExcludesFile reads core.excludesFile from git config text, the last
// value wins.
func coreExcludesFile(text string) (string, bool) {
	section := ""
	value, found := "", false
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			name, _, _ := strings.Cut(strings.Trim(line, "[]"), " ")
			section = strings.ToLower(strings.TrimSpace(name))

			continue
		}

		key, v, ok := strings.Cut(line, "=")
		if !ok || section != "core" || !strings.EqualFold(strings.TrimSpace(key), "excludesfile") {
			continue
		}

		value, found = configValue(v), true
	}

	return value, found
}

// configValue strips the blanks, quotes and the trailing comment of a git
// config value.
func configValue(v string) string {
	var sb strings.Builder
	quoted := false
	for i := 0; i < len(v); i++ {
		ch := v[i]
		switch {
		case ch == '"':
			quoted = !quoted
		case ch == '\\' && i+1 < len(v):
			i++
			sb.WriteByte(v[i])
		case !quoted && (ch == '#' || ch == ';'):
			return strings.TrimSpace(sb.String())
		default:
			sb.WriteByte(ch)
		}
	}

	return strings.TrimSpace(sb.String())
}
