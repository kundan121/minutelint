package report

import (
	"bytes"
	"testing"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

func TestGitHub(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "github", sample(), Options{}); err != nil {
		t.Fatal(err)
	}
	want := `::warning file=a.yml,line=3,col=3,title=ML001 missing-timeout::m1%0Aw1
::error file=b.yml,line=1,col=1,title=ML000 syntax-error::m0%0Aw0
::notice file=b.yml,line=4,col=14,title=ML005 expensive-runner::m5%0Aw5
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestGitHubEscaping(t *testing.T) {
	res := &lint.Result{Findings: []rules.Finding{{
		RuleID: "ML001", RuleName: "missing-timeout", Severity: rules.SeverityWarning,
		File: "odd,dir/a:b%.yml", Message: "100% sure: a, b\r\nnext",
	}}}
	var b bytes.Buffer
	if err := GitHub(&b, res); err != nil {
		t.Fatal(err)
	}
	want := "::warning file=odd%2Cdir/a%3Ab%25.yml,title=ML001 missing-timeout::100%25 sure: a, b%0D%0Anext\n"
	if b.String() != want {
		t.Errorf("got  %q\nwant %q", b.String(), want)
	}
}

func TestGitHubEmpty(t *testing.T) {
	var b bytes.Buffer
	if err := GitHub(&b, &lint.Result{Files: []string{"a.yml"}}); err != nil {
		t.Fatal(err)
	}
	if b.Len() != 0 {
		t.Errorf("want no output, got %q", b.String())
	}
}

func TestGitHubWriteError(t *testing.T) {
	if err := GitHub(failWriter{}, sample()); err == nil {
		t.Error("expected a write error")
	}
}
