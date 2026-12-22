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
		"flow concurrency":  {"on: pull_request\nconcurrency: {group: g}\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
		"block scalar last": {"on: pull_request\nconcurrency:\n  group: >-\n    g\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
		"multi-line quoted": {"on: pull_request\nconcurrency:\n  group: \"ci-${{ github.workflow }}-\n    ${{ github.ref }}\"\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
		"multi-line plain":  {"on: pull_request\nconcurrency:\n  group: ci-${{ github.workflow }}-\n    ${{ github.ref }}\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
		"multi-line scalar": {"on: pull_request\nconcurrency: \"ci-${{ github.workflow }}-\n  ${{ github.ref }}\"\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n", "unusual concurrency layout"},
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

func TestDiffAbsolutePath(t *testing.T) {
	d := Diff("/tmp/w.yml", []byte("x\n"), []byte("y\n"))
	if !strings.HasPrefix(d, "--- a/tmp/w.yml\n+++ b/tmp/w.yml\n") {
		t.Errorf("got %q", d)
	}
}

// TestDiffMatchesDiffU compares Diff with GNU diff -u when it's installed
// (it is in the dev image), on inputs with several hunks, with and without
// a newline at the end of either file.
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
		case 2, 20, 25, 39:
			b = append(b, l, "added after "+l)
		case 33:
			b = append(b, "changed "+l)
		default:
			b = append(b, l)
		}
	}
	b = append([]string{"new first"}, b...)
	nl := map[bool]string{true: "\n", false: ""}
	for _, endA := range []bool{true, false} {
		for _, endB := range []bool{true, false} {
			before := []byte(strings.Join(a, "\n") + nl[endA])
			after := []byte(strings.Join(b, "\n") + nl[endB])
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
				t.Errorf("newline at end a=%v b=%v\ngot:\n%s\nwant (diff -u):\n%s", endA, endB, got, want)
			}
		}
	}
}

// TestVerify feeds verify the output an earlier version produced for a
// multi-line quoted group: the new line landed inside the string. It parses,
// but the group changed and cancel-in-progress isn't really there.
func TestVerify(t *testing.T) {
	old := "on: pull_request\nconcurrency:\n  group: \"ci-${{ github.workflow }}-\n    ${{ github.ref }}\"\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n"
	bad := "on: pull_request\nconcurrency:\n  group: \"ci-${{ github.workflow }}-\n  cancel-in-progress: true\n    ${{ github.ref }}\"\njobs:\n  t:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n"
	if err := verify([]byte(old), []byte(bad), nil, true); err == nil {
		t.Error("verify accepted a fix that changed the group")
	}
	good := strings.Replace(old, "jobs:", "  cancel-in-progress: true\njobs:", 1)
	if err := verify([]byte(old), []byte(good), nil, true); err != nil {
		t.Errorf("verify rejected a good fix: %v", err)
	}
	// Something else changing is caught too.
	other := strings.Replace(good, "runs-on: x", "runs-on: y", 1)
	if err := verify([]byte(old), []byte(other), nil, true); err == nil {
		t.Error("verify missed a changed runs-on")
	}
	// ML001: the job must really have timeout-minutes afterwards.
	noTO := strings.Replace(old, "    timeout-minutes: 5\n", "", 1)
	withTO := strings.Replace(noTO, "    steps:", "    timeout-minutes: 30\n    steps:", 1)
	if err := verify([]byte(noTO), []byte(withTO), []string{"t"}, false); err != nil {
		t.Errorf("verify rejected a good ML001 fix: %v", err)
	}
	if err := verify([]byte(noTO), []byte(noTO), []string{"t"}, false); err == nil {
		t.Error("verify accepted a missing timeout-minutes")
	}
}

func TestFixLeavesOptOutJobAlone(t *testing.T) {
	src := []byte("on: pull_request\njobs:\n  deploy:\n    runs-on: x\n    timeout-minutes: 5\n    concurrency:\n      group: d\n      cancel-in-progress: false\n    steps:\n      - run: make\n  test:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n")
	res, err := fixBytes(t, "x.yml", src)
	if err != nil || res.Changed() || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "doesn't cancel") {
		t.Errorf("err %v, result %+v", err, res)
	}
}

func TestFixLeavesScalarJobGroupAlone(t *testing.T) {
	src := []byte("on: pull_request\njobs:\n  deploy:\n    runs-on: x\n    timeout-minutes: 5\n    concurrency: production\n    steps:\n      - run: make\n  test:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n")
	res, err := fixBytes(t, "x.yml", src)
	if err != nil || res.Changed() || len(res.Skipped) != 1 {
		t.Errorf("err %v, result %+v", err, res)
	}
}

func TestFixLeavesQueuedJobAlone(t *testing.T) {
	src := []byte("on: pull_request\njobs:\n  deploy:\n    runs-on: x\n    timeout-minutes: 5\n    concurrency:\n      group: d\n      queue: max\n      cancel-in-progress: ${{ false }}\n    steps:\n      - run: make\n  test:\n    runs-on: x\n    timeout-minutes: 5\n    steps:\n      - run: make\n")
	res, err := fixBytes(t, "x.yml", src)
	if err != nil || res.Changed() || len(res.Skipped) != 1 {
		t.Errorf("err %v, result %+v", err, res)
	}
}
