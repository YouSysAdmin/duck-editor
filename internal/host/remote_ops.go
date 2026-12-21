package host

import (
	"context"
	"errors"
	"time"

	"github.com/YouSysAdmin/duck-editor/internal/search"
	"github.com/YouSysAdmin/duck-editor/internal/walk"
)

type cacheEntry struct {
	at   time.Time
	info *FileInfo
	err  error
	desc *Description
}

// changed forgets cached metadata after the files changed.
func (r *Remote) changed() {
	r.mu.Lock()
	r.cache = map[string]cacheEntry{}
	r.mu.Unlock()
}

func (r *Remote) cached(path string) (cacheEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, ok := r.cache[path]

	return e, ok && time.Since(e.at) < cacheTTL
}

// ReadFile implements Host.
func (r *Remote) ReadFile(path string) ([]byte, error) {
	resp, err := r.call(context.Background(), request{Op: opReadFile, Path: path})

	return resp.Data, err
}

// WriteFile implements Host.
func (r *Remote) WriteFile(path string, data []byte, atomic bool) error {
	defer r.changed()

	_, err := r.call(context.Background(), request{Op: opWriteFile, Path: path, Data: data, Atomic: atomic})

	return err
}

// Stat implements Host.
func (r *Remote) Stat(path string) (FileInfo, error) {
	if e, ok := r.cached(path); ok && (e.info != nil || e.err != nil) {
		if e.err != nil {
			return FileInfo{}, e.err
		}

		return *e.info, nil
	}

	resp, err := r.call(context.Background(), request{Op: opStat, Path: path})
	if errors.Is(err, ErrDisconnected) {
		return FileInfo{}, err
	}

	r.mu.Lock()
	e := r.cache[path]
	e.at, e.info, e.err = time.Now(), &resp.Info, err
	if err != nil {
		e.info = nil
	}

	r.cache[path] = e
	r.mu.Unlock()

	return resp.Info, err
}

// Exists implements Host.
func (r *Remote) Exists(paths []string) ([]bool, error) {
	resp, err := r.call(context.Background(), request{Op: opExists, Paths: paths})
	if err != nil {
		return make([]bool, len(paths)), err
	}

	return resp.Bools, nil
}

// ReadDir implements Host.
func (r *Remote) ReadDir(path string) ([]DirEntry, error) {
	resp, err := r.call(context.Background(), request{Op: opReadDir, Path: path})

	return resp.Entries, err
}

// MkdirAll implements Host.
func (r *Remote) MkdirAll(path string) error {
	defer r.changed()

	_, err := r.call(context.Background(), request{Op: opMkdirAll, Path: path})

	return err
}

// Rename implements Host.
func (r *Remote) Rename(from, to string) error {
	defer r.changed()

	_, err := r.call(context.Background(), request{Op: opRename, Path: from, To: to})

	return err
}

// Home implements Host, the home directory reported when connecting.
func (r *Remote) Home() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.home == "" {
		return "", ErrDisconnected
	}

	return r.home, nil
}

// PID implements Host, the agent of the current connection.
func (r *Remote) PID() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.pid
}

// Cwd is the directory the agent started in.
func (r *Remote) Cwd() string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.cwd
}

// LookPath implements Host.
func (r *Remote) LookPath(name string) (string, error) {
	resp, err := r.call(context.Background(), request{Op: opLookPath, Path: name})

	return resp.Text, err
}

// Run implements Host. The context bounds the command, not the call
// timeout.
func (r *Remote) Run(ctx context.Context, cmd Command) ([]byte, []byte, error) {
	defer r.changed()

	resp, err := r.call(ctx, request{Op: opRun, Cmd: cmd})
	if err != nil {
		if exitErr, ok := errors.AsType[*ExitError](err); ok {
			return resp.Data, exitErr.Stderr, err
		}

		return nil, nil, err
	}

	return resp.Data, resp.Stderr, nil
}

// Walk implements Host.
func (r *Remote) Walk(ctx context.Context, root string, opts walk.Options, fn func(rel string) bool) error {
	return r.stream(ctx, request{Op: opWalk, Path: root, Walk: opts}, func(resp response) bool {
		for _, p := range resp.Paths {
			if !fn(p) {
				return false
			}
		}

		return true
	})
}

// Search implements Host.
func (r *Remote) Search(ctx context.Context, root string, opts walk.Options, q search.Query, fn func(search.Match) bool) error {
	return r.stream(ctx, request{Op: opSearch, Path: root, Walk: opts, Query: q}, func(resp response) bool {
		for _, m := range resp.Matches {
			if !fn(m) {
				return false
			}
		}

		return true
	})
}

// Describe implements Host.
func (r *Remote) Describe(path string) (Description, error) {
	if e, ok := r.cached(path); ok && e.desc != nil {
		return *e.desc, nil
	}

	resp, err := r.call(context.Background(), request{Op: opDescribe, Path: path})
	if err != nil {
		return Description{}, err
	}

	r.mu.Lock()
	e := r.cache[path]
	if time.Since(e.at) >= cacheTTL {
		e = cacheEntry{}
	}

	e.at, e.desc = time.Now(), &resp.Desc
	r.cache[path] = e
	r.mu.Unlock()

	return resp.Desc, nil
}
