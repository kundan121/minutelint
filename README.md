# minutelint

A linter for GitHub Actions workflows that looks for wasted minutes.

actionlint tells you your workflow is valid, zizmor tells you it's safe,
minutelint tells you what it costs.

**Status:** early work in progress. No releases yet.

## Usage

```
minutelint                      # checks ./.github/workflows
minutelint path/to/repo
minutelint .github/workflows/ci.yml --format json
minutelint fix --dry-run          # shows the ML001/ML002 fixes as a diff
minutelint fix                    # applies them
minutelint history --repo owner/name   # what the last 30 days of runs cost
```

```
$ minutelint testdata/bad
testdata/bad/ML001.yml:7:3: warning ML001 job "build" has no timeout-minutes, so a stuck run can bill up to 360 minutes (missing-timeout)
testdata/bad/ML002.yml:4:3: warning ML002 workflow runs on pull_request but has no concurrency group with cancel-in-progress: true (no-concurrency-cancel)
...
9 findings in 9 files (5 warnings, 4 info)
```

Flags: `--format text|json|sarif|github`, `--fail-on error|warning|info|none`
(default `warning`), `--config`, `--color auto|always|never`, `--list-rules`.

### History

`minutelint history --repo owner/name` reads the repo's recent runs from the
GitHub API (read-only, token from `GITHUB_TOKEN` or `GH_TOKEN`). It shows
minutes and estimated cost per workflow, runner and job, and how much went
to runs that ML001, ML002 or ML003 would have prevented. This is from the
synthetic test fixture, not a real repo:

```
$ minutelint history --repo octo/app
octo/app, last 30 days (2026-11-15 to 2026-12-15)
7 runs, 15 jobs, 486 billable minutes, about $4.63
...
Waste                                        Count  Minutes  Est. cost  Fix
PR runs that kept going after a newer push   1      9        $0.05      ML002: concurrency with cancel-in-progress
Jobs that ran into the 6-hour cap            1      330      $1.98      ML001: set timeout-minutes
Push runs of a commit that also ran as a PR  1      19       $0.11      ML003: limit push to your default branch
...
Fixing ML002, ML001 and ML003 would save about 358 minutes / $2.15 a month.
```

The dollar figures are estimates at GitHub's list prices. They can't see
your plan's included minutes, and prices change. See
[docs/history.md](docs/history.md) for what each number means and what it
can't tell you.

### Autofix

`minutelint fix` fixes two rules and nothing else: ML001 (adds
`timeout-minutes: 30` to the job, configurable) and ML002 (adds a
concurrency block that cancels superseded PR runs). It adds lines and leaves
the rest of the file byte for byte, so comments and formatting stay as they
were; golden tests in `testdata/fix` check that. The one exception is a
one-line `concurrency: <group>`, which becomes a block with the same group.
Before writing, it checks that the new file parses and, apart from the
added keys, means the same as the old one; if not, it leaves the file alone.
Layouts it isn't sure about (flow mappings, a group spread over several
lines) are skipped and reported.

Use `--dry-run` to see the diff first. It exits 0 even when there's something
to fix, like `gofmt -d`; plain `minutelint` is the one that fails CI or
pre-commit on findings.

A note on the ML002 fix for workflows that also run on `push` or
`schedule`: cancel-in-progress is only true for PR runs, so pushes are never
cancelled. But GitHub keeps only one *pending* run per concurrency group, so
on a busy branch a queued push run can still be replaced by a newer one.
That's usually fine for CI. For a deploy workflow, check that it's what you
want before applying.

### Output formats

- `text` (default): one line per finding plus a summary.
- `json`: all findings and a summary as one object.
- `sarif`: SARIF 2.1.0 for GitHub code scanning. Info findings become
  `note`. A test checks the output against the official OASIS schema.
- `github`: workflow commands (`::warning file=...,line=...::`), so findings
  show up as annotations on the PR when minutelint runs in Actions. Info
  findings become `notice`.
  GitHub only shows about 10 annotations of each level per step, so on a big
  repo SARIF is the better choice.

Both formats print paths relative to the current directory, so run minutelint
from the repo root for the paths to line up with the files GitHub knows about.

Uploading to code scanning from a workflow looks like this. I haven't run
this exact workflow yet; the Action and release binaries come later.

```yaml
- run: minutelint --format sarif --fail-on none > minutelint.sarif
- uses: github/codeql-action/upload-sarif@v4
  with:
    sarif_file: minutelint.sarif
```

## Rules

| ID | Name | Severity | What |
|---|---|---|---|
| [ML001](docs/rules/ML001.md) | missing-timeout | warning | job has no `timeout-minutes`, so the 360-minute default applies |
| [ML002](docs/rules/ML002.md) | no-concurrency-cancel | warning | `pull_request` workflow doesn't cancel superseded runs |
| [ML003](docs/rules/ML003.md) | duplicate-triggers | warning | `push` on all branches plus `pull_request` runs PR commits twice |
| [ML004](docs/rules/ML004.md) | no-dependency-cache | info | setup-node/python/go/java without a dependency cache |
| [ML005](docs/rules/ML005.md) | expensive-runner | info | macOS/Windows runner for steps that look platform-neutral |
| [ML006](docs/rules/ML006.md) | no-path-filter | info | `push`/`pull_request` without `paths` filters in a repo with docs |
| [ML007](docs/rules/ML007.md) | matrix-explosion | warning | matrix expands to more than 12 jobs on push/pull_request |
| [ML008](docs/rules/ML008.md) | frequent-schedule | warning | cron more often than every 15 minutes, or no fork guard (info) |
| [ML009](docs/rules/ML009.md) | full-history-checkout | info | `fetch-depth: 0` with nothing that needs the history |
| [ML010](docs/rules/ML010.md) | timeout-too-high | info | `timeout-minutes` above 120 on a GitHub-hosted runner |

The info rules are heuristics and can be wrong. Every rule can be turned off
in `.minutelint.yml` or with an inline `# minutelint:ignore ML00X` comment.
The limits used by ML007, ML008 and ML010 can be changed there too.
See [docs/config.md](docs/config.md).

## Development

Everything builds and runs in Docker, so you only need Docker and make:

```
make test    # go test -race ./...
make lint    # go vet + golangci-lint
make build   # builds ./bin/minutelint (linux binary)
```

## License

MIT. See [LICENSE](LICENSE). Workflow parsing uses
[actionlint](https://github.com/rhysd/actionlint) (MIT), see [NOTICE](NOTICE).
