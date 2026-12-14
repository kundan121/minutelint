package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhysd/actionlint"
)

// The spike: parse three realistic workflows and check we get the exact
// positions the rules will need for findings.

func mustRead(t *testing.T, name string) *File {
	t.Helper()
	f, err := ReadFile(filepath.Join("testdata", "spike", name))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Errors) > 0 {
		t.Fatalf("%s: unexpected parse errors: %v", name, f.Errors[0].Message)
	}
	return f
}

func checkPos(t *testing.T, what string, got *actionlint.Pos, line, col int) {
	t.Helper()
	if got == nil {
		t.Errorf("%s: position is nil", what)
		return
	}
	if got.Line != line || got.Col != col {
		t.Errorf("%s: got %d:%d, want %d:%d", what, got.Line, got.Col, line, col)
	}
}

func hooks(w *actionlint.Workflow) map[string]*actionlint.Pos {
	out := map[string]*actionlint.Pos{}
	for _, e := range w.On {
		switch e := e.(type) {
		case *actionlint.WebhookEvent:
			out[e.Hook.Value] = e.Hook.Pos
		case *actionlint.ScheduledEvent:
			out["schedule"] = e.Pos
		case *actionlint.WorkflowDispatchEvent:
			out["workflow_dispatch"] = e.Pos
		}
	}
	return out
}

func usesAt(t *testing.T, j *actionlint.Job, i int) *actionlint.ExecAction {
	t.Helper()
	a, ok := j.Steps[i].Exec.(*actionlint.ExecAction)
	if !ok {
		t.Fatalf("job %s step %d is not a uses: step", j.ID.Value, i)
	}
	return a
}

func TestSpikeGoCI(t *testing.T) {
	w := mustRead(t, "go-ci.yml").Workflow

	h := hooks(w)
	checkPos(t, "on.push", h["push"], 5, 3)
	checkPos(t, "on.pull_request", h["pull_request"], 7, 3)

	push := as[*actionlint.WebhookEvent](t, w.On[0])
	if push.Branches == nil || len(push.Branches.Values) != 1 || push.Branches.Values[0].Value != "main" {
		t.Errorf("push branches not parsed: %+v", push.Branches)
	}
	pr := as[*actionlint.WebhookEvent](t, w.On[1])
	if pr.PathsIgnore == nil {
		t.Error("pull_request paths-ignore not parsed")
	}

	if w.Concurrency == nil {
		t.Fatal("workflow concurrency missing")
	}
	checkPos(t, "concurrency", w.Concurrency.Pos, 11, 1)
	if w.Concurrency.CancelInProgress == nil || !w.Concurrency.CancelInProgress.Value {
		t.Error("cancel-in-progress should be true")
	}
	checkPos(t, "cancel-in-progress", w.Concurrency.CancelInProgress.Pos, 13, 23)

	test := job(t, w, "test")
	checkPos(t, "jobs.test key", test.ID.Pos, 19, 3)
	if test.TimeoutMinutes == nil {
		t.Fatal("jobs.test timeout-minutes missing")
	}
	checkPos(t, "jobs.test timeout-minutes", test.TimeoutMinutes.Pos, 21, 22)
	if test.TimeoutMinutes.Value != 20 {
		t.Errorf("timeout = %v, want 20", test.TimeoutMinutes.Value)
	}
	checkPos(t, "jobs.test runs-on label", test.RunsOn.Labels[0].Pos, 20, 14)
	checkPos(t, "jobs.test matrix", test.Strategy.Matrix.Pos, 23, 7)

	setupGo := usesAt(t, test, 1)
	checkPos(t, "setup-go uses", setupGo.Uses.Pos, 27, 15)
	if in := setupGo.Inputs["cache"]; in == nil || in.Value.Value != "false" {
		t.Error("setup-go cache input not parsed")
	} else {
		checkPos(t, "setup-go cache input", in.Value.Pos, 30, 18)
	}

	lint := job(t, w, "lint")
	if lint.TimeoutMinutes != nil {
		t.Error("lint job should have no timeout-minutes")
	}
	checkPos(t, "jobs.lint key", lint.ID.Pos, 33, 3)
}

