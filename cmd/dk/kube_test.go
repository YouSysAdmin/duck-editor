package main

import (
	"slices"
	"testing"
)

func TestParseKube(t *testing.T) {
	t.Parallel()

	cases := []struct {
		arg      string
		resource string
		opts     []string
		bad      bool
	}{
		{arg: "k8s://secrets/alertmanager-main", resource: "secrets/alertmanager-main"},
		{arg: "k8s://deploy/api?namespace=prod", resource: "deploy/api", opts: []string{"-n", "prod"}},
		{arg: "k8s://deploy/api?ns=prod", resource: "deploy/api", opts: []string{"-n", "prod"}},
		{arg: "k8s://deploy/api?context=staging", resource: "deploy/api", opts: []string{"--context", "staging"}},
		{arg: "k8s://deploy?kubeconfig=/tmp/kc", resource: "deploy", opts: []string{"--kubeconfig", "/tmp/kc"}},
		{arg: "k8s://clusterrole/system:node", resource: "clusterrole/system:node"},
		{arg: "k8s://pod/api-7f9?ns=prod", resource: "pod/api-7f9", opts: []string{"-n", "prod"}},
		{arg: "k8s://", bad: true},
		{arg: "k8s://?ns=prod", bad: true},
		{arg: "k8s://deploy/api?container=x", bad: true},
		{arg: "k8s://deploy/api?nope=x", bad: true},
		{arg: "k8s://deploy/api:/srv", bad: true},
		{arg: "k8s://pod/:/srv", bad: true},
		{arg: "k8s://pod:/srv", bad: true},
		{arg: "kubectl://pod/etc/hosts", bad: true},
	}
	for _, c := range cases {
		got, files, err := parseKube(c.arg)
		if c.bad {
			if err == nil {
				t.Errorf("parseKube(%q) accepted %+v %+v", c.arg, got, files)
			}

			continue
		}

		if err != nil || files != nil || got.resource != c.resource || !slices.Equal(got.opts, c.opts) {
			t.Errorf("parseKube(%q) = %+v, %+v, %v, want %s %v", c.arg, got, files, err, c.resource, c.opts)
		}
	}
}

// TestParseKubeFiles reads the form with a path in a pod.
func TestParseKubeFiles(t *testing.T) {
	t.Parallel()

	for arg, want := range map[string]remoteTarget{
		"k8s://pod/api:":            {dest: "api"},
		"k8s://pod/api:/srv/a:b":    {dest: "api", path: "/srv/a:b"},
		"k8s://po/api:~/proj?ns=p":  {dest: "api", path: "~/proj", namespace: "p"},
		"k8s://pods/api:conf/a.yml": {dest: "api", path: "conf/a.yml"},
		"k8s://pod/api:/srv?namespace=prod&container=app&context=eu&kubeconfig=/tmp/kc": {
			dest: "api", path: "/srv", namespace: "prod", container: "app", context: "eu", kubeconfig: "/tmp/kc",
		},
	} {
		want.kind = "kubectl"
		if _, got, err := parseKube(arg); err != nil || got == nil || *got != want {
			t.Errorf("parseKube(%q) = %+v, %v, want %+v", arg, got, err, want)
		}
	}
}
