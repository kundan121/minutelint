package history

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite golden files")

var (
	until = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	since = until.Add(-30 * 24 * time.Hour)
)

// fixtureServer serves testdata/runs.json and testdata/jobs/<run>.json the
// way the GitHub API does, and checks the requests look right.
func fixtureServer(t *testing.T, token string) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if got := r.Header.Get("Authorization"); got != "" && got != "Bearer "+token || token != "" && got == "" {
			t.Errorf("Authorization = %q", got)
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "minutelint") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if r.Method != http.MethodGet {
			t.Errorf("method %s: history must only read", r.Method)
		}
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/repos/octo/app/actions/runs":
			if q.Get("created") != ">=2026-11-15" || q.Get("per_page") != "100" {
				t.Errorf("runs query = %v", q)
			}
			if q.Get("page") != "1" {
				_, _ = w.Write([]byte(`{"total_count": 8, "workflow_runs": []}`))
				return
			}
			http.ServeFile(w, r, "testdata/runs.json")
		case strings.HasPrefix(r.URL.Path, "/repos/octo/app/actions/runs/") && strings.HasSuffix(r.URL.Path, "/jobs"):
			if q.Get("filter") != "all" {
				t.Errorf("jobs query = %v; want filter=all to see earlier attempts", q)
			}
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/repos/octo/app/actions/runs/"), "/jobs")
			http.ServeFile(w, r, filepath.Join("testdata", "jobs", id+".json"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func collectFixture(t *testing.T) *Report {
	t.Helper()
	srv, calls := fixtureServer(t, "t0ken")
	c := &Client{BaseURL: srv.URL, Token: "t0ken", UserAgent: "minutelint/test"}
	var progressed int
	runs, jobs, err := Collect(context.Background(), c, "octo", "app", since, 1000, func(done, total int) {
		progressed = done
		if total != 7 {
			t.Errorf("total = %d, want 7 completed runs", total)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if runs[0].HeadRepository != (RepoRef{ID: 1, FullName: "octo/app"}) {
		t.Errorf("head_repository = %+v", runs[0].HeadRepository)
	}
	// 1 page of runs + 7 job lists (the in-progress run is skipped).
	if *calls != 8 || c.Requests != 8 || progressed != 7 {
		t.Errorf("calls %d, requests %d, progress %d", *calls, c.Requests, progressed)
	}
	return Analyze(runs, jobs, Options{Repo: "octo/app", Since: since, Until: until, FixTimeoutMinutes: 30})
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// TestAnalyzeFixture checks the numbers worked out by hand for the
// synthetic fixture. See the comments for where each comes from.
func TestAnalyzeFixture(t *testing.T) {
	r := collectFixture(t)
	if r.Runs != 7 || r.Incomplete != 1 || r.Jobs != 15 {
		t.Errorf("runs %d, incomplete %d, jobs %d", r.Runs, r.Incomplete, r.Jobs)
	}
	// CI 22+21+19+5+13, Release 30+10+5, Nightly 360+1 (self-hosted).
	if r.Minutes != 486 {
		t.Errorf("minutes = %d, want 486", r.Minutes)
	}
	// Linux 445 x 0.006 + macOS 30 x 0.062 + Windows 10 x 0.010.
	if !near(r.Cost, 445*0.006+30*0.062+10*0.010) {
		t.Errorf("cost = %v", r.Cost)
	}
	if r.GuessedJobs != 1 {
		t.Errorf("guessed = %d, want 1 (ubuntu-latest-16-cores)", r.GuessedJobs)
	}
	if r.Workflows[0].Name != "Nightly" || r.Workflows[0].Minutes != 361 || r.Workflows[0].Runs != 1 {
		t.Errorf("top workflow = %+v", r.Workflows[0])
	}
	want := map[string]struct {
		count, minutes int
		cost           float64
	}{
		WasteSuperseded: {1, 9, 9 * 0.006},     // run 101's test job after run 102 started (10:10-10:19)
		WasteTimeout:    {1, 330, 330 * 0.006}, // the 360-minute soak job, minus the 30 fix would set
		WasteDuplicate:  {1, 19, 19 * 0.006},   // push run 103 of the commit PR run 102 also tested
		WasteRerun:      {1, 7, 7 * 0.006},     // attempt 1 of run 105
		WasteCancelled:  {1, 5, 5 * 0.006},     // run 104
	}
	for _, b := range r.Waste {
		w := want[b.Key]
		if b.Count != w.count || b.Minutes != w.minutes || !near(b.Cost, w.cost) {
			t.Errorf("%s = %d / %d min / %v, want %d / %d / %v", b.Key, b.Count, b.Minutes, b.Cost, w.count, w.minutes, w.cost)
		}
	}
	s := r.MonthlySave
	if strings.Join(s.Rules, ",") != "ML002,ML001,ML003" || s.Minutes != 358 || !near(s.Cost, 358*0.006) {
		t.Errorf("saving = %+v", s)
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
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
		t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestTextGolden(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, collectFixture(t)); err != nil {
		t.Fatal(err)
	}
	golden(t, "report.txt", b.Bytes())
}

func TestJSONGolden(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, collectFixture(t)); err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	golden(t, "report.json", b.Bytes())
}

func TestEmpty(t *testing.T) {
	r := Analyze(nil, nil, Options{Repo: "o/r", Since: since, Until: until})
	var b bytes.Buffer
	if err := Text(&b, r); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "0 runs, 0 jobs, 0 billable minutes, about $0.00") ||
		!strings.Contains(out, "Nothing here that ML001, ML002 or ML003 would have saved.") {
		t.Errorf("got:\n%s", out)
	}
	b.Reset()
	if err := JSON(&b, r); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"workflows": []`, `"waste": [`, `"rules": []`} {
		if !strings.Contains(b.String(), k) {
			t.Errorf("JSON lacks %s:\n%s", k, b.String())
		}
	}
}

func TestScaledSaving(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ts := func(m int) *time.Time { x := start.Add(time.Duration(m) * time.Minute); return &x }
	runs := []Run{{ID: 1, Name: "N", WorkflowID: 1, Event: "schedule", Status: "completed", Conclusion: "failure", RunAttempt: 1, CreatedAt: start}}
	jobs := map[int64][]Job{1: {{Name: "soak", Conclusion: "cancelled", StartedAt: ts(0), CompletedAt: ts(360), Labels: []string{"ubuntu-24.04"}, RunAttempt: 1}}}
	r := Analyze(runs, jobs, Options{Since: until.Add(-10 * 24 * time.Hour), Until: until, FixTimeoutMinutes: 30})
	if r.MonthlySave.Minutes != 990 { // 330 in 10 days -> 990 in 30
		t.Errorf("monthly = %d, want 990", r.MonthlySave.Minutes)
	}
	var b bytes.Buffer
	if err := Text(&b, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "(scaled from 10 days)") {
		t.Errorf("got:\n%s", b.String())
	}
}

// Helpers for small in-code fixtures. Times are minutes after base.
var base = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func at(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }

type fx struct {
	runs []Run
	jobs map[int64][]Job
}

// run adds a completed run with one job that ran from start to end
// (minutes after base) on labels.
func (f *fx) run(id int64, event string, repo int64, branch, sha string, created, start, end int, labels ...string) {
	if len(labels) == 0 {
		labels = []string{"ubuntu-latest"}
	}
	f.runs = append(f.runs, Run{
		ID: id, Name: "CI", WorkflowID: 1, Event: event, Status: "completed", Conclusion: "success",
		HeadBranch: branch, HeadSHA: sha, RunAttempt: 1, HeadRepository: RepoRef{ID: repo},
		CreatedAt: at(created), UpdatedAt: at(end),
	})
	if f.jobs == nil {
		f.jobs = map[int64][]Job{}
	}
	s, e := at(start), at(end)
	f.jobs[id] = append(f.jobs[id], Job{ID: id * 10, RunID: id, Name: "test", Conclusion: "success", StartedAt: &s, CompletedAt: &e, Labels: labels, RunAttempt: 1})
}

func (f *fx) analyze() map[string]WasteBucket {
	r := Analyze(f.runs, f.jobs, Options{Since: since, Until: until, FixTimeoutMinutes: 30})
	out := map[string]WasteBucket{}
	for _, b := range r.Waste {
		out[b.Key] = b
	}
	return out
}

// Two forks that both push to a branch called patch-1 are two different
// PRs; one doesn't supersede the other.
func TestSupersededForksShareBranchName(t *testing.T) {
	var f fx
	f.run(1, "pull_request", 10, "patch-1", "a1", 0, 0, 30)   // fork A
	f.run(2, "pull_request", 20, "patch-1", "b1", 10, 10, 20) // fork B, same branch name
	if b := f.analyze()[WasteSuperseded]; b.Count != 0 || b.Minutes != 0 {
		t.Errorf("forks: superseded = %+v, want nothing", b)
	}
	// A newer push to fork A's own PR does supersede run 1: 10:20-10:30.
	f.run(3, "pull_request", 10, "patch-1", "a2", 20, 20, 25)
	if b := f.analyze()[WasteSuperseded]; b.Count != 1 || b.Minutes != 10 {
		t.Errorf("same fork: superseded = %+v, want 1 run / 10 min", b)
	}
}

func TestDuplicateSkipsMergePush(t *testing.T) {
	var f fx
	// Fast-forward merge: the push to main has the PR head's SHA.
	f.run(1, "pull_request", 1, "feat", "x", 0, 0, 10)
	f.run(2, "push", 1, "main", "x", 20, 20, 32)
	// A fork PR from its own main, fast-forwarded into ours.
	f.run(3, "pull_request", 20, "main", "z", 0, 0, 10)
	f.run(4, "push", 1, "main", "z", 20, 20, 32)
	if b := f.analyze()[WasteDuplicate]; b.Count != 0 {
		t.Errorf("merge pushes: duplicate = %+v, want nothing", b)
	}
	// A push to the PR's own branch is the real duplicate.
	f.run(5, "pull_request", 1, "feat", "y", 40, 40, 50)
	f.run(6, "push", 1, "feat", "y", 40, 40, 47)
	if b := f.analyze()[WasteDuplicate]; b.Count != 1 || b.Minutes != 7 {
		t.Errorf("branch push: duplicate = %+v, want 1 run / 7 min", b)
	}
}

// A job is never saved twice: timeout savings leave out minutes the
// superseded or duplicate bucket already counts.
func TestSavingsDontDoubleCount(t *testing.T) {
	for _, tc := range []struct {
		name                string
		supersededAt        int
		superseded, timeout int
	}{
		// Stuck job superseded at minute 10: cancel-in-progress alone saves
		// 350 and leaves 10, which a 30-minute timeout wouldn't cut.
		{"early", 10, 350, 0},
		// Superseded at 300: 60 from ML002, then 300-30 from ML001.
		{"late", 300, 60, 270},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var f fx
			f.run(1, "pull_request", 1, "feat", "a", 0, 0, 360)
			f.run(2, "pull_request", 1, "feat", "b", tc.supersededAt, tc.supersededAt, tc.supersededAt+5)
			w := f.analyze()
			if w[WasteSuperseded].Minutes != tc.superseded || w[WasteTimeout].Minutes != tc.timeout {
				t.Errorf("superseded %d, timeout %d; want %d, %d", w[WasteSuperseded].Minutes, w[WasteTimeout].Minutes, tc.superseded, tc.timeout)
			}
			if got := w[WasteSuperseded].Minutes + w[WasteTimeout].Minutes; got > 360 {
				t.Errorf("saved %d minutes from a 360-minute job", got)
			}
		})
	}
	// A duplicate push run that hit the cap: ML003 saves all of it.
	var f fx
	f.run(1, "pull_request", 1, "feat", "a", 0, 0, 10)
	f.run(2, "push", 1, "feat", "a", 0, 0, 360)
	w := f.analyze()
	if w[WasteDuplicate].Minutes != 360 || w[WasteTimeout].Minutes != 0 || w[WasteTimeout].Count != 0 {
		t.Errorf("duplicate %+v, timeout %+v", w[WasteDuplicate], w[WasteTimeout])
	}
}

// A PR opened from the default branch (main into release): the push to main
// has the same SHA and branch, but limiting push to main wouldn't stop it.
func TestPRFromDefaultBranch(t *testing.T) {
	var f fx
	f.run(1, "push", 1, "main", "x", 0, 0, 12)
	f.run(2, "pull_request", 1, "main", "x", 0, 0, 30) // main into release
	f.run(3, "pull_request", 1, "main", "x", 1, 1, 30) // main into staging
	f.run(4, "push", 1, "feat", "y", 40, 40, 47)
	f.run(5, "pull_request", 1, "feat", "y", 40, 40, 50)
	r := Analyze(f.runs, f.jobs, Options{Since: since, Until: until, FixTimeoutMinutes: 30, DefaultBranch: "main"})
	w := map[string]WasteBucket{}
	for _, b := range r.Waste {
		w[b.Key] = b
	}
	if b := w[WasteDuplicate]; b.Count != 1 || b.Minutes != 7 {
		t.Errorf("duplicate = %+v, want only the feat push, 7 min", b)
	}
	if b := w[WasteSuperseded]; b.Count != 0 {
		t.Errorf("same SHA into two bases: superseded = %+v, want nothing", b)
	}

	// A newer push to main does supersede both PRs' runs: 10:10 to 10:30.
	f.run(6, "pull_request", 1, "main", "z", 10, 10, 20)
	if b := f.analyze()[WasteSuperseded]; b.Count != 2 || b.Minutes != 40 {
		t.Errorf("newer push: superseded = %+v, want 2 runs / 40 min", b)
	}
}

func TestDefaultBranch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"default_branch": "trunk"}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	if got, err := c.DefaultBranch(context.Background(), "o", "r"); err != nil || got != "trunk" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := c.DefaultBranch(context.Background(), "o", "nope"); err == nil {
		t.Error("expected a 404")
	}
}

func TestLabelRates(t *testing.T) {
	rates, err := ParseRates("label:Ubuntu-16-Cores=0.042, label:gpu-box=0.5")
	if err != nil {
		t.Fatal(err)
	}
	var f fx
	f.run(1, "schedule", 1, "main", "a", 0, 0, 10, "ubuntu-16-cores")
	f.run(2, "schedule", 1, "main", "b", 0, 0, 360, "self-hosted", "GPU-Box")
	f.run(3, "schedule", 1, "main", "c", 0, 0, 10, "some-other-runner")
	r := Analyze(f.runs, f.jobs, Options{Since: since, Until: until, Rates: rates, FixTimeoutMinutes: 30})
	if want := 10*0.042 + 360*0.5 + 10*0.006; !near(r.Cost, want) {
		t.Errorf("cost = %v, want %v", r.Cost, want)
	}
	if r.GuessedJobs != 1 {
		t.Errorf("guessed = %d, want only the runner without a rate", r.GuessedJobs)
	}
	kinds := map[string]int{}
	for _, s := range r.Runners {
		kinds[s.Kind] = s.Minutes
	}
	if kinds["label:ubuntu-16-cores"] != 10 || kinds["label:gpu-box"] != 360 || kinds[KindLinux] != 10 {
		t.Errorf("runners = %v", kinds)
	}
	for _, b := range r.Waste {
		if b.Key == WasteTimeout && b.Count != 0 {
			t.Errorf("a priced self-hosted job has no 6-hour cap: %+v", b)
		}
	}
	for _, bad := range []string{"label:=1", "label:x=abc", "label:x"} {
		if _, err := ParseRates(bad); err == nil {
			t.Errorf("ParseRates(%q) should fail", bad)
		}
	}
}

// Self-hosted jobs have a 5-day cap, so a 6-hour one isn't a timeout sign.
func TestTimeoutSkipsSelfHosted(t *testing.T) {
	var f fx
	f.run(1, "schedule", 1, "main", "a", 0, 0, 360, "self-hosted", "linux")
	if b := f.analyze()[WasteTimeout]; b.Count != 0 || b.Minutes != 0 {
		t.Errorf("timeout = %+v, want nothing", b)
	}
}

func TestPagination(t *testing.T) {
	const nRuns = 150
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if strings.HasSuffix(r.URL.Path, "/jobs") {
			// 230 jobs: pages of 100, 100, 30.
			n := min(100, max(0, 230-(page-1)*100))
			var js []string
			for i := 0; i < n; i++ {
				js = append(js, fmt.Sprintf(`{"id": %d, "name": "j"}`, (page-1)*100+i))
			}
			fmt.Fprintf(w, `{"jobs": [%s]}`, strings.Join(js, ","))
			return
		}
		var rs []string
		for i := (page - 1) * 100; i < min(page*100, nRuns); i++ {
			rs = append(rs, fmt.Sprintf(`{"id": %d, "status": "completed", "created_at": "2026-12-01T00:00:00Z"}`, i))
		}
		fmt.Fprintf(w, `{"workflow_runs": [%s]}`, strings.Join(rs, ","))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	runs, err := c.Runs(context.Background(), "o", "r", since, 0)
	if err != nil || len(runs) != nRuns || c.Requests != 2 {
		t.Fatalf("got %d runs in %d requests, err %v", len(runs), c.Requests, err)
	}
	runs, err = c.Runs(context.Background(), "o", "r", since, 120)
	if err != nil || len(runs) != 120 {
		t.Errorf("limit: got %d runs, err %v", len(runs), err)
	}
	jobs, err := c.Jobs(context.Background(), "o", "r", 1)
	if err != nil || len(jobs) != 230 {
		t.Errorf("got %d jobs, err %v", len(jobs), err)
	}
}

func TestRunsTrimmedToSince(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// The API filters by day; a run earlier that day must be dropped.
		_, _ = w.Write([]byte(`{"workflow_runs": [{"id": 1, "created_at": "2026-11-15T12:00:00Z"}, {"id": 2, "created_at": "2026-11-15T08:00:00Z"}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	runs, err := c.Runs(context.Background(), "o", "r", since.Add(10*time.Hour), 0)
	if err != nil || len(runs) != 1 || runs[0].ID != 1 {
		t.Errorf("got %+v, err %v", runs, err)
	}
}

func TestAPIErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		headers map[string]string
		body    string
		want    string
	}{
		"not found":  {404, nil, `{"message": "Not Found"}`, "404 Not Found (check owner/name"},
		"bad token":  {401, nil, `{"message": "Bad credentials"}`, "401 Bad credentials (the token was rejected)"},
		"rate limit": {403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1797292800"}, `{"message": "API rate limit exceeded"}`, "rate limit resets at 2026-12-15T00:00:00Z; set GITHUB_TOKEN"},
		"no message": {500, nil, `oops`, "500 Internal Server Error"},
		"bad json":   {200, nil, `{"workflow_runs": [}`, "bad JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := &Client{BaseURL: srv.URL}
			_, _, err := Collect(context.Background(), c, "o", "r", since, 10, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
			var apiErr *APIError
			if tc.status != 200 && !errors.As(err, &apiErr) {
				t.Errorf("want an *APIError, got %T", err)
			}
		})
	}
}

func TestJobsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/jobs") {
			http.Error(w, `{"message": "boom"}`, http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"workflow_runs": [{"id": 1, "status": "completed", "created_at": "2026-12-01T00:00:00Z"}]}`))
	}))
	defer srv.Close()
	_, _, err := Collect(context.Background(), &Client{BaseURL: srv.URL}, "o", "r", since, 10, nil)
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("err = %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	if _, err := (&Client{BaseURL: url}).Runs(context.Background(), "o", "r", since, 1); err == nil {
		t.Error("expected a connection error")
	}
}

func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		labels  []string
		kind    string
		guessed bool
	}{
		{[]string{"ubuntu-latest"}, KindLinux, false},
		{[]string{"ubuntu-24.04"}, KindLinux, false},
		{[]string{"ubuntu-24.04-arm"}, KindLinuxARM, false},
		{[]string{"ubuntu-slim"}, KindLinuxSlim, false},
		{[]string{"windows-2025"}, KindWindows, false},
		{[]string{"windows-11-arm"}, KindWindowsARM, false},
		{[]string{"macos-15"}, KindMacOS, false},
		{[]string{"macos-26-intel"}, KindMacOS, false},
		{[]string{"macos-latest-xlarge"}, KindMacOS, true},
		{[]string{"Self-Hosted", "linux", "x64"}, KindSelfHosted, false},
		{[]string{"ubuntu-latest-16-cores"}, KindLinux, true},
		{[]string{"my-big-runner"}, KindLinux, true},
		{nil, KindLinux, true},
	} {
		kind, guessed := Classify(tc.labels)
		if kind != tc.kind || guessed != tc.guessed {
			t.Errorf("Classify(%v) = %s %v, want %s %v", tc.labels, kind, guessed, tc.kind, tc.guessed)
		}
	}
}

func TestParseRates(t *testing.T) {
	r, err := ParseRates(" linux=0.008, macos=0.08 ")
	if err != nil || r[KindLinux] != 0.008 || r[KindMacOS] != 0.08 || r[KindWindows] != 0.010 {
		t.Errorf("got %v, %v", r, err)
	}
	if r, err := ParseRates(""); err != nil || r[KindLinux] != 0.006 {
		t.Errorf("defaults: %v %v", r, err)
	}
	for _, bad := range []string{"linux", "gpu=1", "linux=abc", "linux=-1"} {
		if _, err := ParseRates(bad); err == nil {
			t.Errorf("ParseRates(%q) should fail", bad)
		}
	}
}

func TestSplitRepo(t *testing.T) {
	if o, n, err := SplitRepo("octo/app"); err != nil || o != "octo" || n != "app" {
		t.Errorf("got %s %s %v", o, n, err)
	}
	for _, bad := range []string{"", "octo", "/app", "octo/", "a/b/c"} {
		if _, _, err := SplitRepo(bad); !errors.Is(err, ErrBadRepo) {
			t.Errorf("SplitRepo(%q) err = %v", bad, err)
		}
	}
}

func TestCommas(t *testing.T) {
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -4500: "-4,500"} {
		if got := commas(in); got != want {
			t.Errorf("commas(%d) = %q, want %q", in, got, want)
		}
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestTextWriteError(t *testing.T) {
	if err := Text(failWriter{}, collectFixture(t)); err == nil {
		t.Error("expected a write error")
	}
}
