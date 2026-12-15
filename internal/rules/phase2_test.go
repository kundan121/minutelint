package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/load"
)

// ML006 looks at the repo around the workflow, so these cases write a small
// repo to disk instead of using runCases.
func TestML006NoPathFilter(t *testing.T) {
	const wfPushPR = "on:\n  push:\n    branches: [main]\n  pull_request:\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"
	for _, tc := range []struct {
		name  string
		files map[string]string // relative to the repo root
		wf    string
		want  string // "line:col" or ""
	}{
		{"readme and no filter", map[string]string{"README.md": "x"}, wfPushPR, "2:3"},
		{"docs dir and no filter", map[string]string{"docs/index.txt": "x"}, wfPushPR, "2:3"},
		{"no docs in repo", map[string]string{"main.go": "package main"}, wfPushPR, ""},
		{"paths-ignore on both", map[string]string{"README.md": "x"},
			"on:\n  push:\n    branches: [main]\n    paths-ignore: ['**.md']\n  pull_request:\n    paths-ignore: ['**.md']\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n", ""},
		{"filter on push only", map[string]string{"README.md": "x"},
			"on:\n  push:\n    paths: ['src/**']\n  pull_request:\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n", "4:3"},
		{"tags-only push is fine", map[string]string{"README.md": "x"},
			"on:\n  push:\n    tags: ['v*']\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n", ""},
		{"schedule only", map[string]string{"README.md": "x"},
			"on:\n  schedule:\n    - cron: '0 3 * * *'\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n", ""},
		{"docs workflow by tool", map[string]string{"README.md": "x"},
			"on: [push]\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: mkdocs build\n", ""},
		{"docker workflow is not a docs workflow", map[string]string{"README.md": "x"},
			"name: Docker\non: [push]\njobs:\n  docker-build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: docker build .\n", "2:6"},
		{"docs workflow by name", map[string]string{"README.md": "x"},
			"name: Docs\non: [push]\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make site\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, body := range tc.files {
				p := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(root, ".github", "workflows", "ci.yml")
			f := load.Parse(path, []byte(tc.wf))
			if len(f.Errors) > 0 {
				t.Fatalf("fixture doesn't parse: %s", f.Errors[0].Message)
			}
			var got []string
			for _, fd := range noPathFilter.Check(f, DefaultSettings()) {
				got = append(got, fmt.Sprintf("%d:%d", fd.Line, fd.Col))
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("findings [%s], want [%s]", strings.Join(got, " "), tc.want)
			}
		})
	}

	// Outside .github/workflows there's no repo to look at, so no finding.
	f := load.Parse("wf.yml", []byte(wfPushPR))
	if got := noPathFilter.Check(f, DefaultSettings()); len(got) != 0 {
		t.Errorf("file outside .github/workflows: %d findings, want 0", len(got))
	}
}

func TestML007MatrixExplosion(t *testing.T) {
	wf := func(matrix string) string {
		return "on: [push]\njobs:\n\tt:\n\t\truns-on: ubuntu-latest\n\t\tstrategy:\n\t\t\tmatrix:\n" +
			strings.TrimPrefix(matrix, "\n") + "\t\tsteps:\n\t\t\t- run: make\n"
	}
	runCases(t, matrixExplosion, []ruleCase{
		{"3x5 = 15", wf(`
				os: [a, b, c]
				v: [1, 2, 3, 4, 5]
`), []string{"6:7"}},
		{"3x4 = 12 is at the limit", wf(`
				os: [a, b, c]
				v: [1, 2, 3, 4]
`), nil},
		{"exclude brings 15 down to 12", wf(`
				os: [a, b, c]
				v: [1, 2, 3, 4, 5]
				exclude:
					- os: a
						v: 1
					- os: b
						v: 1
					- os: c
						v: 1
`), nil},
		{"partial exclude removes a whole row", wf(`
				os: [a, b, c, d]
				v: [1, 2, 3, 4]
				exclude:
					- os: d
`), nil},
		{"include that fits adds no jobs", wf(`
				os: [a, b, c]
				v: [1, 2, 3, 4]
				include:
					- os: a
						extra: yes
`), nil},
		{"include that doesn't fit adds a job", wf(`
				os: [a, b, c]
				v: [1, 2, 3, 4]
				include:
					- os: z
						v: 9
`), []string{"6:7"}},
		{"include-only matrix", wf(`
				include:
					- {a: 1}
					- {a: 2}
					- {a: 3}
					- {a: 4}
					- {a: 5}
					- {a: 6}
					- {a: 7}
					- {a: 8}
					- {a: 9}
					- {a: 10}
					- {a: 11}
					- {a: 12}
					- {a: 13}
`), []string{"6:7"}},
		{"expression matrix is skipped", "on: [push]\njobs:\n\tt:\n\t\truns-on: ubuntu-latest\n\t\tstrategy:\n\t\t\tmatrix: ${{ fromJSON(needs.a.outputs.m) }}\n\t\tsteps:\n\t\t\t- run: make\n", nil},
		{"expression row is skipped", wf(`
				os: ${{ fromJSON(vars.OSES) }}
				v: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]
`), nil},
		{"huge matrix", wf(`
				a: [1, 2, 3, 4, 5, 6, 7, 8]
				b: [1, 2, 3, 4, 5, 6, 7, 8]
				c: [1, 2, 3, 4, 5, 6, 7, 8]
				d: [1, 2, 3, 4, 5, 6, 7, 8]
`), []string{"6:7"}},
		{"schedule-only workflow is fine", strings.Replace(wf(`
				os: [a, b, c]
				v: [1, 2, 3, 4, 5]
`), "on: [push]", "on:\n\tschedule:\n\t\t- cron: '0 3 * * *'", 1), nil},
	})

	s := DefaultSettings()
	s.MatrixMaxJobs = 20
	f := load.Parse("wf.yml", []byte(strings.ReplaceAll(wf("\t\t\t\tos: [a, b, c]\n\t\t\t\tv: [1, 2, 3, 4, 5]\n"), "\t", "  ")))
	if got := matrixExplosion.Check(f, s); len(got) != 0 {
		t.Errorf("with matrix-max-jobs 20: %d findings, want 0", len(got))
	}
}

