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
```

```
$ minutelint testdata/bad
testdata/bad/ML001.yml:7:3: warning ML001 job "build" has no timeout-minutes, so a stuck run can bill up to 360 minutes (missing-timeout)
testdata/bad/ML002.yml:4:3: warning ML002 workflow runs on pull_request but has no concurrency group with cancel-in-progress: true (no-concurrency-cancel)
...
5 findings in 5 files (3 warnings, 2 info)
```

Flags: `--format text|json`, `--fail-on error|warning|info|none` (default
`warning`), `--config`, `--color auto|always|never`, `--list-rules`.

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
