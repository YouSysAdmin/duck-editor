package editor

import (
	"cmp"
	"fmt"
	"os"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/host"
)

func init() {
	typedCommands = append(typedCommands,
		typedCommand{names: []string{"change-current-directory", "cd"}, doc: "Change the current working directory", run: func(cx *Context, args []string) error {
			dir := ""
			if len(args) > 0 {
				dir = args[0]
			}

			return cx.Editor.changeDirectory(dir)
		}},
		typedCommand{names: []string{"show-directory", "pwd"}, doc: "Show the current working directory", run: func(cx *Context, _ []string) error {
			cx.Editor.SetStatus("%s", cx.Editor.WorkingDir())

			return nil
		}},
		typedCommand{names: []string{"push-directory", "pushd"}, doc: "Push the current working directory onto the stack and change to another", run: func(cx *Context, args []string) error {
			if len(args) != 1 {
				return errArgument("push-directory", "a directory")
			}

			cwd := cx.Editor.WorkingDir()
			if err := cx.Editor.changeDirectory(args[0]); err != nil {
				return err
			}

			cx.Editor.dirs.stack = append(cx.Editor.dirs.stack, cwd)

			return nil
		}},
		typedCommand{names: []string{"pop-directory", "popd"}, doc: "Pop a directory off the stack and change to it", run: func(cx *Context, _ []string) error {
			e := cx.Editor
			if len(e.dirs.stack) == 0 {
				return cmdError("directory stack is empty")
			}

			dir := e.dirs.stack[len(e.dirs.stack)-1]
			e.dirs.stack = e.dirs.stack[:len(e.dirs.stack)-1]

			return e.changeDirectory(dir)
		}},
		typedCommand{names: []string{"show-directory-stack", "dirs"}, doc: "Show the directory stack", run: func(cx *Context, _ []string) error {
			e := cx.Editor
			if len(e.dirs.stack) == 0 {
				e.SetStatus("directory stack is empty")

				return nil
			}

			e.SetStatus("%s", strings.Join(e.dirs.stack, " "))

			return nil
		}},
	)
}

// changeDirectory switches the working directory, defaulting to home.
func (e *Editor) changeDirectory(dir string) error {
	if dir == "-" {
		if e.dirs.prev == "" {
			return cmdError("no previous directory")
		}

		dir = e.dirs.prev
	}

	from := e.WorkingDir()
	dir, err := host.ExpandHome(e.Host, cmp.Or(dir, "~"))
	if err != nil {
		return err
	}

	if e.Remote() {
		dir = e.absPath(dir)
		if !isDir(e.Host, dir) {
			return fmt.Errorf("cd %s: not a directory", dir)
		}

		e.dirs.work = dir
	} else if err := os.Chdir(dir); err != nil {
		return err
	}

	e.dirs.chosen = true
	e.dirs.prev = from
	e.SetStatus("current working directory is now %s", e.WorkingDir())

	return nil
}
