package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/rules"
)

func TestParse(t *testing.T) {
	c, err := Parse([]byte(`
disable: [ML005, no-dependency-cache]
severity:
  missing-timeout: error
  ML003: info
ignore:
  - .github/workflows/legacy-*.yml
  - "**/generated/*.yml"
`))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Disabled("ML005") || !c.Disabled("ML004") || c.Disabled("ML001") {
		t.Errorf("disabled = %v", c.disabled)
	}
	if got := c.SeverityFor("ML001", rules.SeverityWarning); got != rules.SeverityError {
		t.Errorf("ML001 severity = %v", got)
	}
	if got := c.SeverityFor("ML003", rules.SeverityWarning); got != rules.SeverityInfo {
		t.Errorf("ML003 severity = %v", got)
	}
	if got := c.SeverityFor("ML002", rules.SeverityWarning); got != rules.SeverityWarning {
		t.Errorf("ML002 severity = %v, want default", got)
	}
	for path, want := range map[string]bool{
		".github/workflows/legacy-build.yml": true,
		".github/workflows/ci.yml":           false,
		"a/b/generated/x.yml":                true,
		"generated/x.yml":                    true,
	} {
		if got := c.Ignored(path); got != want {
			t.Errorf("Ignored(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestParseEmpty(t *testing.T) {
	c, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Disabled("ML001") || c.Ignored("x.yml") {
		t.Error("empty config should change nothing")
	}
}

func TestNilConfig(t *testing.T) {
	var c *Config
	if c.Disabled("ML001") || c.Ignored("x.yml") || c.SeverityFor("ML001", rules.SeverityInfo) != rules.SeverityInfo {
		t.Error("nil config should behave like defaults")
	}
}

func TestParseErrors(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"disable: [ML999]", `unknown rule "ML999"`},
		{"severity: {ML999: info}", `unknown rule "ML999"`},
		{"severity: {ML001: loud}", `unknown severity "loud"`},
		{"severity: {ML001: none}", "use disable"},
		{"ignore: ['[']", "bad pattern"},
		{"disabled: [ML001]", "field disabled not found"},
		{"disable: ML001", "cannot unmarshal"},
	} {
		_, err := Parse([]byte(tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Parse(%q) error = %v, want it to contain %q", tc.yaml, err, tc.want)
		}
	}
}

func TestFindAndLoad(t *testing.T) {
	dir := t.TempDir()
	if _, ok := Find(dir); ok {
		t.Fatal("found a config in an empty dir")
	}
	p := filepath.Join(dir, ".minutelint.yaml")
	if err := os.WriteFile(p, []byte("ignore: ['wf/skip.yml']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, ok := Find(dir)
	if !ok || got != p {
		t.Fatalf("Find = %q, %v", got, ok)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	// Patterns also match relative to the config file's directory.
	if !c.Ignored(filepath.Join(dir, "wf", "skip.yml")) {
		t.Error("expected path relative to config dir to be ignored")
	}

	bad := filepath.Join(dir, "bad.yml")
	if err := os.WriteFile(bad, []byte("disable: [nope]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil || !strings.Contains(err.Error(), "bad.yml") {
		t.Errorf("Load(bad) error = %v, want it to name the file", err)
	}
	if _, err := Load(filepath.Join(dir, "missing.yml")); err == nil {
		t.Error("expected error for a missing file")
	}
}

func TestSettings(t *testing.T) {
	c, err := Parse([]byte("settings:\n  matrix-max-jobs: 20\n  schedule-min-interval: 30\n  fix-timeout-minutes: 45\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.RuleSettings()
	def := rules.DefaultSettings()
	if s.MatrixMaxJobs != 20 || s.ScheduleMinInterval != 30 || s.FixTimeoutMinutes != 45 || s.MaxTimeoutMinutes != def.MaxTimeoutMinutes {
		t.Errorf("settings = %+v", s)
	}
	c, err = Parse([]byte("settings:\n  max-timeout-minutes: 240\n"))
	if err != nil || c.RuleSettings().MaxTimeoutMinutes != 240 {
		t.Errorf("max-timeout-minutes: %+v, %v", c, err)
	}
	var nilCfg *Config
	if nilCfg.RuleSettings() != def {
		t.Error("nil config should give default settings")
	}
	for _, bad := range []string{
		"settings:\n  matrix-max-jobs: 0\n",
		"settings:\n  max-timeout-minutes: -5\n",
		"settings:\n  matrix-max-job: 3\n",
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%q) should fail", bad)
		}
	}
}