func TestSpikeNodeMatrix(t *testing.T) {
	w := mustRead(t, "node-matrix.yml").Workflow

	h := hooks(w)
	checkPos(t, "on[push]", h["push"], 3, 6)
	checkPos(t, "on[pull_request]", h["pull_request"], 3, 12)
	if w.Concurrency != nil {
		t.Error("expected no concurrency")
	}

	build := job(t, w, "build")
	if build.RunsOn.LabelsExpr == nil || build.RunsOn.LabelsExpr.Value != "${{ matrix.os }}" {
		t.Errorf("runs-on expression not kept: %+v", build.RunsOn)
	}
	m := build.Strategy.Matrix
	os := m.Rows["os"]
	if os == nil || len(os.Values) != 3 {
		t.Fatalf("matrix os row: %+v", os)
	}
	checkPos(t, "matrix.os key", os.Name.Pos, 9, 9)
	if node := m.Rows["node"]; node == nil || len(node.Values) != 3 {
		t.Errorf("matrix node row: %+v", node)
	}
	if m.Exclude == nil || len(m.Exclude.Combinations) != 1 {
		t.Errorf("matrix exclude: %+v", m.Exclude)
	}

	setupNode := usesAt(t, build, 1)
	checkPos(t, "setup-node uses", setupNode.Uses.Pos, 16, 15)
	if _, ok := setupNode.Inputs["cache"]; ok {
		t.Error("setup-node should have no cache input")
	}

	nightly := job(t, w, "nightly")
	checkPos(t, "nightly runs-on label", nightly.RunsOn.Labels[0].Pos, 22, 14)
	if nightly.RunsOn.Labels[0].Value != "macos-14" {
		t.Errorf("label = %q", nightly.RunsOn.Labels[0].Value)
	}
	run := as[*actionlint.ExecRun](t, nightly.Steps[0].Exec)
	checkPos(t, "nightly run", run.Run.Pos, 24, 14)
}

func TestSpikeRelease(t *testing.T) {
	f := mustRead(t, "release.yml")
	w := f.Workflow

	h := hooks(w)
	checkPos(t, "on.push", h["push"], 4, 3)
	checkPos(t, "on.schedule", h["schedule"], 6, 3)
	checkPos(t, "on.workflow_dispatch", h["workflow_dispatch"], 8, 3)

	sched := as[*actionlint.ScheduledEvent](t, w.On[1])
	if len(sched.Schedules) != 1 || sched.Schedules[0].Cron.Value != "*/5 * * * *" {
		t.Fatalf("cron not parsed: %+v", sched.Schedules)
	}
	// Quoted scalars point at the opening quote.
	checkPos(t, "cron", sched.Schedules[0].Cron.Pos, 7, 13)

	build := job(t, w, "build")
	if build.WorkflowCall == nil || build.WorkflowCall.Uses.Value != "./.github/workflows/build.yml" {
		t.Fatalf("reusable workflow call not detected: %+v", build.WorkflowCall)
	}
	if build.RunsOn != nil || build.TimeoutMinutes != nil {
		t.Error("reusable call job should have no runs-on and no timeout")
	}

	publish := job(t, w, "publish")
	checkPos(t, "jobs.publish key", publish.ID.Pos, 16, 3)
	labels := []string{}
	for _, l := range publish.RunsOn.Labels {
		labels = append(labels, l.Value)
	}
	if strings.Join(labels, ",") != "self-hosted,linux" {
		t.Errorf("labels = %v", labels)
	}
	checkout := usesAt(t, publish, 0)
	if in := checkout.Inputs["fetch-depth"]; in == nil || in.Value.Value != "0" {
		t.Error("fetch-depth input not parsed")
	} else {
		checkPos(t, "fetch-depth value", in.Value.Pos, 22, 24)
	}

	// Comments are not in the AST. Inline ignores will be read from the
	// source line at the node's position, so check that lines up.
	line := f.Lines()[publish.ID.Pos.Line-1]
	if !strings.Contains(line, "# minutelint:ignore ML001") {
		t.Errorf("source line %d = %q, want the ignore comment", publish.ID.Pos.Line, line)
	}

	notify := job(t, w, "notify")
	if notify.TimeoutMinutes == nil {
		t.Fatal("notify timeout-minutes missing")
	}
	checkPos(t, "notify timeout", notify.TimeoutMinutes.Pos, 28, 22)
	if notify.TimeoutMinutes.Value != 360 {
		t.Errorf("timeout = %v", notify.TimeoutMinutes.Value)
	}
}

func TestParseErrorsHavePositions(t *testing.T) {
	f := Parse("broken.yml", []byte("on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo\n        uses: actions/checkout@v5\n"))
	if len(f.Errors) == 0 {
		t.Fatal("expected a parse error for a step with both run and uses")
	}
	e := f.Errors[0]
	if e.Filepath != "broken.yml" || e.Line == 0 {
		t.Errorf("error lacks position: %+v", e)
	}
}

func TestParseBrokenYAML(t *testing.T) {
	f := Parse("bad.yml", []byte("on: [push\n"))
	if f.Workflow != nil {
		t.Error("expected nil workflow for invalid YAML")
	}
	if len(f.Errors) == 0 {
		t.Error("expected an error for invalid YAML")
	}
}

