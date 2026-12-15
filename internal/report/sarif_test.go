package report

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/kundan121/minutelint/internal/config"
	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

// sarifValidator compiles the SARIF 2.1.0 schema from OASIS (errata 01),
// kept unmodified in testdata so the check runs offline.
func sarifValidator(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("testdata/sarif-schema-2.1.0.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(sarifSchema, doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile(sarifSchema)
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

func validateSARIF(t *testing.T, sch *jsonschema.Schema, out []byte) {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("SARIF fails the 2.1.0 schema: %v\n%s", err, out)
	}
}

// testdataBad lints the repo's testdata/bad fixtures, so the schema check
// covers every rule's real output, not just hand-made findings.
func testdataBad(t *testing.T) *lint.Result {
	t.Helper()
	res, err := lint.Run([]string{"../../testdata/bad"}, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) == 0 {
		t.Fatal("no findings in testdata/bad")
	}
	return res
}

func TestSARIFSchema(t *testing.T) {
	sch := sarifValidator(t)
	est := 42.5
	withEst := sample()
	withEst.Findings[0].EstMinutesPerMonth = &est
	for name, res := range map[string]*lint.Result{
		"sample":        sample(),
		"estimate":      withEst,
		"empty":         {},
		"testdata/bad":  testdataBad(t),
		"no position":   {Files: []string{"x.yml"}, Findings: []rules.Finding{{RuleID: "ML000", RuleName: "syntax-error", Severity: rules.SeverityError, File: "x.yml", Message: "unreadable"}}},
		"absolute path": {Files: []string{"/w/a b.yml"}, Findings: []rules.Finding{{RuleID: "ML001", RuleName: "missing-timeout", Severity: rules.SeverityWarning, File: "/w/a b.yml", Line: 1, Col: 1, Message: "m"}}},
	} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			if err := Write(&b, "sarif", res, Options{Version: "1.2.3"}); err != nil {
				t.Fatal(err)
			}
			validateSARIF(t, sch, b.Bytes())
		})
	}
}

// Makes sure the validator isn't a no-op: SARIF has no "info" level, and a
// result needs a message.
func TestSARIFSchemaRejects(t *testing.T) {
	sch := sarifValidator(t)
	for name, doc := range map[string]string{
		"info level": `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"x"}},"results":[{"level":"info","message":{"text":"m"}}]}]}`,
		"no message": `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"x"}},"results":[{"ruleId":"a"}]}]}`,
		"no driver":  `{"version":"2.1.0","runs":[{"tool":{}}]}`,
		"bad uri":    `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"x","informationUri":"not a uri"}}}]}`,
	} {
		inst, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
		if err != nil {
			t.Fatal(err)
		}
		if sch.Validate(inst) == nil {
			t.Errorf("%s: schema accepted it", name)
		}
	}
}

// The schema allows a lot. These are the parts GitHub code scanning relies
// on: rule IDs that resolve, a level, and a location with a line.
func TestSARIFContent(t *testing.T) {
	var b bytes.Buffer
	if err := SARIF(&b, sample(), "1.2.3"); err != nil {
		t.Fatal(err)
	}
	var log sarifLog
	if err := json.Unmarshal(b.Bytes(), &log); err != nil {
		t.Fatal(err)
	}
	if log.Version != "2.1.0" || len(log.Runs) != 1 {
		t.Fatalf("version %q, %d runs", log.Version, len(log.Runs))
	}
	run := log.Runs[0]
	d := run.Tool.Driver
	if d.Name != "minutelint" || d.Version != "1.2.3" {
		t.Errorf("driver = %s %s", d.Name, d.Version)
	}
	if len(d.Rules) != len(rules.All())+1 || d.Rules[0].ID != "ML000" {
		t.Errorf("got %d rules, first %s", len(d.Rules), d.Rules[0].ID)
	}
	for _, r := range d.Rules[1:] {
		if r.HelpURI != ruleDocURI+r.ID+".md" || r.ShortDescription.Text == "" {
			t.Errorf("rule %s: help %q, description %q", r.ID, r.HelpURI, r.ShortDescription.Text)
		}
	}
	wantLevels := []string{"warning", "error", "note"}
	if len(run.Results) != 3 {
		t.Fatalf("got %d results", len(run.Results))
	}
	for i, r := range run.Results {
		if d.Rules[r.RuleIndex].ID != r.RuleID {
			t.Errorf("result %d: ruleIndex %d is %s, not %s", i, r.RuleIndex, d.Rules[r.RuleIndex].ID, r.RuleID)
		}
		if r.Level != wantLevels[i] {
			t.Errorf("result %d: level %s, want %s", i, r.Level, wantLevels[i])
		}
	}
	first := run.Results[0]
	if first.Message.Text != "m1\n\nw1" {
		t.Errorf("message = %q", first.Message.Text)
	}
	loc := first.Locations[0].PhysicalLocation
	if loc.ArtifactLocation.URI != "a.yml" || loc.Region == nil || loc.Region.StartLine != 3 || loc.Region.StartColumn != 3 {
		t.Errorf("location = %+v %+v", loc.ArtifactLocation, loc.Region)
	}
}

func TestSARIFUnknownRule(t *testing.T) {
	res := &lint.Result{Findings: []rules.Finding{{RuleID: "ML999", RuleName: "made-up", Severity: rules.SeverityInfo, File: "a.yml", Line: 1, Message: "m"}}}
	var b bytes.Buffer
	if err := SARIF(&b, res, ""); err != nil {
		t.Fatal(err)
	}
	var log sarifLog
	if err := json.Unmarshal(b.Bytes(), &log); err != nil {
		t.Fatal(err)
	}
	d := log.Runs[0].Tool.Driver
	r := log.Runs[0].Results[0]
	if d.Rules[r.RuleIndex].ID != "ML999" || d.Version != "" {
		t.Errorf("rule %s, version %q", d.Rules[r.RuleIndex].ID, d.Version)
	}
	validateSARIF(t, sarifValidator(t), b.Bytes())
}

func TestSARIFURI(t *testing.T) {
	for in, want := range map[string]string{
		".github/workflows/ci.yml":   ".github/workflows/ci.yml",
		"./testdata/bad/ML001.yml":   "testdata/bad/ML001.yml",
		"dir with space/a.yml":       "dir%20with%20space/a.yml",
		"/home/u/repo/.github/a.yml": "file:///home/u/repo/.github/a.yml",
	} {
		if got := sarifURI(in); got != want {
			t.Errorf("sarifURI(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSARIFEmptyResults(t *testing.T) {
	var b bytes.Buffer
	if err := SARIF(&b, &lint.Result{}, ""); err != nil {
		t.Fatal(err)
	}
	// "results": null would fail the schema; a clean run is an empty array.
	if !strings.Contains(b.String(), `"results": []`) {
		t.Errorf("want an empty results array:\n%s", b.String())
	}
}
