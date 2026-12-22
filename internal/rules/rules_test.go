package rules

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/load"
)

type ruleCase struct {
	name string
	yaml string
	want []string // "line:col" of each finding, in order
}

// runCases checks one rule against inline workflows. Tabs in the YAML are
// turned into two spaces so the cases stay readable in Go source.
func runCases(t *testing.T, r Rule, cases []ruleCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := strings.ReplaceAll(strings.TrimPrefix(c.yaml, "\n"), "\t", "  ")
			f := load.Parse("wf.yml", []byte(src))
			if len(f.Errors) > 0 {
				t.Fatalf("fixture doesn't parse: %s at %d:%d", f.Errors[0].Message, f.Errors[0].Line, f.Errors[0].Column)
			}
			got := []string{}
			for _, fd := range r.Check(f, DefaultSettings()) {
				got = append(got, fmt.Sprintf("%d:%d", fd.Line, fd.Col))
				if fd.RuleID != r.ID() || fd.RuleName != r.Name() || fd.Severity > r.DefaultSeverity() || fd.Severity == SeverityNone {
					t.Errorf("finding has wrong rule metadata: %+v", fd)
				}
				if fd.File != "wf.yml" || fd.Message == "" || fd.Why == "" {
					t.Errorf("finding is missing fields: %+v", fd)
				}
			}
			if c.want == nil {
				c.want = []string{}
			}
			if strings.Join(got, " ") != strings.Join(c.want, " ") {
				t.Errorf("findings at [%s], want [%s]", strings.Join(got, " "), strings.Join(c.want, " "))
			}
		})
	}
}

