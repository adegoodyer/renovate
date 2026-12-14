package cmd

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCompleteContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(`apiVersion: v1
kind: Config
contexts:
- {name: admin@home, context: {cluster: home}}
- {name: admin@away, context: {cluster: away}}
- {name: other, context: {cluster: other}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	for _, command := range []string{"status", "logs"} {
		// Never reaches for the cluster: ":4" is "no file names either".
		res := run(t, "7.2.0", "[]", "__complete", command, "--context", "admin")
		if res.out != "admin@away\nadmin@home\n:4\n" || res.opened != 0 {
			t.Errorf("%s: got %q, opened %d", command, res.out, res.opened)
		}
	}
}

const completeJobs = `[
	{"name":"apps","namespace":"ops","projects":[{"name":"acme/web","status":"running"},{"name":"acme/api","status":"completed"}]},
	{"name":"all","namespace":"ops","projects":[{"name":"acme/web","status":"completed"},{"name":"other/docs","status":"completed"},{"name":"acme/\u001b[31mred","status":"running"}]},
	{"name":"infra","namespace":"ops","suspended":true,"projects":[]}]`

func TestCompleteNames(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"status ", "acme/api acme/web all apps infra other/docs"},
		{"status a", "acme/api acme/web all apps"},
		{"status acme/w", "acme/web"},
		{"status nope", ""},
		{"status apps ", ""},
		{"run a", "acme/api acme/web all apps"},
		{"run --dry-run a", "acme/api acme/web"},
		{"run --job apps ", "acme/api acme/web"},
		{"logs ", "acme/api acme/web other/docs"},
		{"logs --job all ", "acme/web other/docs"},
		{"logs --job ", "all apps infra"},
		{"logs acme/api --job ", "apps"},
		{"cancel ", "acme/web"},
		{"cancel acme/web --job a", "all apps"},
		{"discover ", "all apps infra"},
		{"suspend ", "all apps"},
		{"suspend apps ", "all"},
		{"suspend --all ", ""},
		{"resume ", "infra"},
	} {
		args := append([]string{"__complete", "--context", "home"}, strings.Split(tc.line, " ")...)
		res := run(t, "7.2.0", completeJobs, args...)
		want := strings.ReplaceAll(tc.want, " ", "\n") + "\n:4\n"
		if res.code != 0 || strings.TrimPrefix(res.out, "\n") != strings.TrimPrefix(want, "\n") {
			t.Errorf("%q: exit %d, got %q, want %q", tc.line, res.code, res.out, want)
		}
	}
}

func TestCompleteSuggestsNothingOnErrors(t *testing.T) {
	// No cluster named, so there is nothing to ask.
	res := run(t, "7.2.0", completeJobs, "__complete", "status", "")
	if res.out != ":4\n" || res.opened != 0 {
		t.Errorf("no context: got %q, opened %d", res.out, res.opened)
	}
	// Tab must not hang on an operator that doesn't answer.
	began := time.Now()
	res = runAgainst(t, context.Background(), func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"__complete", "--context", "home", "status", "")
	if took := time.Since(began); res.out != ":4\n" || took > 2*completeTimeout {
		t.Errorf("no answer: got %q after %s", res.out, took)
	}
}
