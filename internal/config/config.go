// Package config keeps the sites you're logged in to and your defaults. Tokens go
// in the system keyring, or in a separate private file when there isn't one.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"go.yaml.in/yaml/v4"
)

type Site struct {
	Host    string `yaml:"host"`
	CloudID string `yaml:"cloud_id"`
	// Gateway is true for tokens with scopes, which only work through api.atlassian.com.
	Gateway  bool     `yaml:"gateway"`
	Email    string   `yaml:"email"`
	Name     string   `yaml:"name"`
	Projects []string `yaml:"projects,flow"`
}

type Config struct {
	DefaultSite    string `yaml:"default_site,omitempty"`
	DefaultProject string `yaml:"default_project,omitempty"`
	// DefaultBoard is a board's ID.
	DefaultBoard string `yaml:"default_board,omitempty"`
	// Branch is the template for branch names, and BranchCommand what makes a branch.
	Branch        string `yaml:"branch,omitempty"`
	BranchCommand string `yaml:"branch_command,omitempty"`
	// Fields are short names for fields: one name, or several separated by commas to
	// use whichever a project has.
	Fields map[string]string `yaml:"fields,omitempty"`
	Sites  []*Site           `yaml:"sites,omitempty"`

	dir string
}

// Dir is where the files live: JIRA_CONFIG_DIR, or the usual place for the platform.
func Dir(getenv func(string) string) (string, error) {
	if d := getenv("JIRA_CONFIG_DIR"); d != "" {
		return d, nil
	}
	if d := getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "jira"), nil
	}
	if runtime.GOOS == "windows" {
		d, err := os.UserConfigDir()
		return filepath.Join(d, "jira"), err
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config", "jira"), err
}

func Load(dir string) (*Config, error) {
	c := &Config{dir: dir}
	if err := read(c.file(), c); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) file() string { return filepath.Join(c.dir, "config.yaml") }

func (c *Config) Save() error { return write(c.file(), c) }

// Site finds a site by host, or nil.
func (c *Config) Site(host string) *Site {
	for _, s := range c.Sites {
		if s.Host == host {
			return s
		}
	}
	return nil
}

// Put adds a site, or replaces the one with the same host. The first is the default.
func (c *Config) Put(s *Site) {
	if i := slices.IndexFunc(c.Sites, func(o *Site) bool { return o.Host == s.Host }); i >= 0 {
		c.Sites[i] = s
	} else {
		c.Sites = append(c.Sites, s)
	}
	if c.DefaultSite == "" {
		c.DefaultSite = s.Host
	}
}

// Remove forgets a site, and makes another the default if it was.
func (c *Config) Remove(host string) {
	c.Sites = slices.DeleteFunc(c.Sites, func(s *Site) bool { return s.Host == host })
	if c.DefaultSite == host {
		c.DefaultSite = ""
		if len(c.Sites) > 0 {
			c.DefaultSite = c.Sites[0].Host
		}
	}
}

func read(file string, v any) error {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// write replaces the file in one step, so another terminal never reads half of it.
func write(file string, v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".tmp-*") // created 0600
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