func TestML001MissingTimeout(t *testing.T) {
	runCases(t, missingTimeout, []ruleCase{
		{"no timeout", `
on: push
jobs:
	build:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"3:3"}},
		{"has timeout", `
on: push
jobs:
	build:
		runs-on: ubuntu-latest
		timeout-minutes: 10
		steps:
			- run: make
`, nil},
		{"timeout from expression", `
on: push
jobs:
	build:
		runs-on: ubuntu-latest
		timeout-minutes: ${{ fromJSON(vars.TIMEOUT) }}
		steps:
			- run: make
`, nil},
		{"reusable workflow call is skipped", `
on: push
jobs:
	call:
		uses: ./.github/workflows/build.yml
	other:
		uses: octo-org/repo/.github/workflows/x.yml@v1
`, nil},
		{"step timeout doesn't count", `
on: push
jobs:
	build:
		runs-on: ubuntu-latest
		steps:
			- run: make
				timeout-minutes: 5
`, []string{"3:3"}},
		{"several jobs in source order", `
on: push
jobs:
	zeta:
		runs-on: ubuntu-latest
		steps:
			- run: a
	alpha:
		runs-on: ubuntu-latest
		timeout-minutes: 5
		steps:
			- run: b
	mid:
		runs-on: ubuntu-latest
		steps:
			- run: c
`, []string{"3:3", "12:3"}},
	})
}

func TestML002NoConcurrencyCancel(t *testing.T) {
	runCases(t, noConcurrencyCancel, []ruleCase{
		{"pull_request without concurrency", `
on:
	pull_request:
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:3"}},
		{"list form", `
on: [push, pull_request]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:12"}},
		{"pull_request_target", `
on: pull_request_target
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:5"}},
		{"concurrency with cancel", `
on: pull_request
concurrency:
	group: ${{ github.workflow }}-${{ github.ref }}
	cancel-in-progress: true
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"cancel from expression", `
on: [push, pull_request]
concurrency:
	group: ${{ github.workflow }}-${{ github.ref }}
	cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"concurrency without cancel", `
on: pull_request
concurrency:
	group: ${{ github.ref }}
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:1"}},
		{"concurrency as plain string", `
on: pull_request
concurrency: ci-${{ github.ref }}
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:1"}},
		{"cancel false", `
on: pull_request
concurrency:
	group: ${{ github.ref }}
	cancel-in-progress: false
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"every job cancels", `
on: pull_request
jobs:
	a:
		runs-on: ubuntu-latest
		concurrency:
			group: a-${{ github.ref }}
			cancel-in-progress: true
		steps:
			- run: make
	b:
		runs-on: ubuntu-latest
		concurrency:
			group: b-${{ github.ref }}
			cancel-in-progress: true
		steps:
			- run: make
`, nil},
		{"only some jobs cancel", `
on: pull_request
jobs:
	a:
		runs-on: ubuntu-latest
		concurrency:
			group: a-${{ github.ref }}
			cancel-in-progress: true
		steps:
			- run: make
	b:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:5"}},
		{"push only is fine", `
on:
	push:
		branches: [main]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"types without synchronize is fine", `
on:
	pull_request:
		types: [closed]
	pull_request_target:
		types: [labeled, opened]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"types with synchronize", `
on:
	pull_request:
		types: [opened, synchronize]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:3"}},
		{"second PR trigger is the one that can be superseded", `
on:
	pull_request:
		types: [closed]
	pull_request_target:
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"4:3"}},
	})
}

func TestML003DuplicateTriggers(t *testing.T) {
	runCases(t, duplicateTriggers, []ruleCase{
		{"bare push and pull_request", `
on: [push, pull_request]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:6"}},
		{"mapping form", `
on:
	push:
	pull_request:
		branches: [main]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:3"}},
		{"push limited to main", `
on:
	push:
		branches: [main]
	pull_request:
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"push on ** branches", `
on:
	push:
		branches: ['**']
	pull_request:
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:3"}},
		{"push with branches-ignore", `
on:
	push:
		branches-ignore: [gh-pages]
	pull_request:
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"2:3"}},
		{"push on tags only", `
on:
	push:
		tags: ['v*']
	pull_request:
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"push without pull_request", `
on: push
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"pull_request_target counts", `
on: [push, pull_request_target]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:6"}},
	})
}

func TestML004NoDependencyCache(t *testing.T) {
	job := func(steps string) string {
		return "on: push\njobs:\n\tt:\n\t\truns-on: ubuntu-latest\n\t\tsteps:\n" + strings.TrimPrefix(steps, "\n")
	}
	runCases(t, noDependencyCache, []ruleCase{
		{"setup-node v4 without cache", job(`
			- uses: actions/setup-node@v4
				with:
					node-version: 22
`), []string{"6:15"}},
		{"setup-node v4 with cache", job(`
			- uses: actions/setup-node@v4
				with:
					cache: npm
`), nil},
		{"setup-node v5 is left alone", job(`
			- uses: actions/setup-node@v5
`), nil},
		{"setup-node v5 with package-manager-cache false", job(`
			- uses: actions/setup-node@v5
				with:
					package-manager-cache: false
`), []string{"6:15"}},
		{"setup-python without cache", job(`
			- uses: actions/setup-python@v5
				with:
					python-version: '3.13'
`), []string{"6:15"}},
		{"setup-python with cache", job(`
			- uses: actions/setup-python@v5
				with:
					cache: pip
`), nil},
		{"setup-java without cache", job(`
			- uses: actions/setup-java@v4
				with:
					distribution: temurin
					java-version: 21
`), []string{"6:15"}},
		{"setup-go v5 caches by default", job(`
			- uses: actions/setup-go@v5
`), nil},
		{"setup-go v5 with cache false", job(`
			- uses: actions/setup-go@v5
				with:
					cache: false
`), []string{"6:15"}},
		{"setup-go v3 needs cache true", job(`
			- uses: actions/setup-go@v3
`), []string{"6:15"}},
		{"setup-go v3 with cache true", job(`
			- uses: actions/setup-go@v3
				with:
					cache: true
`), nil},
		{"actions/cache step covers it", job(`
			- uses: actions/cache@v4
				with:
					path: ~/.npm
					key: npm-${{ hashFiles('package-lock.json') }}
			- uses: actions/setup-node@v4
`), nil},
		{"actions/cache/restore covers it", job(`
			- uses: actions/cache/restore@v4
				with:
					path: ~/.cache/pip
					key: pip
			- uses: actions/setup-python@v5
`), nil},
		{"sha pin reads the version comment", job(`
			- uses: actions/setup-node@1d0ff469b7ec7b3cb9d8673fde0c81c44821de2a # v4.2.0
`), []string{"6:15"}},
		{"sha pin with v5 comment", job(`
			- uses: actions/setup-node@1d0ff469b7ec7b3cb9d8673fde0c81c44821de2a # v5.0.0
`), nil},
		{"sha pin without a comment on setup-go is treated as current", job(`
			- uses: actions/setup-go@1d0ff469b7ec7b3cb9d8673fde0c81c44821de2a
`), nil},
		{"other actions are ignored", job(`
			- uses: actions/checkout@v5
			- uses: ./local-action
			- uses: docker://alpine:3
			- run: echo hi
`), nil},
		{"two setups in one job", job(`
			- uses: actions/setup-python@v5
			- uses: actions/setup-java@v4
				with:
					cache: gradle
			- uses: actions/setup-node@v3
`), []string{"6:15", "10:15"}},
	})
}

func TestML005ExpensiveRunner(t *testing.T) {
	wf := func(job string) string {
		return "on: push\njobs:\n" + strings.TrimPrefix(job, "\n")
	}
	runCases(t, expensiveRunner, []ruleCase{
		{"macos for npm test", wf(`
	test:
		runs-on: macos-latest
		steps:
			- uses: actions/checkout@v5
			- run: npm test
`), []string{"4:14"}},
		{"windows for go test", wf(`
	test:
		runs-on: windows-2025
		steps:
			- run: go test ./...
`), []string{"4:14"}},
		{"runs-on list", wf(`
	test:
		runs-on: [macos-15, arm64]
		steps:
			- run: make
`), []string{"4:15"}},
		{"linux is fine", wf(`
	test:
		runs-on: ubuntu-latest
		steps:
			- run: npm test
`), nil},
		{"self-hosted mac is not billed", wf(`
	test:
		runs-on: [self-hosted, macos-14]
		steps:
			- run: npm test
`), nil},
		{"matrix os is deliberate", wf(`
	test:
		runs-on: ${{ matrix.os }}
		strategy:
			matrix:
				os: [ubuntu-latest, windows-latest]
		steps:
			- run: npm test
`), nil},
		{"xcodebuild", wf(`
	build:
		runs-on: macos-latest
		steps:
			- run: xcodebuild -scheme App build
`), nil},
		{"brew install", wf(`
	build:
		runs-on: macos-latest
		steps:
			- run: |
					brew install pkg-config
					make
`), nil},
		{"msbuild action", wf(`
	build:
		runs-on: windows-latest
		steps:
			- uses: microsoft/setup-msbuild@v2
			- run: msbuild app.sln
`), nil},
		{"windows powershell shell", wf(`
	build:
		runs-on: windows-latest
		steps:
			- run: Get-ChildItem
				shell: powershell
`), nil},
		{"pwsh is cross-platform", wf(`
	build:
		runs-on: windows-latest
		steps:
			- run: Get-ChildItem
				shell: pwsh
`), []string{"4:14"}},
		{"job defaults shell cmd", wf(`
	build:
		runs-on: windows-latest
		defaults:
			run:
				shell: cmd
		steps:
			- run: dir
`), nil},
		{"job named after the OS", wf(`
	test-macos:
		runs-on: macos-latest
		steps:
			- run: npm test
`), nil},
		{"job name field mentions windows", wf(`
	t:
		name: Tests (Windows)
		runs-on: windows-latest
		steps:
			- run: npm test
`), nil},
		{"step checks runner.os", wf(`
	t:
		runs-on: windows-latest
		steps:
			- run: echo win
				if: runner.os == 'Windows'
`), nil},
		{"exe in script", wf(`
	t:
		runs-on: windows-latest
		steps:
			- run: ./dist/app.exe --version
`), nil},
		{"keychain setup", wf(`
	sign:
		runs-on: macos-latest
		steps:
			- run: security import cert.p12 -k build.keychain
`), nil},
		{"the word security isn't a platform command", wf(`
	t:
		runs-on: macos-latest
		steps:
			- run: npm audit && echo security check done
`), []string{"4:14"}},
	})
}

func TestSeverity(t *testing.T) {
	for _, s := range []string{"error", "WARNING", " info ", "none"} {
		sev, err := ParseSeverity(s)
		if err != nil {
			t.Errorf("ParseSeverity(%q): %v", s, err)
		}
		if !strings.EqualFold(sev.String(), strings.TrimSpace(s)) {
			t.Errorf("round trip %q -> %q", s, sev)
		}
	}
	if _, err := ParseSeverity("fatal"); err == nil {
		t.Error("expected error for unknown severity")
	}
	if got := Severity(9).String(); got != "Severity(9)" {
		t.Errorf("out of range = %q", got)
	}
	b, err := json.Marshal(struct{ S Severity }{SeverityWarning})
	if err != nil || string(b) != `{"S":"warning"}` {
		t.Errorf("json = %s, %v", b, err)
	}
	if SeverityError <= SeverityWarning || SeverityWarning <= SeverityInfo || SeverityInfo <= SeverityNone {
		t.Error("severity order is wrong")
	}
}

func TestLookupAndAll(t *testing.T) {
	seen := map[string]bool{}
	for i, r := range All() {
		want := fmt.Sprintf("ML%03d", i+1)
		if r.ID() != want {
			t.Errorf("rule %d has ID %s, want %s", i, r.ID(), want)
		}
		if seen[r.Name()] || r.Summary() == "" {
			t.Errorf("rule %s: duplicate name or empty summary", r.ID())
		}
		seen[r.Name()] = true
		for _, key := range []string{r.ID(), strings.ToLower(r.ID()), r.Name()} {
			if got, ok := Lookup(key); !ok || got.ID() != r.ID() {
				t.Errorf("Lookup(%q) failed", key)
			}
		}
	}
	if _, ok := Lookup("ML999"); ok {
		t.Error("Lookup(ML999) should fail")
	}
}

func TestEveryRuleHasDocs(t *testing.T) {
	for _, r := range All() {
		b, err := os.ReadFile(filepath.Join("..", "..", "docs", "rules", r.ID()+".md"))
		if err != nil {
			t.Errorf("%s: %v", r.ID(), err)
			continue
		}
		if !strings.HasPrefix(string(b), "# "+r.ID()+" "+r.Name()+"\n") {
			t.Errorf("%s: doc should start with %q", r.ID(), "# "+r.ID()+" "+r.Name())
		}
	}
}

func TestML002QueueMax(t *testing.T) {
	runCases(t, noConcurrencyCancel, []ruleCase{
		{"queue: max is deliberate", `
on: pull_request
concurrency:
	group: ${{ github.ref }}
	queue: max
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
	})
}

func TestML002NotAWaste(t *testing.T) {
	runCases(t, noConcurrencyCancel, []ruleCase{
		{"explicit false on the job", `
on: pull_request
jobs:
	t:
		runs-on: ubuntu-latest
		concurrency:
			group: x
			cancel-in-progress: false
		steps:
			- run: make
`, nil},
		{"only calls a reusable workflow", `
on: pull_request
jobs:
	t:
		uses: ./.github/workflows/x.yml
`, nil},
		{"a plain job next to a call", `
on: pull_request
jobs:
	t:
		uses: ./.github/workflows/x.yml
	u:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:5"}},
	})
}

func TestML003NotDoubled(t *testing.T) {
	runCases(t, duplicateTriggers, []ruleCase{
		{"pull_request never fires on new commits", `
on:
	push:
	pull_request:
		types: [ready_for_review]
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"guarded to forks", `
on: [push, pull_request]
jobs:
	t:
		if: github.event_name == 'push' || github.event.pull_request.head.repo.full_name != github.repository
		runs-on: ubuntu-latest
		steps:
			- run: make
	u:
		needs: t
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"each job takes one event", `
on: [push, pull_request]
jobs:
	t:
		if: github.event_name == 'push'
		runs-on: ubuntu-latest
		steps:
			- run: make
	u:
		if: ${{ github.event_name != 'push' }}
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
		{"one job still runs twice", `
on: [push, pull_request]
jobs:
	t:
		if: github.event_name == 'push'
		runs-on: ubuntu-latest
		steps:
			- run: make
	u:
		if: github.event_name == 'push' || github.event_name == 'pull_request'
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:6"}},
		{"one concurrency group per branch", `
on: [push, pull_request]
concurrency:
	group: ${{ github.head_ref || github.ref_name }}
	cancel-in-progress: true
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, nil},
	})
}

func TestML007JobOffPushAndPR(t *testing.T) {
	runCases(t, matrixExplosion, []ruleCase{
		{"schedule only", `
on:
	push:
	schedule:
		- cron: '0 0 * * *'
jobs:
	t:
		if: github.event_name == 'schedule' || (github.event_name == 'workflow_dispatch' && inputs.all)
		runs-on: ubuntu-latest
		strategy:
			matrix:
				a: [1, 2, 3, 4, 5, 6, 7]
				b: [1, 2]
		steps:
			- run: make
`, nil},
	})
}

// Steps inside parallel: can't be seen, so the guess rules stay quiet.
func TestParallelStepsStayQuiet(t *testing.T) {
	src := `
on: push
jobs:
	t:
		runs-on: macos-latest
		steps:
			- uses: actions/checkout@v4
				with:
					fetch-depth: 0
			- uses: actions/setup-python@v5
			- parallel:
					- run: xcodebuild
					- run: git describe
`
	for _, r := range []Rule{noDependencyCache, expensiveRunner, fullHistoryCheckout} {
		runCases(t, r, []ruleCase{{r.ID(), src, nil}})
	}
}

func TestSkipsStayNarrow(t *testing.T) {
	two := `
on: [push, pull_request]
jobs:
	t:
		if: %s
		runs-on: ubuntu-latest
		steps:
			- run: make
`
	runCases(t, duplicateTriggers, []ruleCase{
		{"same repo only", fmt.Sprintf(two, "github.event_name == 'push' || github.event.pull_request.head.repo.full_name == github.repository"), []string{"1:6"}},
		{"not a fork", fmt.Sprintf(two, "\"!github.event.pull_request.head.repo.fork\""), []string{"1:6"}},
		{"forks only", fmt.Sprintf(two, "github.event_name == 'push' || github.event.pull_request.head.repo.fork"), nil},
		{"event name in the group", `
on: [push, pull_request]
concurrency:
	group: ${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
	cancel-in-progress: true
jobs:
	t:
		runs-on: ubuntu-latest
		steps:
			- run: make
`, []string{"1:6"}},
		{"negated fork", fmt.Sprintf(two, "github.event_name == 'push' || !(github.event.pull_request.head.repo.fork)"), []string{"1:6"}},
		{"negated fork with a space", fmt.Sprintf(two, "github.event_name == 'push' || ! github.event.pull_request.head.repo.fork"), []string{"1:6"}},
		{"negated repo comparison", fmt.Sprintf(two, "github.event_name == 'push' || !(github.event.pull_request.head.repo.full_name != github.repository)"), []string{"1:6"}},
		{"forks only by id", fmt.Sprintf(two, "github.event_name == 'push' || github.event.pull_request.head.repo.id != github.event.repository.id"), nil},
		{"unrelated negation", fmt.Sprintf(two, "github.event_name == 'push' && !(cancelled())"), nil},
		{"negation around a quoted paren", fmt.Sprintf(two, "github.event_name == 'push' && !(contains('a)', github.event_name))"), []string{"1:6"}},
	})
	matrix := `
on: %s
jobs:
	t:
		if: %s
		runs-on: ubuntu-latest
		strategy:
			matrix:
				a: [1, 2, 3, 4, 5, 6, 7]
				b: [1, 2]
		steps:
			- run: make
`
	runCases(t, matrixExplosion, []ruleCase{
		{"negated group", fmt.Sprintf(matrix, "push", "${{ !(github.event_name == 'schedule') }}"), []string{"7:7"}},
		{"negated group with a space", fmt.Sprintf(matrix, "push", "${{ ! (github.event_name == 'schedule') }}"), []string{"7:7"}},
		{"unrelated negation", fmt.Sprintf(matrix, "push", "github.event_name == 'schedule' && !(cancelled())"), nil},
		{"pull_request_target still runs", fmt.Sprintf(matrix, "pull_request_target", "github.event_name != 'push' && github.event_name != 'pull_request'"), []string{"7:7"}},
	})
}
