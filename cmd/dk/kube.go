package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/YouSysAdmin/duck-editor/internal/config"
	"github.com/YouSysAdmin/duck-editor/internal/editor"
	"github.com/YouSysAdmin/duck-editor/internal/host"
)

const kubeScheme = "k8s://"

// podKinds are the names kubectl takes for the pod resource.
var podKinds = []string{"pod", "pods", "po"}

// kubeKeys are the query keys of a k8s:// URL, ns is the short form of
// namespace. container applies to the files of a pod only.
var kubeKeys = []string{"ns", "namespace", "context", "kubeconfig", "container"}

// kubeTarget is a Kubernetes object named on the command line as
// k8s://RESOURCE, such as k8s://deploy/api?ns=prod, edited the way
// :kedit does.
type kubeTarget struct {
	resource string

	// opts are the kubectl options the query named.
	opts []string
}

// parseKube reads a k8s:// URL. k8s://kind/name is an object. A colon
// after the name of a pod starts a path in its file system, as in
// k8s://pod/api:/srv, which gives a remote target instead. The path may
// be empty, relative or start with ~.
func parseKube(arg string) (kubeTarget, *remoteTarget, error) {
	fail := func(err error) (kubeTarget, *remoteTarget, error) { return kubeTarget{}, nil, err }
	rest, ok := strings.CutPrefix(arg, kubeScheme)
	if !ok {
		return fail(fmt.Errorf("%s is not a k8s:// URL", arg))
	}

	resource, rawQuery, _ := strings.Cut(rest, "?")
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", arg, err))
	}

	for _, key := range slices.Sorted(maps.Keys(query)) {
		if !slices.Contains(kubeKeys, key) {
			return fail(fmt.Errorf("k8s:// takes ns, context, kubeconfig and container, not %s", key))
		}
	}

	namespace := cmp.Or(query.Get("namespace"), query.Get("ns"))
	kubeconfig, err := localPath(query.Get("kubeconfig"))
	if err != nil {
		return fail(err)
	}

	// The name of a pod holds no colon, names of other objects may, such
	// as clusterrole/system:node.
	kind, name, _ := strings.Cut(resource, "/")
	if pod, path, ok := strings.Cut(name, ":"); ok && slices.Contains(podKinds, kind) {
		if pod == "" || strings.Contains(pod, "/") {
			return fail(fmt.Errorf("%s names no pod, use k8s://pod/name:/path", arg))
		}

		return kubeTarget{}, &remoteTarget{
			kind: "kubectl", dest: pod, path: path,
			namespace: namespace, context: query.Get("context"), container: query.Get("container"), kubeconfig: kubeconfig,
		}, nil
	}

	if strings.Contains(resource, ":/") || strings.Contains(resource, ":~") {
		return fail(errors.New("only a pod has files to open, as in k8s://pod/name:/path"))
	}

	resource = strings.Trim(resource, "/")
	if resource == "" {
		return fail(errors.New("k8s:// needs a resource such as k8s://deploy/api"))
	}

	if query.Has("container") {
		return fail(errors.New("container goes with the files of a pod, as in k8s://pod/name:/path?container=app"))
	}

	t := kubeTarget{resource: resource}
	for _, opt := range [][2]string{{"-n", namespace}, {"--context", query.Get("context")}, {"--kubeconfig", kubeconfig}} {
		if opt[1] != "" {
			t.opts = append(t.opts, opt[0], opt[1])
		}
	}

	return t, nil, nil
}

// localPath makes a path of this machine absolute, ~ is the home
// directory. An empty path stays empty.
func localPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	home, _ := os.UserHomeDir()

	return filepath.Abs(host.ExpandTilde(home, path))
}

// editKube starts a session on the object of t.
func (l *launcher) editKube(t kubeTarget, lang string) error {
	start := sessionStart{doc: editor.NewDocument("", ""), lang: lang, kube: &t}

	return l.session(host.Local{}, "", config.WorkspaceDir(), start)
}
