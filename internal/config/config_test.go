package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"
)

func write(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	c, err := Load(write(t, "context: home\nnamespace: tools\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Context != "home" || c.Namespace != "tools" || c.Service != "" {
		t.Errorf("got %+v", c)
	}
}

func TestFor(t *testing.T) {
	c, err := Load(write(t, `context: home
service: top
clusters:
  away:
    namespace: tools
  other:
    service: op
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ context, namespace, service string }{
		{"home", DefaultNamespace, "top"},
		{"away", "tools", "top"},
		{"other", DefaultNamespace, "op"},
	} {
		if ns, svc := c.For(tc.context); ns != tc.namespace || svc != tc.service {
			t.Errorf("%s: got %s %s, want %s %s", tc.context, ns, svc, tc.namespace, tc.service)
		}
	}
	if ns, svc := (Config{}).For("home"); ns != DefaultNamespace || svc != "" {
		t.Errorf("no config: got %q %q", ns, svc)
	}
}

func TestLoadUnknownClusterKey(t *testing.T) {
	if _, err := Load(write(t, "clusters:\n  home:\n    servce: op\n")); err == nil {
		t.Error("a misspelt key under clusters was accepted")
	}
}

func TestLoadEmptyFile(t *testing.T) {
	c, err := Load(write(t, "# nothing yet\n"))
	if err != nil || c.Context != "" || c.Namespace != "" || c.Service != "" {
		t.Errorf("got %+v, %v", c, err)
	}
}

func TestLoadUnknownKey(t *testing.T) {
	if _, err := Load(write(t, "contxt: home\n")); err == nil {
		t.Error("a misspelt key was accepted")
	}
}

func TestLoadMissing(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	xdg.Reload()
	t.Cleanup(xdg.Reload)
	if c, err := Load(""); err != nil || c.Context != "" {
		t.Errorf("no default file: got %+v, %v", c, err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Error("a missing --config file was accepted")
	}
}
