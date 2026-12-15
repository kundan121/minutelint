package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

const repoRoot = "../.."

func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	code, out, _ := runCLI(t, "-version")
	if code != 0 || !strings.HasPrefix(out, "minutelint ") {
		t.Fatalf("code %d, out %q", code, out)
	}
}

func TestModuleVersion(t *testing.T) {
	for _, c := range []struct{ v, mod, want string }{
		{"dev", "v0.1.0", "0.1.0"},
		{"dev", "v0.1.0-rc2", "0.1.0-rc2"},
		{"dev", "(devel)", "dev"},
		{"dev", "", "dev"},
		{"dev", "v0.1.1-0.20261215083000-70d1697701bf", "dev"},
		{"dev", "v0.1.0+dirty", "dev"},
		{"0.1.0", "v0.2.0", "0.1.0"}, // ldflags win
	} {
		if got := moduleVersion(c.v, c.mod); got != c.want {
			t.Errorf("moduleVersion(%q, %q) = %q, want %q", c.v, c.mod, got, c.want)
		}
	}
}

func TestListRules(t *testing.T) {
	code, out, _ := runCLI(t, "--list-rules")
	if code != 0 || strings.Count(out, "\n") != 10 || !strings.Contains(out, "ML001  missing-timeout") {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
}

func TestHelp(t *testing.T) {
	code, _, errOut := runCLI(t, "-h")
	if code != 0 || !strings.Contains(errOut, "Usage: minutelint") {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
}

func TestExitCodes(t *testing.T) {
	bad := filepath.Join(repoRoot, "testdata", "bad")
	good := filepath.Join(repoRoot, "testdata", "good")
	info := filepath.Join(bad, "ML004.yml")
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"findings", []string{bad}, 1},
		{"clean", []string{good}, 0},
		{"info only, default fail-on warning", []string{info}, 0},
		{"info only, fail-on info", []string{"--fail-on", "info", info}, 1},
		{"fail-on error", []string{"--fail-on=error", bad}, 0},
		{"fail-on none", []string{"--fail-on", "none", bad}, 0},
		{"flags after path", []string{bad, "--fail-on", "none"}, 0},
		{"bad flag", []string{"--nope"}, 2},
		{"bad format", []string{"--format", "xml", bad}, 2},
		{"bad fail-on", []string{"--fail-on", "loud", bad}, 2},
		{"bad color", []string{"--color", "rainbow", bad}, 2},
		{"missing path", []string{filepath.Join(repoRoot, "testdata", "nope")}, 2},
		{"missing config", []string{"--config", "nope.yml", bad}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code, _, errOut := runCLI(t, tc.args...); code != tc.want {
				t.Errorf("exit %d, want %d (stderr %q)", code, tc.want, errOut)
			}
		})
	}
}

func TestConfigFlagAndDiscovery(t *testing.T) {
	dir := t.TempDir()
	wf := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wf, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "bad", "ML001.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wf, "ci.yml"), src, 0o600); err != nil {
		t.Fatal(err)
	}

	if code, _, _ := runCLI(t, dir); code != 1 {
		t.Fatalf("without config: exit %d, want 1", code)
	}

	// .minutelint.yml in the target repo is picked up.
	if err := os.WriteFile(filepath.Join(dir, ".minutelint.yml"), []byte("disable: [ML001]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runCLI(t, dir); code != 0 || !strings.Contains(out, "no findings in 1 file") {
		t.Fatalf("with config: exit %d, out %q", code, out)
	}

	// --config wins over discovery.
	other := filepath.Join(t.TempDir(), "strict.yml")
	if err := os.WriteFile(other, []byte("severity: {ML002: error}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, "--config", other, dir); code != 1 {
		t.Fatalf("with --config: exit %d, want 1", code)
	}

	// A broken config is a usage error.
	if err := os.WriteFile(filepath.Join(dir, ".minutelint.yml"), []byte("disable: [ML999]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI(t, dir); code != 2 || !strings.Contains(errOut, "ML999") {
		t.Fatalf("broken config: exit %d, stderr %q", code, errOut)
	}
}

func TestNoWorkflows(t *testing.T) {
	dir := t.TempDir()
	code, out, errOut := runCLI(t, dir)
	if code != 0 || !strings.Contains(errOut, "no workflow files found") || out != "" {
		t.Fatalf("exit %d, out %q, stderr %q", code, out, errOut)
	}
	// JSON still prints an empty report, since tools parse it.
	code, out, _ = runCLI(t, "--format", "json", dir)
	if code != 0 || !strings.Contains(out, `"findings": []`) {
		t.Fatalf("json: exit %d, out %q", code, out)
	}
}

func TestColorFlag(t *testing.T) {
	bad := filepath.Join(repoRoot, "testdata", "bad", "ML001.yml")
	_, out, _ := runCLI(t, "--color", "always", bad)
	if !strings.Contains(out, "\x1b[") {
		t.Error("--color always printed no colour")
	}
	_, out, _ = runCLI(t, "--color", "auto", bad)
	if strings.Contains(out, "\x1b[") {
		t.Error("--color auto coloured a non-terminal")
	}
}

func TestUseColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if c, err := useColor("auto", os.Stdout); c || err != nil {
		t.Errorf("NO_COLOR: got %v, %v", c, err)
	}
	t.Setenv("NO_COLOR", "")
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if c, err := useColor("auto", f); c || err != nil {
		t.Errorf("regular file: got %v, %v", c, err)
	}
	if c, _ := useColor("never", os.Stdout); c {
		t.Error("never should be false")
	}
}

// TestEndToEnd builds the real binary and runs it on testdata/bad from the
// repo root, comparing the output with golden files.
func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	bin := filepath.Join(t.TempDir(), "minutelint")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	// -buildvcs=false: in a tagged checkout Go would stamp the tag into the
	// binary and the golden files expect "dev".
	build := exec.Command("go", "build", "-buildvcs=false", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	for _, tc := range []struct {
		golden string
		args   []string
		code   int
	}{
		{"bad.txt", []string{"testdata/bad"}, 1},
		{"bad.json", []string{"--format", "json", "testdata/bad"}, 1},
		{"bad.sarif", []string{"--format", "sarif", "testdata/bad"}, 1},
		{"bad.github", []string{"--format", "github", "testdata/bad"}, 1},
		{"good.txt", []string{"testdata/good"}, 0},
		{"good.github", []string{"--format", "github", "testdata/good"}, 0},
		{"ml006.txt", []string{"--fail-on", "info", "testdata/repos/ml006-bad"}, 1},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			cmd := exec.Command(bin, tc.args...)
			cmd.Dir = repoRoot
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			out, err := cmd.Output()
			code := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}

			path := filepath.Join(repoRoot, "testdata", "golden", tc.golden)
			if *update {
				if err := os.WriteFile(path, out, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if !bytes.Equal(out, want) {
				t.Errorf("output differs from %s:\n--- got\n%s\n--- want\n%s", path, out, want)
			}
		})
	}
}
