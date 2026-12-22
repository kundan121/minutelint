package lint

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/config"
	"github.com/kundan121/minutelint/internal/load"
	"github.com/kundan121/minutelint/internal/rules"
)

var root = filepath.Join("..", "..", "testdata")

func ids(fs []rules.Finding) string {
	var out []string
	for _, f := range fs {
		out = append(out, fmt.Sprintf("%s@%d:%d", f.RuleID, f.Line, f.Col))
	}
	return strings.Join(out, " ")
}

// fixture returns the bad or good fixture for a rule. ML006 needs a repo
// around the workflow, so its fixtures live in testdata/repos.
func fixture(id, kind string) string {
	if id == "ML006" {
		return filepath.Join(root, "repos", "ml006-"+kind, ".github", "workflows", "ci.yml")
	}
	return filepath.Join(root, kind, id+".yml")
}

// Each bad fixture triggers its own rule and nothing else; each good
// fixture triggers nothing. This keeps the fixtures honest.
func TestFixtures(t *testing.T) {
	for _, r := range rules.All() {
		t.Run(r.ID(), func(t *testing.T) {
			bad, err := load.ReadFile(fixture(r.ID(), "bad"))
			if err != nil {
				t.Fatal(err)
			}
			got := CheckFile(bad, nil)
			if len(got) == 0 {
				t.Errorf("bad fixture has no findings")
			}
			for _, f := range got {
				if f.RuleID != r.ID() {
					t.Errorf("bad fixture triggers %s too: %s", f.RuleID, f.Message)
				}
			}

			good, err := load.ReadFile(fixture(r.ID(), "good"))
			if err != nil {
				t.Fatal(err)
			}
			if got := CheckFile(good, nil); len(got) > 0 {
				t.Errorf("good fixture has findings: %s", ids(got))
			}
		})
	}
}

