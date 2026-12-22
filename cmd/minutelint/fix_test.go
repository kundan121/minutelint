package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixRepo makes a temp repo whose only workflow is testdata/fix/both/in.yml.
func fixRepo(t *testing.T) (dir, wf string) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "fix", "both", "in.yml"))
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	wfDir := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wf = filepath.Join(wfDir, "ci.yml")
	if err := os.WriteFile(wf, src, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, wf
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFixDryRun(t *testing.T) {
	dir, wf := fixRepo(t)
	before := readFile(t, wf)
	code, out, errOut := runCLI(t, "fix", "--dry-run", dir)
	if code != 0 {
		t.Fatalf("code %d, stderr %s", code, errOut)
	}
	if readFile(t, wf) != before {
		t.Error("--dry-run changed the file")
	}
	wantDiff := strings.ReplaceAll(readFile(t, filepath.Join(repoRoot, "testdata", "fix", "both", "out.diff")),
		"in.yml", strings.TrimLeft(filepath.ToSlash(wf), "/"))
	if out != wantDiff {
		t.Errorf("diff:\n%s\nwant:\n%s", out, wantDiff)
	}
	if !strings.Contains(errOut, "would fix 3 findings in 1 file") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestFixWrites(t *testing.T) {
	dir, wf := fixRepo(t)
	code, out, errOut := runCLI(t, "fix", dir)
	if code != 0 {
		t.Fatalf("code %d, stderr %s", code, errOut)
	}
	want := readFile(t, filepath.Join(repoRoot, "testdata", "fix", "both", "out.yml"))
	if got := readFile(t, wf); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	if strings.Count(out, "\n") != 3 || !strings.Contains(out, `ML001 added timeout-minutes: 30 to job "build"`) ||
		!strings.Contains(out, "ML002 added a concurrency block") {
		t.Errorf("stdout:\n%s", out)
	}
	if st, err := os.Stat(wf); err != nil || (os.PathSeparator == '/' && st.Mode().Perm() != 0o644) {
		t.Errorf("mode changed: %v %v", st.Mode(), err)
	}

	// Lint is now clean of ML001/ML002, and fixing again does nothing.
	_, lintOut, _ := runCLI(t, "--format", "json", dir)
	if strings.Contains(lintOut, `"ML001"`) || strings.Contains(lintOut, `"ML002"`) {
		t.Errorf("still has findings:\n%s", lintOut)
	}
	code, out, errOut = runCLI(t, "fix", dir)
	if code != 0 || out != "" || !strings.Contains(errOut, "fixed 0 findings in 0 files") {
		t.Errorf("second run: code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestFixTimeoutValue(t *testing.T) {
	dir, wf := fixRepo(t)
	if code, _, errOut := runCLI(t, "fix", "--timeout-minutes", "45", dir); code != 0 {
		t.Fatalf("code %d, %s", code, errOut)
	}
	if !strings.Contains(readFile(t, wf), "timeout-minutes: 45\n") {
		t.Error("flag value not used")
	}

	dir, wf = fixRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".minutelint.yml"), []byte("settings:\n  fix-timeout-minutes: 20\ndisable: [ML002]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI(t, "fix", dir); code != 0 {
		t.Fatalf("code %d, %s", code, errOut)
	}
	got := readFile(t, wf)
	if !strings.Contains(got, "timeout-minutes: 20\n") || strings.Contains(got, "concurrency") {
		t.Errorf("config not used:\n%s", got)
	}
}

func TestFixSkipsAndErrors(t *testing.T) {
	code, _, errOut := runCLI(t, "fix", filepath.Join(repoRoot, "testdata", "fix", "ml002-false", "in.yml"), "--dry-run")
	// An explicit cancel-in-progress: false is a choice: no finding, no fix.
	if code != 0 || !strings.Contains(errOut, "would fix 0 findings") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}

	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.yml")
	if err := os.WriteFile(broken, []byte("on: push\njobs:\n  t:\n    runs-on: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, "fix", broken); code != 0 {
		// A file with only ML000 findings has nothing fixable.
		t.Errorf("code %d", code)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"bad flag", []string{"fix", "--nope"}},
		{"negative timeout", []string{"fix", "--timeout-minutes", "-1", dir}},
		{"bad config", []string{"fix", "--config", filepath.Join(dir, "missing.yml"), dir}},
		{"missing path", []string{"fix", filepath.Join(dir, "nope")}},
	} {
		if code, _, _ := runCLI(t, tc.args...); code != 2 {
			t.Errorf("%s: code %d, want 2", tc.name, code)
		}
	}
	if code, _, errOut := runCLI(t, "fix", "-h"); code != 0 || !strings.Contains(errOut, "Usage: minutelint fix") {
		t.Errorf("help: code %d", code)
	}
	if code, _, errOut := runCLI(t, "fix", t.TempDir()); code != 0 || !strings.Contains(errOut, "no workflow files") {
		t.Errorf("empty dir: code %d, %q", code, errOut)
	}
}
