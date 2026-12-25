---
title: Remote editing
description: ssh, containers, pods
weight: 30
icon: server
---

# Remote editing

Duck edits files on another machine, in a container or in a pod while the
editor runs on yours:

```sh
dk build-server:proj/main.go            # ssh, scp style, relative to the home directory
dk ssh://deploy@build-server:2222/srv/app
dk ssh://deploy@10.0.0.5:~/proj         # host:path after the scheme too, ~ is the home directory
dk ssh://deploy@10.0.0.5:2222:~/proj    # the port, then the path
dk docker://web/workspaces/app          # a running container
dk docker://node@web                    # as another user, in the container's working directory
dk k8s://pod/api-7f9c:/srv?ns=prod&container=app&context=eu
```

After `ssh://` the path follows the host either after a slash, as in a URL
(`/~/proj` for the home directory), or after a colon, scp style, so `~` and
relative paths need no leading slash. Digits right after the host are the
port, a colon behind them starts the path.

The path in a pod follows its name after a colon, `k8s://pod/api-7f9c:` starts
in the working directory of the container. Without the colon
`k8s://pod/api-7f9c` is the pod object itself as YAML, like any other
`k8s://kind/name`, see [Ops tools](ops.md#kubernetes-objects). Both forms take
`ns` (or `namespace`), `context` and `kubeconfig`, `container` picks a container
of the pod for its files.

A directory opens the file explorer in it, a file opens the file. Without a
path the session starts where the other side starts: the home directory
over ssh, the working directory of a container or pod.

## How it works

The editor, your config, themes and grammars stay on your machine, so typing
never waits for the network. Everything that touches the files runs on the
other side, in an agent: reading and writing files, the file picker, global
search, git, shell commands, formatters and language servers. Language
servers see the real paths there, and run with the tools installed there.

The agent is `dk` itself (`dk agent`), started through `ssh`, `docker exec`
or `kubectl exec`. Your ssh config, keys and agent apply. On the first
connection it is installed into `~/.cache/duck/agent/` on the other side:

- a release installs the static agent of your version,
  `dk-agent-<os>-<arch>`, downloaded from GitHub on your machine, checked
  against `SHA256SUMS` and copied. It is built without cgo and grammars, so
  it is small and on Linux runs on any C library, Alpine and other musl
  images included. The other side needs neither `curl` nor `wget`, only
  `sh`. When it has `gzip`, the agent is sent compressed,
- a release from before the static agents falls back to the full `dk`, the
  running one when the system matches. On Linux it needs glibc, on Alpine
  `apk add gcompat`,
- a development build uses the running `dk` when the system matches, else
  `~/.cache/duck/agent/dk-<os>-<arch>`, built by `task agent`.

The other side may run Linux on amd64 or arm64, or macOS on Apple silicon.

## Workspaces

`~/.config/duck/workspaces.yaml` is your list of projects, keyed by name:
a directory on this machine, a host, a container or a pod.

```yaml
worker:
  description: build server # shown in the picker and matched by its filter
  host: 10.0.0.1 # an address or a Host of ~/.ssh/config
  port: 2222
  user: deploy
  identity: ~/.ssh/worker # passed to ssh with -i
  path: /srv/app
mailyard:
  path: ~/Projects/private/mailyard # no host: this machine
app:
  docker: app
  path: /srv
api:
  kubectl: api-7d9f
  namespace: prod # context, container and kubeconfig are the other keys
  path: /app
```

A project may keep its own in `.duck/workspaces.yaml`, an infrastructure
repository with its servers for instance. dk reads the one of the
project it starts in, next to yours, and a project workspace replaces one
of yours with the same name. A relative local `path` there starts at the
project root.

`dk @worker` opens one, `dk -w` starts with their picker. In the editor
`:ws [name]` or `space W` switches: the session ends, with unsaved
buffers it refuses, and the other workspace opens with its explorer. The
picker marks the workspace of this session with `*` and lists it last.
When the project has workspaces of its own the picker lists only those,
`C-i` adds yours, without project workspaces it lists yours.
`:ws-add [name]` saves where this session works, a directory here or
the host, container or pod with its working directory, under the name
given or the name of the working directory. `:ws-add --project [name]`
writes the `.duck/workspaces.yaml` of the project dk started in instead,
a local path inside the project relative to its root.

The hosts of `~/.ssh/config` are not workspaces, they have their own
picker: `dk -H`, `:host [name]` or `space H` open one over ssh in its
home directory. `:dh` accepts a workspace or an ssh host. There is no password field, a
password in this file would sit there in the clear. ssh asks for one when
the session starts, a key in `identity` or the ssh agent needs none.

## Your environment there

ssh, docker exec and kubectl exec start commands without your shell
startup files, so tools a version manager such as goenv, nvm or pyenv puts
into `PATH` would be missing. The agent therefore runs your shell once when
it starts, as an interactive login shell, and takes over its environment:
`~/.zshrc` and `~/.bashrc` count as well as `~/.zprofile` and `~/.profile`.
The shell is `$SHELL`, or your login shell from `/etc/passwd` in a
container. `PATH` keeps the entries it already had, so tools from a
container image stay found.

The shell runs without a terminal and gets five seconds. When that fails,
for example because the startup file starts tmux or zellij, the agent tries
a plain login shell instead. `editor.remote-env` in your `config.yaml`
changes this:

| Value         | Takes over                                                              |
| ------------- | ----------------------------------------------------------------------- |
| `interactive` | an interactive login shell, then a login shell (default)                |
| `login`       | a login shell only, for startup files that misbehave without a terminal |
| `none`        | nothing, the environment ssh or docker exec gives                       |

The environment is read once per connection, after changing startup files
`:reconnect` picks the change up. Hooks that run at the prompt, such as
direnv, do not apply. Version managers that choose the version per
directory through shims, such as a `.go-version` file for goenv, work: the
language servers start in the project root.

`:journal`, `:dlogs` and `:klogs` follow logs on the other side, see
`:help`. `:kedit deploy/api` edits a Kubernetes object with the kubectl
there.

`:config-open` and `:log-open` open the files of your machine. A `.duck/`
project directory is read from the other side. `:wl path` (`:write-local`)
saves a copy of the buffer on your machine, a relative path starts in the
directory `dk` was started in, the buffer stays bound to the remote file.

`:tail /var/log/app.log` follows a growing file on the other side: `tail -F`
runs there and new lines come in at the end of a read only buffer. It
keeps the last `tail-lines` lines, 10000 by default, and only the lines on
screen are highlighted, so a busy log stays cheap. After a reconnect it
goes on with new lines, the ones written while offline are not fetched.

## Connection loss

The statusline shows the host on the right, such as `ssh://build-server`.
When the connection drops it turns into `ssh://build-server: no connection`
and the editor reconnects by itself, first after a second, then less and
less often. A hung network is noticed within seconds.

Meanwhile your edits stay in the buffers, a save fails with a message and
works again once connected. After reconnecting the language servers restart
and files changed in between are reloaded or reported. `:reconnect` tries
right away.

Reconnecting over ssh needs key based login: a password can be typed only
for the first connection, before the editor takes the terminal.

## Notes

- Opening and saving files waits for one round trip to the other side.
- Language servers are started in the project root found on the other side,
  and are told the agent's process to watch, so they exit with it.
- `%sh{...}` and `:sh` commands run on the other side. URLs opened with `gf`
  and the system clipboard stay on yours.
- Web pages a language server opens, such as the free symbols, assembly or
  package documentation pages of gopls, are served on the other side's
  loopback address. Duck relays them through the agent to a local port and
  opens that in your browser.
- Mosh cannot carry the connection, it transports a terminal screen rather
  than a byte stream. `mosh host -- dk file` works when `dk` is installed
  there, that is editing over the terminal instead.
