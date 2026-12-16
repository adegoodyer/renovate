// Package config loads the CLI's YAML config. The file is only ever read.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/adrg/xdg"
	"gopkg.in/yaml.v3"
)

const DefaultNamespace = "renovate-operator"

// Config says which operator to talk to. An empty Service means find it.
type Config struct {
	Context   string `yaml:"context"`
	Namespace string `yaml:"namespace"`
	Service   string `yaml:"service"`
	// Clusters holds what differs in one context, keyed by its name.
	Clusters map[string]Cluster `yaml:"clusters"`
}

// Cluster overrides the top-level settings in one context.
type Cluster struct {
	Namespace string `yaml:"namespace"`
	Service   string `yaml:"service"`
}

// For returns the namespace and service to use in the named context.
func (c Config) For(context string) (namespace, service string) {
	namespace, service = c.Namespace, c.Service
	if o, ok := c.Clusters[context]; ok {
		if o.Namespace != "" {
			namespace = o.Namespace
		}
		if o.Service != "" {
			service = o.Service
		}
	}
	if namespace == "" {
		namespace = DefaultNamespace
	}
	return namespace, service
}

// Path is the default config file: $XDG_CONFIG_HOME/renovate/config.yaml.
func Path() string { return filepath.Join(xdg.ConfigHome, "renovate", "config.yaml") }

// Load reads the file at path, or the default one when path is empty. Only
// the default file may be missing.
func Load(path string) (Config, error) {
	explicit := path != ""
	if !explicit {
		path = Path()
	}
	var c Config
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
			return c, fmt.Errorf("config %s: %w", path, err)
		}
	case !explicit && errors.Is(err, fs.ErrNotExist):
	default:
		return c, fmt.Errorf("config: %w", err)
	}
	return c, nil
}
