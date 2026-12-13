package cmd

import (
	"os"
	"path/filepath"
	"testing"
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