func TestML008FrequentSchedule(t *testing.T) {
	sched := func(cron, ifLine string) string {
		return "on:\n\tschedule:\n\t\t- cron: '" + cron + "'\njobs:\n\tt:\n\t\truns-on: ubuntu-latest\n" + ifLine + "\t\tsteps:\n\t\t\t- run: make\n"
	}
	const guard = "\t\tif: github.repository == 'octo/repo'\n"
	needsGuarded := func(ifLine string) string {
		return "on:\n\tschedule:\n\t\t- cron: '0 3 * * *'\njobs:\n\ta:\n" + guard + "\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n\tb:\n\t\tneeds: a\n" + ifLine + "\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n"
	}
	runCases(t, frequentSchedule, []ruleCase{
		{"every 5 minutes", sched("*/5 * * * *", guard), []string{"3:13"}},
		{"every 15 minutes is the limit", sched("*/15 * * * *", guard), nil},
		{"two times close together", sched("0,5 9 * * *", guard), []string{"3:13"}},
		{"hourly", sched("0 * * * *", guard), nil},
		{"weekdays at 3am", sched("0 3 * * 1-5", guard), nil},
		{"no guard", sched("0 3 * * *", ""), []string{"2:3"}},
		{"frequent and no guard", sched("*/10 * * * *", ""), []string{"3:13", "2:3"}},
		{"guard on owner", sched("0 3 * * *", "\t\tif: github.repository_owner == 'octo'\n"), nil},
		{"needs a guarded job", "on:\n\tschedule:\n\t\t- cron: '0 3 * * *'\njobs:\n\ta:\n\t\tif: github.repository == 'octo/repo'\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n\tb:\n\t\tneeds: a\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n", nil},
		{"needs an unguarded job", "on:\n\tschedule:\n\t\t- cron: '0 3 * * *'\njobs:\n\ta:\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n\tb:\n\t\tneeds: a\n\t\tif: always()\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n", []string{"2:3"}},
		{"needs a guarded job but runs always", needsGuarded("\t\tif: always()\n"), []string{"2:3"}},
		{"needs a guarded job but runs when not cancelled", needsGuarded("\t\tif: ${{ !cancelled() }}\n"), []string{"2:3"}},
		{"needs a guarded job, runs on failure", needsGuarded("\t\tif: failure()\n"), []string{"2:3"}},
		{"needs a guarded job, Always() is case-insensitive", needsGuarded("\t\tif: Always()\n"), []string{"2:3"}},
		{"needs a guarded job, success() is the default", needsGuarded("\t\tif: success()\n"), nil},
		{"push only is fine", "on: push\njobs:\n\tt:\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n\t\t\t- run: make\n", nil},
	})

	// The guard finding is info; the frequency finding keeps the rule's severity.
	f := load.Parse("wf.yml", []byte(strings.ReplaceAll(sched("*/10 * * * *", ""), "\t", "  ")))
	for _, fd := range frequentSchedule.Check(f, DefaultSettings()) {
		want := SeverityWarning
		if strings.Contains(fd.Message, "guard") {
			want = SeverityInfo
		}
		if fd.Severity != want {
			t.Errorf("%q: severity %v, want %v", fd.Message, fd.Severity, want)
		}
	}

	// Every minute is clamped to GitHub's 5-minute floor for the runs-a-day count.
	f = load.Parse("wf.yml", []byte(strings.ReplaceAll(sched("* * * * *", guard), "\t", "  ")))
	if got := frequentSchedule.Check(f, DefaultSettings()); len(got) != 1 || !strings.Contains(got[0].Message, "up to 288 runs a day") {
		t.Errorf("every minute: %+v", got)
	}

	if _, ok := minInterval("not a cron"); ok {
		t.Error("minInterval should fail on a bad spec")
	}
	s := DefaultSettings()
	s.ScheduleMinInterval = 60
	f = load.Parse("wf.yml", []byte(strings.ReplaceAll(sched("*/30 * * * *", guard), "\t", "  ")))
	if got := frequentSchedule.Check(f, s); len(got) != 1 {
		t.Errorf("with schedule-min-interval 60: %d findings, want 1", len(got))
	}
}

