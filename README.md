# minutelint

A linter for GitHub Actions workflows that looks for wasted minutes.

actionlint tells you your workflow is valid, zizmor tells you it's safe,
minutelint tells you what it costs.

**Status:** early work in progress. Nothing to install yet.

Planned checks include jobs with no `timeout-minutes` (the default is 6 hours),
PR workflows that don't cancel superseded runs, push + pull_request double
runs, missing dependency caches and macOS/Windows runners doing Linux work.

## Development

Everything builds and runs in Docker, so you only need Docker and make:

```
make test    # go test -race ./...
make lint    # go vet + golangci-lint
make build   # builds ./bin/minutelint (linux binary)
```

## License

MIT. See [LICENSE](LICENSE).
