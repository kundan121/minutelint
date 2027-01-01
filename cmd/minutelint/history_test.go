package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// historyServer serves the synthetic fixtures from internal/history.
func historyServer(t *testing.T) *httptest.Server {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(repoRoot, "internal", "history", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/octo/app":
			_, _ = w.Write([]byte(`{"default_branch": "main"}`))
		case r.URL.Path == "/repos/octo/app/actions/runs":
			if r.URL.Query().Get("page") != "1" {
				_, _ = w.Write([]byte(`{"workflow_runs": []}`))
				return
			}
			http.ServeFile(w, r, filepath.Join(dir, "runs.json"))
		case strings.HasSuffix(r.URL.Path, "/jobs"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/repos/octo/app/actions/runs/"), "/jobs")
			http.ServeFile(w, r, filepath.Join(dir, "jobs", id+".json"))
		default:
			http.Error(w, `{"message": "Not Found"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fixedNow(t *testing.T) {
	t.Helper()
	old := now
	now = func() time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = old })
}

func TestHistoryText(t *testing.T) {
	fixedNow(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	srv := historyServer(t)
	code, out, errOut := runCLI(t, "history", "--repo", "octo/app", "--api-url", srv.URL)
	if code != 0 {
		t.Fatalf("code %d, stderr %s", code, errOut)
	}
	want, err := os.ReadFile(filepath.Join(repoRoot, "internal", "history", "testdata", "report.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if out != string(want) {
		t.Errorf("stdout differs from report.txt:\n%s", out)
	}
	if !strings.Contains(errOut, "fetched jobs for 7 of 7 runs") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestHistoryJSONAndFlags(t *testing.T) {
	fixedNow(t)
	srv := historyServer(t)
	code, out, errOut := runCLI(t, "history", "--repo", "octo/app", "--api-url", srv.URL, "--format", "json", "--quiet", "--rates", "linux=0.01")
	if code != 0 || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, `"linux": 0.01`) || !strings.Contains(out, `"minutes": 486`) {
		t.Errorf("stdout:\n%s", out)
	}
	code, _, errOut = runCLI(t, "history", "--repo", "octo/app", "--api-url", srv.URL, "--quiet", "--max-runs", "3")
	if code != 0 || !strings.Contains(errOut, "stopped at 3 runs") || !strings.Contains(errOut, "comes out low") {
		t.Errorf("max-runs: code %d, stderr %q", code, errOut)
	}
}

func TestHistoryErrors(t *testing.T) {
	srv := historyServer(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no repo", []string{"history"}, "--repo"},
		{"bad repo", []string{"history", "--repo", "octo"}, "owner/name"},
		{"bad days", []string{"history", "--repo", "o/r", "--days", "0"}, "--days"},
		{"bad max-runs", []string{"history", "--repo", "o/r", "--max-runs", "0"}, "--max-runs"},
		{"bad format", []string{"history", "--repo", "o/r", "--format", "sarif"}, "--format"},
		{"bad rates", []string{"history", "--repo", "o/r", "--rates", "gpu=1"}, "--rates"},
		{"extra arg", []string{"history", "--repo", "o/r", "extra"}, "unexpected argument"},
		{"bad flag", []string{"history", "--nope"}, "provided but not defined: -nope"},
		{"api 404", []string{"history", "--repo", "nobody/none", "--api-url", srv.URL, "--quiet"}, "404 Not Found"},
	} {
		code, _, errOut := runCLI(t, tc.args...)
		if code != 2 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%s: code %d, stderr %q", tc.name, code, errOut)
		}
	}
	if code, _, errOut := runCLI(t, "history", "-h"); code != 0 || !strings.Contains(errOut, "Usage: minutelint history") {
		t.Errorf("help: code %d", code)
	}
}

func TestHistoryConfig(t *testing.T) {
	fixedNow(t)
	srv := historyServer(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".minutelint.yml"), []byte("settings:\n  fix-timeout-minutes: 60\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	code, out, errOut := runCLI(t, "history", "--repo", "octo/app", "--api-url", srv.URL, "--quiet")
	// The 360-minute job saves 300 minutes with a 60-minute timeout.
	if code != 0 || !strings.Contains(out, "Jobs that ran into the 6-hour cap            1      300") {
		t.Errorf("code %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".minutelint.yml"), []byte("nope: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, "history", "--repo", "octo/app", "--api-url", srv.URL, "--quiet"); code != 2 {
		t.Errorf("bad config: code %d", code)
	}
}