func TestFind(t *testing.T) {
	got, err := Find(filepath.Join("testdata", "repo"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join("testdata", "repo", ".github", "workflows", "a.yml"),
		filepath.Join("testdata", "repo", ".github", "workflows", "b.yaml"),
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("Find(repo) = %v, want %v", got, want)
	}

	got, err = Find(filepath.Join("testdata", "spike"))
	if err != nil || len(got) != 3 {
		t.Errorf("Find(spike) = %v, %v; want 3 files", got, err)
	}

	one := filepath.Join("testdata", "spike", "go-ci.yml")
	if got, err := Find(one); err != nil || len(got) != 1 || got[0] != one {
		t.Errorf("Find(file) = %v, %v", got, err)
	}

	if _, err := Find(filepath.Join("testdata", "nope")); err == nil {
		t.Error("expected error for missing path")
	}
	if _, err := ReadFile(filepath.Join("testdata", "nope.yml")); err == nil {
		t.Error("expected error for missing file")
	}
}

// as fails the test instead of panicking when the parser's node shape changes.
func as[T any](t *testing.T, v any) T {
	t.Helper()
	got, ok := v.(T)
	if !ok {
		var want T
		t.Fatalf("node is %T, want %T", v, want)
	}
	return got
}

func job(t *testing.T, w *actionlint.Workflow, id string) *actionlint.Job {
	t.Helper()
	j := w.Jobs[id]
	if j == nil {
		t.Fatalf("job %q not found", id)
	}
	return j
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const tinyWorkflow = "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo\n"

// A repo root without .github/workflows must not pick up its other YAML.
func TestFindRepoRootWithoutWorkflows(t *testing.T) {
	// .git as a file is how worktrees and submodules look.
	for _, marker := range []string{".git/HEAD", ".git", ".github/dependabot.yml"} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			marker:               "x",
			"docker-compose.yml": "services:\n  db:\n    image: postgres\n",
			"mkdocs.yml":         "site_name: x\n",
			"ci.yml":             tinyWorkflow,
		})
		got, err := Find(dir)
		if err != nil || len(got) != 0 {
			t.Errorf("with %s: Find = %v, %v; want nothing", marker, got, err)
		}
	}
}

// A plain directory only yields files that look like workflows.
func TestFindPlainDirSniffsJobs(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"docker-compose.yml": "services:\n  db:\n    image: postgres\n",
		".golangci.yml":      "version: \"2\"\n",
		"ci.yaml":            tinyWorkflow,
	})
	got, err := Find(dir)
	if err != nil || len(got) != 1 || filepath.Base(got[0]) != "ci.yaml" {
		t.Errorf("Find = %v, %v; want only ci.yaml", got, err)
	}
}

// Pointing at .github/workflows itself returns every YAML file in it, since
// GitHub treats them all as workflows (a broken one should be reported).
func TestFindWorkflowsDirDirectly(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".git/HEAD":                    "x",
		".github/workflows/ci.yml":     tinyWorkflow,
		".github/workflows/broken.yml": "on: [push\n",
		".github/workflows/README.md":  "notes",
	})
	got, err := Find(filepath.Join(dir, ".github", "workflows"))
	if err != nil || len(got) != 2 {
		t.Errorf("Find = %v, %v; want 2 files", got, err)
	}
	if got, err := Find(dir); err != nil || len(got) != 2 {
		t.Errorf("Find(repo) = %v, %v; want 2 files", got, err)
	}
}

func TestLine(t *testing.T) {
	f := Parse("x.yml", []byte("a\r\nb\nc"))
	for n, want := range map[int]string{0: "", 1: "a", 2: "b", 3: "c", 4: ""} {
		if got := f.Line(n); got != want {
			t.Errorf("Line(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestRepoRoot(t *testing.T) {
	for path, want := range map[string]string{
		filepath.Join(".github", "workflows", "ci.yml"):           ".",
		filepath.Join("repo", ".github", "workflows", "ci.yml"):   "repo",
		filepath.Join("a", "b", ".github", "workflows", "x.yaml"): filepath.Join("a", "b"),
	} {
		got, ok := Parse(path, nil).RepoRoot()
		if !ok || got != want {
			t.Errorf("RepoRoot(%s) = %q, %v; want %q", path, got, ok, want)
		}
	}
	for _, path := range []string{"ci.yml", filepath.Join("testdata", "bad", "x.yml"), filepath.Join("workflows", "x.yml")} {
		if got, ok := Parse(path, nil).RepoRoot(); ok {
			t.Errorf("RepoRoot(%s) = %q, want none", path, got)
		}
	}
}