func TestRun(t *testing.T) {
	res, err := Run([]string{filepath.Join(root, "bad"), filepath.Join(root, "bad", "ML001.yml")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 9 {
		t.Errorf("files = %v, want 9 (the repeated path counted once)", res.Files)
	}
	want := "ML001@7:3 ML002@4:3 ML003@4:3 ML004@12:15 ML005@8:14 ML007@11:7 ML008@5:13 ML009@13:24 ML010@9:22"
	if got := ids(res.Findings); got != want {
		t.Errorf("findings = %s\nwant       %s", got, want)
	}

	if _, err := Run([]string{filepath.Join(root, "nope")}, nil); err == nil {
		t.Error("expected error for a missing path")
	}
}

func TestRunWithConfig(t *testing.T) {
	// The settings are raised just past each bad fixture, so ML007, ML008
	// and ML010 go quiet. That checks settings reach the rules.
	cfg, err := config.Parse([]byte(`
disable: [ML005, ML009]
severity: {ML001: error}
ignore: ["**/ML003.yml"]
settings:
  matrix-max-jobs: 16
  schedule-min-interval: 5
  max-timeout-minutes: 300
`))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run([]string{filepath.Join(root, "bad")}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ids(res.Findings), "ML001@7:3 ML002@4:3 ML004@12:15"; got != want {
		t.Errorf("findings = %s, want %s", got, want)
	}
	if res.Findings[0].Severity != rules.SeverityError {
		t.Errorf("ML001 severity = %v, want error", res.Findings[0].Severity)
	}
	if len(res.Files) != 8 {
		t.Errorf("files = %v, want 8", res.Files)
	}
}

const ignoreBase = `on: [push, pull_request]
jobs:
  a:%s
    runs-on: macos-latest
    steps:
      - uses: actions/setup-python@v5
`

func TestInlineIgnores(t *testing.T) {
	all := "ML001@3:3 ML002@1:12 ML003@1:6 ML004@6:15 ML005@4:14"
	for _, tc := range []struct {
		name, src, want string
	}{
		{"none", fmt.Sprintf(ignoreBase, ""), all},
		{"same line", fmt.Sprintf(ignoreBase, " # minutelint:ignore ML001"),
			"ML002@1:12 ML003@1:6 ML004@6:15 ML005@4:14"},
		{"same line by name, two rules", fmt.Sprintf(ignoreBase, " # minutelint:ignore missing-timeout, ML004"),
			"ML002@1:12 ML003@1:6 ML004@6:15 ML005@4:14"},
		{"bare ignore covers every rule on the line",
			"on: [push, pull_request] # minutelint:ignore\n" + fmt.Sprintf(ignoreBase, "")[len("on: [push, pull_request]\n"):],
			"ML001@3:3 ML004@6:15 ML005@4:14"},
		{"comment line applies to the next line",
			strings.Replace(fmt.Sprintf(ignoreBase, ""), "    runs-on", "    # minutelint:ignore ML005 we test on macOS on purpose\n    runs-on", 1),
			"ML001@3:3 ML002@1:12 ML003@1:6 ML004@7:15"},
		{"typo ignores nothing", fmt.Sprintf(ignoreBase, " # minutelint:ignore ML01"), all},
		{"ignore-file", "# minutelint:ignore-file ML002 ML003\n" + fmt.Sprintf(ignoreBase, ""),
			"ML001@4:3 ML004@7:15 ML005@5:14"},
		{"ignore-file all", "# minutelint:ignore-file\n" + fmt.Sprintf(ignoreBase, ""), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := load.Parse("wf.yml", []byte(tc.src))
			got := CheckFile(f, nil)
			// Compare in rule order; position order is tested in TestSort.
			if g, w := sortedIDs(got), sortedIDsStr(tc.want); g != w {
				t.Errorf("got  %s\nwant %s", g, w)
			}
		})
	}
}

func sortedIDs(fs []rules.Finding) string {
	return sortedIDsStr(ids(fs))
}

func sortedIDsStr(s string) string {
	parts := strings.Fields(s)
	// Rule IDs are fixed width, so a plain sort orders by rule.
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

func TestSyntaxErrors(t *testing.T) {
	f := load.Parse("broken.yml", []byte("on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: x\n        uses: actions/checkout@v5\n"))
	got := CheckFile(f, nil)
	if len(got) == 0 {
		t.Fatal("expected a syntax finding")
	}
	for _, fd := range got {
		if fd.RuleID != SyntaxRuleID || fd.Severity != rules.SeverityError || fd.Line == 0 {
			t.Errorf("bad syntax finding: %+v", fd)
		}
	}

	f = load.Parse("bad.yml", []byte("on: [push\n"))
	if got := CheckFile(f, nil); len(got) == 0 || got[0].RuleID != SyntaxRuleID {
		t.Errorf("invalid YAML: got %+v", got)
	}
}

func TestSort(t *testing.T) {
	fs := []rules.Finding{
		{File: "b.yml", Line: 1, Col: 1, RuleID: "ML001"},
		{File: "a.yml", Line: 2, Col: 1, RuleID: "ML001"},
		{File: "a.yml", Line: 1, Col: 5, RuleID: "ML002"},
		{File: "a.yml", Line: 1, Col: 5, RuleID: "ML001"},
		{File: "a.yml", Line: 1, Col: 2, RuleID: "ML003"},
	}
	Sort(fs)
	var got []string
	for _, f := range fs {
		got = append(got, fmt.Sprintf("%s:%d:%d:%s", f.File, f.Line, f.Col, f.RuleID))
	}
	want := "a.yml:1:2:ML003 a.yml:1:5:ML001 a.yml:1:5:ML002 a.yml:2:1:ML001 b.yml:1:1:ML001"
	if strings.Join(got, " ") != want {
		t.Errorf("got %s", strings.Join(got, " "))
	}
}

func TestCheckSource(t *testing.T) {
	src := []byte("on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    timeout-minutes: 5\n    steps:\n      - run: make\n")
	for _, tc := range []struct {
		hasDocs bool
		want    string
	}{
		{true, "ML006@1:5"},
		{false, ""},
	} {
		res := CheckSource("workflow.yml", src, tc.hasDocs, nil)
		if got := ids(res.Findings); got != tc.want {
			t.Errorf("hasDocs=%v: got %q, want %q", tc.hasDocs, got, tc.want)
		}
		if len(res.Files) != 1 || res.Files[0] != "workflow.yml" {
			t.Errorf("files = %v", res.Files)
		}
	}
	if got := CheckSource("workflow.yml", []byte("not a workflow"), true, nil); len(got.Findings) == 0 || got.Findings[0].RuleID != SyntaxRuleID {
		t.Errorf("invalid file: %+v", got.Findings)
	}
}
