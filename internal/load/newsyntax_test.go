package load

import "testing"

const newSyntax = `on: push
cache-mode: read
concurrency:
  group: deploy
  queue: max
jobs:
  build:
    runs-on: ubuntu-latest
    cache-mode: write
    steps:
      - id: server
        run: ./serve
        background: true
      - id: db
        uses: docker://postgres
        background: true
      - wait: server
      - cancel: db
      - wait-all:
      - parallel:
          - run: make a
          - run: make b
`

func TestParseAcceptsNewSyntax(t *testing.T) {
	f := Parse("ci.yml", []byte(newSyntax))
	for _, e := range f.Errors {
		t.Errorf("line %d: %s", e.Line, e.Message)
	}
	if f.Workflow == nil || len(f.Workflow.Jobs) != 1 {
		t.Fatal("job was not parsed")
	}
	if !f.QueuesRuns("") || f.QueuesRuns("build") {
		t.Errorf("QueuesRuns = %v, %v; want true, false", f.QueuesRuns(""), f.QueuesRuns("build"))
	}
}

func TestParseAcceptsUnusedAnchor(t *testing.T) {
	src := "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - &x\n        run: make\n"
	if f := Parse("ci.yml", []byte(src)); len(f.Errors) > 0 {
		t.Errorf("unexpected error: %s", f.Errors[0].Message)
	}
}

func TestParseKeepsRealErrors(t *testing.T) {
	for name, src := range map[string]string{
		"step without run or uses":  "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - name: nothing\n",
		"typo":                      "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    timeout-minute: 5\n    steps:\n      - run: make\n",
		"queue outside concurrency": "on: push\nqueue: max\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n",
	} {
		if f := Parse("ci.yml", []byte(src)); len(f.Errors) == 0 {
			t.Errorf("%s: no error", name)
		}
	}
}