func TestML009FullHistoryCheckout(t *testing.T) {
	job := func(id, steps string) string {
		return "on: push\njobs:\n\t" + id + ":\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n" + strings.TrimPrefix(steps, "\n")
	}
	const full = "\t\t\t- uses: actions/checkout@v5\n\t\t\t\twith:\n\t\t\t\t\tfetch-depth: 0\n"
	runCases(t, fullHistoryCheckout, []ruleCase{
		{"full clone for tests", job("test", full+"\t\t\t- run: go test ./...\n"), []string{"8:24"}},
		{"shallow clone", job("test", "\t\t\t- uses: actions/checkout@v5\n\t\t\t- run: go test ./...\n"), nil},
		{"fetch-depth 1", job("test", "\t\t\t- uses: actions/checkout@v5\n\t\t\t\twith:\n\t\t\t\t\tfetch-depth: 1\n"), nil},
		{"git describe", job("build", full+"\t\t\t- run: echo $(git describe --tags)\n"), nil},
		{"goreleaser action", job("build", full+"\t\t\t- uses: goreleaser/goreleaser-action@v6\n"), nil},
		{"release job", job("release", full+"\t\t\t- run: make dist\n"), nil},
		{"git diff --exit-code still flags", job("gen", full+"\t\t\t- run: make gen && git diff --exit-code\n"), []string{"8:24"}},
		{"diff against base", job("lint", full+"\t\t\t- run: git diff --name-only origin/main\n"), nil},
		{"quoted zero", job("test", "\t\t\t- uses: actions/checkout@v5\n\t\t\t\twith:\n\t\t\t\t\tfetch-depth: '0'\n"), []string{"8:24"}},
	})
}

func TestML010TimeoutTooHigh(t *testing.T) {
	job := func(runsOn, timeout string) string {
		return "on: push\njobs:\n\tt:\n\t\truns-on: " + runsOn + "\n\t\ttimeout-minutes: " + timeout + "\n\t\tsteps:\n\t\t\t- run: make\n"
	}
	runCases(t, timeoutTooHigh, []ruleCase{
		{"300 on ubuntu", job("ubuntu-latest", "300"), []string{"5:22"}},
		{"120 is the limit", job("ubuntu-latest", "120"), nil},
		{"30", job("ubuntu-latest", "30"), nil},
		{"self-hosted is fine", job("[self-hosted, linux]", "600"), nil},
		{"runner group is fine", "on: push\njobs:\n\tt:\n\t\truns-on:\n\t\t\tgroup: big\n\t\ttimeout-minutes: 600\n\t\tsteps:\n\t\t\t- run: make\n", nil},
		{"expression is skipped", job("ubuntu-latest", "${{ inputs.timeout }}"), nil},
		{"matrix runner counts as hosted", job("${{ matrix.os }}", "200"), []string{"5:22"}},
	})
	s := DefaultSettings()
	s.MaxTimeoutMinutes = 400
	f := load.Parse("wf.yml", []byte(strings.ReplaceAll(job("ubuntu-latest", "300"), "\t", "  ")))
	if got := timeoutTooHigh.Check(f, s); len(got) != 0 {
		t.Errorf("with max-timeout-minutes 400: %d findings, want 0", len(got))
	}
}
