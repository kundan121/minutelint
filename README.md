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

The info rules are heuristics and can be wrong. Every rule can be turned off
in `.minutelint.yml` or with an inline `# minutelint:ignore ML00X` comment.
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
