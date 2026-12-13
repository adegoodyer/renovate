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
	if want := (Config{Context: "home", Namespace: "tools", Service: DefaultService}); c != want {
		t.Errorf("got %+v, want %+v", c, want)
	}
}

func TestLoadEmptyFile(t *testing.T) {
	c, err := Load(write(t, "# nothing yet\n"))
	if err != nil || c.Context != "" || c.Namespace != DefaultNamespace {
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
	if c, err := Load(""); err != nil || c.Service != DefaultService {
		t.Errorf("no default file: got %+v, %v", c, err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Error("a missing --config file was accepted")
	}
}
