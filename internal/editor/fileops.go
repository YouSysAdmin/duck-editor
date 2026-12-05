package editor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/host"
)

// fileOps creates, moves, copies and deletes files for a view of the
// file system such as the explorer or the file tree. It asks in dialogs
// and changes the files in the background.
type fileOps struct {
	host host.Host

	// asRoot changes the files through sudo.
	asRoot bool

	// dir is the directory typed names are relative to.
	dir func() string

	// targets are the paths an operation acts on.
	targets func() []string

	// start runs when the files start to change, finish once they
	// changed with the path to select, also after an error.
	start  func(e *Editor)
	finish func(e *Editor, sel string, err error)
}

// resolve turns typed input into a path, relative to dir, ~ for home.
func (o *fileOps) resolve(input string) (string, error) {
	path, err := host.ExpandHome(o.host, strings.TrimSpace(input))
	if err != nil {
		return "", err
	}

	if !filepath.IsAbs(path) {
		path = filepath.Join(o.dir(), path)
	}

	return filepath.Clean(path), nil
}

// askCreate asks for the name of a new file, or of a directory when it
// ends in a slash, and creates it with missing parents.
func (o *fileOps) askCreate(cx *Context, value string) {
	cx.Editor.openInputDialog("Create", "name: ", value, "create", func(cx *Context, input string) {
		e := cx.Editor
		path, err := o.resolve(input)
		if err != nil {
			e.SetError("%v", err)

			return
		}

		dir := strings.HasSuffix(input, "/")
		o.run(e, "create "+input, path, func(ctx context.Context) error {
			if found, _ := o.host.Exists([]string{path}); len(found) == 1 && found[0] {
				return fmt.Errorf("%s exists", path)
			}

			if dir {
				return o.mkdir(ctx, path)
			}

			if err := o.mkdir(ctx, filepath.Dir(path)); err != nil {
				return err
			}

			if o.asRoot {
				return o.tool(ctx, "touch", "--", path)
			}

			return o.host.WriteFile(path, nil, false)
		}, nil)
	})
}

// askMove asks where the targets go and moves or copies them there.
// One entry takes a new name, several go into a directory.
func (o *fileOps) askMove(cx *Context, copying bool) {
	targets := o.targets()
	if len(targets) == 0 {
		return
	}

	verb, title := "rename", "Rename"
	if copying {
		verb, title = "copy", "Copy"
	}

	dir := o.dir()
	label, value := "to: ", displayPath(dir, targets[0])
	if len(targets) > 1 {
		if !copying {
			verb, title = "move", "Move"
		}

		label = fmt.Sprintf("%d entries to: ", len(targets))
		value = dir + string(filepath.Separator)
	}

	cx.Editor.openInputDialog(title, label, value, verb, func(cx *Context, input string) {
		e := cx.Editor
		dest, err := o.resolve(input)
		if err != nil {
			e.SetError("%v", err)

			return
		}

		var moved [][2]string
		into := len(targets) > 1 || isDir(o.host, dest)
		op := func(ctx context.Context) error {
			if into {
				if err := o.mkdir(ctx, dest); err != nil {
					return err
				}
			}

			for _, t := range targets {
				to := dest
				if into {
					to = filepath.Join(dest, filepath.Base(t))
				}

				if to == t {
					continue
				}

				if found, _ := o.host.Exists([]string{to}); len(found) == 1 && found[0] {
					return fmt.Errorf("%s exists", to)
				}

				if err := o.mkdir(ctx, filepath.Dir(to)); err != nil {
					return err
				}

				if err := o.transfer(ctx, t, to, copying); err != nil {
					return err
				}

				moved = append(moved, [2]string{t, to})
			}

			return nil
		}
		done := func(e *Editor) {
			if copying {
				return
			}

			for _, m := range moved {
				e.followMove(o.host, m[0], m[1])
			}
		}
		sel := dest
		if into && len(targets) == 1 {
			sel = filepath.Join(dest, filepath.Base(targets[0]))
		}

		o.run(e, verb, sel, op, done)
	})
}

// displayPath shows path relative to dir when it lies inside.
func displayPath(dir, path string) string {
	if rel, ok := RelativeTo(dir, path); ok {
		return rel
	}

	return path
}

// confirmDelete asks before removing the targets with everything below
// them.
func (o *fileOps) confirmDelete(cx *Context) {
	targets := o.targets()
	if len(targets) == 0 {
		return
	}

	what := filepath.Base(targets[0])
	if len(targets) > 1 {
		what = fmt.Sprintf("%d entries", len(targets))
	}

	yes := func(cx *Context) {
		o.run(cx.Editor, "delete", "", func(ctx context.Context) error {
			for _, t := range targets {
				if err := o.tool(ctx, "rm", "-r", "--", t); err != nil {
					return err
				}
			}

			return nil
		}, nil)
	}
	no := func(cx *Context) { cx.Editor.SetStatus("not deleted") }
	cx.Editor.openQuestion("Delete", "delete "+what+"?", yes, no)
}

// run changes the files in the background. done runs first on the
// editor once op ended, also after an error, then finish.
func (o *fileOps) run(e *Editor, what, sel string, op func(ctx context.Context) error, done func(e *Editor)) {
	if o.start != nil {
		o.start(e)
	}

	ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
	e.queueJob(ctx, func(ctx context.Context, emit func(JobResult)) {
		defer cancel()

		err := op(ctx)
		emit(func(e *Editor) {
			if done != nil {
				done(e)
			}

			if err != nil {
				e.SetError("%s: %v", what, err)
			}

			if o.finish != nil {
				o.finish(e, sel, err)
			}
		})
	})
}

// mkdir creates dir with its parents.
func (o *fileOps) mkdir(ctx context.Context, dir string) error {
	if o.asRoot {
		return o.tool(ctx, "mkdir", "-p", "--", dir)
	}

	return o.host.MkdirAll(dir)
}

// transfer moves or copies from to the free path to.
func (o *fileOps) transfer(ctx context.Context, from, to string, copying bool) error {
	switch {
	case copying:
		return o.tool(ctx, "cp", "-R", "--", from, to)
	case o.asRoot:
		return o.tool(ctx, "mv", "--", from, to)
	}

	return o.host.Rename(from, to)
}

// tool runs a file tool on the host, through sudo as root, and returns
// its complaint on failure.
func (o *fileOps) tool(ctx context.Context, name string, args ...string) error {
	cmd := host.Command{Name: name, Args: args}
	if o.asRoot {
		cmd = host.Command{Name: sudoCommand, Args: append([]string{"-n", name}, args...)}
	}

	_, stderr, err := o.host.Run(ctx, cmd)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return errors.New(msg)
		}

		return err
	}

	return nil
}
