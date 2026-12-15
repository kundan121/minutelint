// Package config reads .minutelint.yml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/bmatcuk/doublestar/v4"
	"gopkg.in/yaml.v3"

	"github.com/kundan121/minutelint/internal/rules"
)

// FileNames are the config file names looked for, in order.
var FileNames = []string{".minutelint.yml", ".minutelint.yaml"}

// Config is the parsed config file. The zero value means "defaults".
type Config struct {
	// Disable lists rule IDs or names to turn off.
	Disable []string `yaml:"disable"`
	// Severity overrides a rule's severity: {ML004: warning}.
	Severity map[string]string `yaml:"severity"`
	// Ignore lists glob patterns (with **) of workflow files to skip.
	Ignore []string `yaml:"ignore"`
	// Settings tunes rule thresholds. Unset fields keep their defaults.
	Settings SettingsConfig `yaml:"settings"`

	dir      string
	disabled map[string]bool
	severity map[string]rules.Severity
}

// Find returns the config file in dir, if there is one.
func Find(dir string) (string, bool) {
	for _, n := range FileNames {
		p := filepath.Join(dir, n)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

// Load reads and validates a config file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.dir = filepath.Dir(path)
	return c, nil
}

// Parse parses and validates config YAML. Unknown keys and unknown rules
// are errors, so typos don't silently do nothing.
func Parse(b []byte) (*Config, error) {
	c := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if err := c.init(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) init() error {
	c.disabled = map[string]bool{}
	c.severity = map[string]rules.Severity{}
	for _, d := range c.Disable {
		r, ok := rules.Lookup(d)
		if !ok {
			return fmt.Errorf("disable: unknown rule %q", d)
		}
		c.disabled[r.ID()] = true
	}
	keys := make([]string, 0, len(c.Severity))
	for k := range c.Severity {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r, ok := rules.Lookup(k)
		if !ok {
			return fmt.Errorf("severity: unknown rule %q", k)
		}
		s, err := rules.ParseSeverity(c.Severity[k])
		if err != nil {
			return fmt.Errorf("severity.%s: %w", k, err)
		}
		if s == rules.SeverityNone {
			return fmt.Errorf("severity.%s: use disable to turn a rule off", k)
		}
		c.severity[r.ID()] = s
	}
	for name, v := range map[string]*int{
		"matrix-max-jobs":       c.Settings.MatrixMaxJobs,
		"max-timeout-minutes":   c.Settings.MaxTimeoutMinutes,
		"schedule-min-interval": c.Settings.ScheduleMinInterval,
		"fix-timeout-minutes":   c.Settings.FixTimeoutMinutes,
	} {
		if v != nil && *v < 1 {
			return fmt.Errorf("settings.%s: must be at least 1, got %d", name, *v)
		}
	}
	for _, p := range c.Ignore {
		if !doublestar.ValidatePattern(filepath.ToSlash(p)) {
			return fmt.Errorf("ignore: bad pattern %q", p)
		}
	}
	return nil
}

// Disabled reports whether a rule is turned off.
func (c *Config) Disabled(id string) bool {
	return c != nil && c.disabled[id]
}

// SeverityFor returns the configured severity of a rule, or def.
func (c *Config) SeverityFor(id string, def rules.Severity) rules.Severity {
	if c != nil {
		if s, ok := c.severity[id]; ok {
			return s
		}
	}
	return def
}

// Ignored reports whether a workflow file matches an ignore pattern. The
// pattern is tried against the path as given and, when the config was
// loaded from a file, against the path relative to the config's directory.
func (c *Config) Ignored(path string) bool {
	if c == nil || len(c.Ignore) == 0 {
		return false
	}
	candidates := []string{filepath.ToSlash(filepath.Clean(path))}
	if c.dir != "" {
		if abs, err := filepath.Abs(path); err == nil {
			if dir, err := filepath.Abs(c.dir); err == nil {
				if rel, err := filepath.Rel(dir, abs); err == nil {
					candidates = append(candidates, filepath.ToSlash(rel))
				}
			}
		}
	}
	for _, p := range c.Ignore {
		p = filepath.ToSlash(p)
		for _, cand := range candidates {
			if ok, _ := doublestar.Match(p, cand); ok {
				return true
			}
		}
	}
	return false
}

// SettingsConfig is the settings: block. Pointers tell "unset" from 0.
type SettingsConfig struct {
	MatrixMaxJobs       *int `yaml:"matrix-max-jobs"`
	MaxTimeoutMinutes   *int `yaml:"max-timeout-minutes"`
	ScheduleMinInterval *int `yaml:"schedule-min-interval"`
	FixTimeoutMinutes   *int `yaml:"fix-timeout-minutes"`
}

// RuleSettings returns the rule thresholds: defaults overlaid with the
// config's settings.
func (c *Config) RuleSettings() rules.Settings {
	s := rules.DefaultSettings()
	if c == nil {
		return s
	}
	if v := c.Settings.MatrixMaxJobs; v != nil {
		s.MatrixMaxJobs = *v
	}
	if v := c.Settings.MaxTimeoutMinutes; v != nil {
		s.MaxTimeoutMinutes = *v
	}
	if v := c.Settings.ScheduleMinInterval; v != nil {
		s.ScheduleMinInterval = *v
	}
	if v := c.Settings.FixTimeoutMinutes; v != nil {
		s.FixTimeoutMinutes = *v
	}
	return s
}
