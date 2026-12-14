package fix

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/config"
	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/load"
	"github.com/kundan121/minutelint/internal/rules"
)

var update = flag.Bool("update", false, "rewrite golden files")

const caseDir = "../../testdata/fix"

func fixBytes(t *testing.T, name string, src []byte) (*Result, error) {
	t.Helper()
	f := load.Parse(name, src)
	return File(f, lint.CheckFile(f, &config.Config{}), Options{TimeoutMinutes: 30})
}

func ruleIDs(fs []rules.Finding) map[string]int {
	m := map[string]int{}
	for _, f := range fs {
		m[f.RuleID]++
	}
	return m
}

// isSubsequence reports whether every line of a appears in b, in order.
func isSubsequence(a, b []string) bool {
	j := 0
	for _, l := range a {
		for j < len(b) && b[j] != l {
			j++
		}
		if j == len(b) {
			return false
		}
		j++
	}
	return true
}

// TestGolden fixes testdata/fix/<case>/in.yml and compares the result with
// out.yml and the dry-run diff with out.diff.
func TestGolden(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join(caseDir, "*", "in.yml"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no cases: %v", err)
	}
	for _, in := range dirs {
		dir := filepath.Dir(in)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			src, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			res, err := fixBytes(t, "in.yml", src)
			if err != nil {
				t.Fatal(err)
			}
			diff := Diff("in.yml", res.Old, res.New)
			for file, got := range map[string][]byte{"out.yml": res.New, "out.diff": []byte(diff)} {
				path := filepath.Join(dir, file)
				if *update {
					if err := os.WriteFile(path, got, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("%v (run with -update)", err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", file, got, want)
				}
			}

			// Every fix that was applied must make its finding go away,
			// and nothing new may show up.
			before := ruleIDs(lint.CheckFile(load.Parse("in.yml", res.Old), &config.Config{}))
			after := ruleIDs(lint.CheckFile(load.Parse("out.yml", res.New), &config.Config{}))
			fixed := map[string]int{}
			for _, c := range res.Changes {
				fixed[c.RuleID]++
			}
			for id, n := range after {
				if n != before[id]-fixed[id] {
					t.Errorf("%s: %d findings before, %d fixed, %d after", id, before[id], fixed[id], n)
				}
			}
			for id, n := range fixed {
				if after[id] != before[id]-n {
					t.Errorf("%s: %d findings before, %d fixed, %d after", id, before[id], n, after[id])
				}
			}

			// Comments and formatting: apart from the one-line concurrency
			// rewrite, every original line is still there, in order.
			if !strings.Contains(filepath.Base(dir), "scalar") &&
				!isSubsequence(splitLines(res.Old).l, splitLines(res.New).l) {
				t.Error("original lines were changed, not just added to")
			}

			// Fixing again changes nothing.
			again, err := fixBytes(t, "out.yml", res.New)
			if err != nil {
				t.Fatal(err)
			}
			if again.Changed() {
				t.Errorf("second run changed the file again: %+v", again.Changes)
			}
		})
	}
}

// TestCRLF checks that a CRLF file stays CRLF and gets the same fixes.
func TestCRLF(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(caseDir, "both", "in.yml"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(caseDir, "both", "out.yml"))
	if err != nil {
		t.Fatal(err)
	}
	crlf := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n")) }
	res, err := fixBytes(t, "in.yml", crlf(src))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(res.New, crlf(want)) {
		t.Errorf("got:\n%q\nwant:\n%q", res.New, crlf(want))
	}
}

func TestSkips(t *testing.T) {
	for name, tc := range map[string]struct {
		src, reason string
	}{
		"flow job":          {"on: push\njobs:\n  b: {runs-on: x, steps: [{run: make}]}\n", "isn't a block mapping"},
		"cancel false":      {"on: pull_request\nconcurrency:\n  group: g\n  cancel-in-progress: false\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "on purpose"},
		"flow concurrency":  {"on: pull_request\nconcurrency: {group: g}\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
		"block scalar last": {"on: pull_request\nconcurrency:\n  group: >-\n    g\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := fixBytes(t, "x.yml", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if res.Changed() || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, tc.reason) {
				t.Errorf("changes %+v, skipped %+v", res.Changes, res.Skipped)
			}
			if !bytes.Equal(res.New, res.Old) {
				t.Error("file changed")
			}
		})
	}
}

func TestNothingToFix(t *testing.T) {
	src := []byte("on: push\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n")
	res, err := fixBytes(t, "x.yml", src)
	if err != nil || res.Changed() || len(res.Skipped) != 0 {
		t.Errorf("err %v, result %+v", err, res)
	}
	// Findings for other rules, or turned off, are not touched.
	f := load.Parse("x.yml", []byte("on: push\njobs:\n  t:\n    runs-on: x\n    steps:\n      - run: make\n"))
	res, err = File(f, []rules.Finding{{RuleID: "ML001", Line: 3, Severity: rules.SeverityNone}, {RuleID: "ML005", Line: 3, Severity: rules.SeverityInfo}}, Options{TimeoutMinutes: 30})
	if err != nil || res.Changed() {
		t.Errorf("err %v, changes %+v", err, res.Changes)
	}
}

func TestUnparseable(t *testing.T) {
	f := load.Parse("x.yml", []byte("on: push\njobs:\n  t: [\n"))
	_, err := File(f, []rules.Finding{{RuleID: "ML001", Line: 3, Severity: rules.SeverityWarning}}, Options{TimeoutMinutes: 30})
	if err == nil {
		t.Error("expected an error for a file that doesn't parse")
	}
}

func TestDiffEqual(t *testing.T) {
	if d := Diff("a", []byte("x\n"), []byte("x\n")); d != "" {
		t.Errorf("got %q", d)
	}
}

// TestDiffMatchesDiffU compares Diff with GNU diff -u when it's installed
// (it is in the dev image), on inputs with several hunks.
func TestDiffMatchesDiffU(t *testing.T) {
	bin, err := exec.LookPath("diff")
	if err != nil {
		t.Skip("diff not installed")
	}
	var a, b []string
	for i := 1; i <= 40; i++ {
		l := "line " + strings.Repeat("x", i%7)
		a = append(a, l)
		switch i {
		case 2, 20, 25:
			b = append(b, l, "added after "+l)
		case 33:
			b = append(b, "changed "+l)
		default:
			b = append(b, l)
		}
	}
	b = append([]string{"new first"}, b...)
	before := []byte(strings.Join(a, "\n") + "\n")
	after := []byte(strings.Join(b, "\n") + "\n")
	dir := t.TempDir()
	pa, pb := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(pa, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pb, after, 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command(bin, "-u", pa, pb).Output() // exits 1 on differences
	hunks := func(s string) string { _, h, _ := strings.Cut(s, "@@"); return h }
	if got, want := hunks(Diff("a", before, after)), hunks(string(out)); got != want {
		t.Errorf("got:\n%s\nwant (diff -u):\n%s", got, want)
	}
}
