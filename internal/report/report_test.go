package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

func sample() *lint.Result {
	return &lint.Result{
		Files: []string{"a.yml", "b.yml"},
		Findings: []rules.Finding{
			{RuleID: "ML001", RuleName: "missing-timeout", Severity: rules.SeverityWarning, File: "a.yml", Line: 3, Col: 3, Message: "m1", Why: "w1"},
			{RuleID: "ML000", RuleName: "syntax-error", Severity: rules.SeverityError, File: "b.yml", Line: 1, Col: 1, Message: "m0", Why: "w0"},
			{RuleID: "ML005", RuleName: "expensive-runner", Severity: rules.SeverityInfo, File: "b.yml", Line: 4, Col: 14, Message: "m5", Why: "w5"},
		},
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "text", sample(), Options{}); err != nil {
		t.Fatal(err)
	}
	want := `a.yml:3:3: warning ML001 m1 (missing-timeout)
b.yml:1:1: error ML000 m0 (syntax-error)
b.yml:4:14: info ML005 m5 (expensive-runner)
3 findings in 2 files (1 error, 1 warning, 1 info)
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestTextColor(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, sample(), true); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, code := range []string{ansiRed, ansiYellow, ansiCyan, ansiBold, ansiDim, ansiReset} {
		if !strings.Contains(out, code) {
			t.Errorf("colour output lacks %q", code)
		}
	}
}

func TestSummary(t *testing.T) {
	for _, tc := range []struct {
		res  *lint.Result
		want string
	}{
		{&lint.Result{}, "no findings in 0 files"},
		{&lint.Result{Files: []string{"a"}}, "no findings in 1 file"},
		{&lint.Result{Files: []string{"a"}, Findings: []rules.Finding{{Severity: rules.SeverityWarning}, {Severity: rules.SeverityWarning}}},
			"2 findings in 1 file (2 warnings)"},
		{&lint.Result{Files: []string{"a", "b"}, Findings: []rules.Finding{{Severity: rules.SeverityInfo}}},
			"1 finding in 2 files (1 info)"},
	} {
		if got := Summary(tc.res); got != tc.want {
			t.Errorf("Summary = %q, want %q", got, tc.want)
		}
	}
}

func TestJSON(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "json", sample(), Options{}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Files    []string
		Findings []map[string]any
		Summary  map[string]int
	}
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, b.String())
	}
	if len(got.Files) != 2 || len(got.Findings) != 3 {
		t.Errorf("got %d files, %d findings", len(got.Files), len(got.Findings))
	}
	if got.Findings[0]["severity"] != "warning" || got.Findings[0]["rule_id"] != "ML001" || got.Findings[0]["line"] != float64(3) {
		t.Errorf("finding 0 = %v", got.Findings[0])
	}
	if _, ok := got.Findings[0]["est_minutes_per_month"]; ok {
		t.Error("est_minutes_per_month should be omitted when unknown")
	}
	if got.Summary["errors"] != 1 || got.Summary["warnings"] != 1 || got.Summary["info"] != 1 {
		t.Errorf("summary = %v", got.Summary)
	}
}

func TestJSONEmpty(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, &lint.Result{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"files": []`) || !strings.Contains(b.String(), `"findings": []`) {
		t.Errorf("empty lists should be [] not null:\n%s", b.String())
	}
}

func TestUnknownFormat(t *testing.T) {
	if err := Write(&bytes.Buffer{}, "xml", sample(), Options{}); err == nil {
		t.Error("expected error")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, bytes.ErrTooLarge }

func TestWriteErrors(t *testing.T) {
	if err := Text(failWriter{}, sample(), false); err == nil {
		t.Error("expected a write error")
	}
	if err := Text(failWriter{}, &lint.Result{}, false); err == nil {
		t.Error("expected a write error for the summary")
	}
}
