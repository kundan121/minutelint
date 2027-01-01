# minutelint

Find the GitHub Actions minutes your workflows waste.

## On a real repo: 88 of 257 minutes

I ran it on [spf13/cobra](https://github.com/spf13/cobra) on 22 December 2026
(commit `7e34714`). The test workflow starts like this:

```yaml
on:
  push:
  pull_request:
  workflow_dispatch:
```

Over the previous 30 days cobra's runs added up to 257 billable minutes.
`minutelint history` counts 88 of them as avoidable: 80 from push runs that
repeated a PR run of the same commit (4 pushes on two branches), and 8 from a
PR run that kept going after a newer push. The change that stops both:

```yaml
on:
  push:
    branches: [main]
  pull_request:
  workflow_dispatch:

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
```

`minutelint fix` writes the `concurrency` block (and adds job timeouts). The
`branches` line you add yourself. It also means a branch with no open PR no
longer gets CI.

This is a count over past runs, not a before and after measurement: I haven't
changed cobra. It's one 30-day window. At list prices 88 minutes is about
$2.80 of $6.72, and cobra, being public, pays nothing for standard runners.
The full output and the run IDs are in
[docs/measurements](docs/measurements/cobra-2026-12-22.md).

## Try it

From the repo you want to check, with Docker and nothing else to install:

```
docker run --rm -v "${PWD}:/work" ghcr.io/kundan121/minutelint
```

actionlint tells you your workflow is valid, zizmor tells you it's safe,
minutelint tells you what it costs.

Try it in your browser: https://kundan121.github.io/minutelint/ (your file is not uploaded).

## Why

A job without `timeout-minutes` can run for 360 minutes before GitHub stops
it. That's the default. One stuck test on a macOS runner can use up a big
part of a month's minutes. Other things waste minutes more quietly: PR runs
that keep going after you push a new commit, every PR commit running twice
because `push` and `pull_request` both fire, full builds for a README typo.

actionlint checks that a workflow is correct and zizmor checks that it's
safe. Both leave cost out on purpose. minutelint only looks at cost.

## Install

Release binaries for Linux, macOS and Windows (amd64 and arm64) are on the
[releases page](https://github.com/kundan121/minutelint/releases), with a
`checksums.txt`.

With Go 1.25 or newer:

```
go install github.com/kundan121/minutelint/cmd/minutelint@latest
```

With Docker, from the repo you want to check:

```
docker run --rm -v "${PWD}:/work" ghcr.io/kundan121/minutelint
```

With Homebrew, on macOS or Linux:

```
brew install kundan121/tap/minutelint
```

With winget, on Windows:

```
winget install Kundan121.minutelint
```

With [mise](https://mise.jdx.dev):

```
mise use -g github:kundan121/minutelint
```

mise holds back very new releases, so just after a release you may get the previous one.

With [aqua](https://aquaproj.github.io) (standard registry v4.610.0 or later), in a folder with an `aqua.yaml` (`aqua init` creates one):

```
aqua g -i kundan121/minutelint
aqua i
```

As a [MegaLinter](https://megalinter.io) plugin, in `.mega-linter.yml`:

```yaml
PLUGINS:
  - https://raw.githubusercontent.com/kundan121/minutelint/main/mega-linter-plugin-minutelint/minutelint.megalinter-descriptor.yml
```

## Usage

```
minutelint                      # checks ./.github/workflows
minutelint path/to/repo
minutelint .github/workflows/ci.yml --format json
minutelint fix --dry-run        # shows the ML001/ML002 fixes as a diff
minutelint fix                  # applies them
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

Exit codes: 0 no findings at or above `--fail-on`, 1 there are some, 2 usage
error.

![minutelint checking the bad fixtures in testdata/, then showing the autofix diff](docs/demo/demo.gif)

The GIF is recorded from the fixtures in `testdata/` (`make demo`), not from
a real repo.

## Rules

| ID | Name | Severity | What |
|---|---|---|---|
| [ML001](https://kundan121.github.io/minutelint/rules/ML001/) | missing-timeout | warning | job has no `timeout-minutes`, so the 360-minute default applies |
| [ML002](https://kundan121.github.io/minutelint/rules/ML002/) | no-concurrency-cancel | warning | `pull_request` workflow doesn't cancel superseded runs |
| [ML003](https://kundan121.github.io/minutelint/rules/ML003/) | duplicate-triggers | warning | `push` on all branches plus `pull_request` runs PR commits twice |
| [ML004](https://kundan121.github.io/minutelint/rules/ML004/) | no-dependency-cache | info | setup-node/python/go/java without a dependency cache |
| [ML005](https://kundan121.github.io/minutelint/rules/ML005/) | expensive-runner | info | macOS/Windows runner for steps that look platform-neutral |
| [ML006](https://kundan121.github.io/minutelint/rules/ML006/) | no-path-filter | info | `push`/`pull_request` without `paths` filters in a repo with docs |
| [ML007](https://kundan121.github.io/minutelint/rules/ML007/) | matrix-explosion | warning | matrix expands to more than 12 jobs on push/pull_request |
| [ML008](https://kundan121.github.io/minutelint/rules/ML008/) | frequent-schedule | warning | cron more often than every 15 minutes, or no fork guard (info) |
| [ML009](https://kundan121.github.io/minutelint/rules/ML009/) | full-history-checkout | info | `fetch-depth: 0` with nothing that needs the history |
| [ML010](https://kundan121.github.io/minutelint/rules/ML010/) | timeout-too-high | info | `timeout-minutes` above 120 on a GitHub-hosted runner |

The info rules are guesses and can be wrong. Every rule can be turned off in
`.minutelint.yml` or with an inline `# minutelint:ignore ML00X` comment, and
the limits used by ML007, ML008 and ML010 can be changed there too. See
[docs/config.md](docs/config.md).

## In GitHub Actions

```yaml
name: minutelint
on:
  pull_request:
    paths: ['.github/workflows/**']
concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: true
permissions:
  contents: read
  security-events: write   # only needed for sarif-upload
jobs:
  minutelint:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - uses: actions/checkout@v5
      - uses: kundan121/minutelint@v0.1.1
        with:
          sarif-upload: true
```

The action downloads the release binary, checks it against `checksums.txt`
and runs it. Findings show up as annotations on the PR, and with
`sarif-upload: true` also in the Security tab through code scanning. Inputs:

- `args`: arguments for minutelint (default `.`)
- `fail-on`: `error`, `warning`, `info` or `none` (default `warning`)
- `sarif-upload`: `true` to upload SARIF (default `false`)
- `version`: which release to use (default: the tag you pinned, else the latest)

If you'd rather run the binary yourself:

```yaml
- run: minutelint --format sarif --fail-on none > minutelint.sarif
- uses: github/codeql-action/upload-sarif@v4
  with:
    sarif_file: minutelint.sarif
```

## pre-commit

```yaml
repos:
  - repo: https://github.com/kundan121/minutelint
    rev: v0.1.1
    hooks:
      - id: minutelint
```

The hook runs on changed files under `.github/workflows/`. pre-commit builds
it with Go, and downloads Go itself if you don't have it.

## history: what your runs actually cost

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

## Autofix

`minutelint fix` fixes two rules and nothing else: ML001 (adds
`timeout-minutes: 30` to the job, configurable) and ML002 (adds a
concurrency block that cancels superseded PR runs). It only adds lines and
leaves the rest of the file byte for byte, so comments and formatting stay as
they were; golden tests in `testdata/fix` check that. The one exception is a
one-line `concurrency: <group>`, which becomes a block with the same group.
Before writing, it checks that the new file parses and, apart from the added
keys, means the same as the old one; if not, it leaves the file alone.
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

## Output formats

- `text` (default): one line per finding plus a summary.
- `json`: all findings and a summary as one object.
- `sarif`: SARIF 2.1.0 for GitHub code scanning. Info findings become
  `note`. A test checks the output against the official OASIS schema.
- `github`: workflow commands (`::warning file=...,line=...::`), so findings
  show up as annotations on the PR. Info findings become `notice`. GitHub
  only shows about 10 annotations of each level per step, so on a big repo
  SARIF is the better choice.

minutelint prints paths relative to the current directory, so run it from
the repo root for the paths to line up with the files GitHub knows about.

## FAQ

**How is this different from actionlint and zizmor?**
actionlint finds mistakes: bad syntax, wrong types, broken expressions.
zizmor finds security problems. minutelint finds workflows that are valid
and safe but spend more minutes than they need to. A timeout rule was asked
for in actionlint ([rhysd/actionlint#49](https://github.com/rhysd/actionlint/issues/49)),
and the maintainer felt it was too opinionated for actionlint, which is fair;
that's the gap this fills. minutelint uses actionlint's parser.

**Don't ghalint and sisakulint already check timeouts?**
Yes, they both have a timeout rule, and if that's all you need they're good
choices. minutelint is built around cost: ten rules about minutes, an
autofix for the two most common ones, and `history`, which looks at runs
that already happened.

**Is the dollar figure my real bill?**
No. It uses GitHub's published per-minute rates and doesn't know about your
plan's free minutes, discounts or larger runners. Use it to compare, not to
budget.

**Why is ML005 flagging a job that really needs macOS?**
It guesses from the steps and can be wrong. Add
`# minutelint:ignore ML005` on the `runs-on` line, or disable the rule.

## Development

Everything builds and runs in Docker, so you only need Docker and make:

```
make test    # go test -race ./...
make lint    # go vet + golangci-lint
make build   # builds ./bin/minutelint (linux binary)
make demo    # re-records docs/demo/demo.gif
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to add a rule.

## Licence

MIT. See [LICENSE](LICENSE). Workflow parsing uses
[actionlint](https://github.com/rhysd/actionlint) (MIT), see [NOTICE](NOTICE).
Licences for the other dependencies are in [third_party](third_party).
