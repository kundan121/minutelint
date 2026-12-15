# Contributing

Thanks for looking. Bug reports, false positives and new rule ideas are all
welcome as issues. For anything bigger than a small fix, open an issue first
so we can agree on the approach before you write the code.

## Setup

You only need Docker and make. Nothing gets installed on your machine:

```
make test    # go test -race ./...
make lint    # go vet + golangci-lint
make build   # ./bin/minutelint
```

## Adding a rule in 3 steps

1. **Write the rule.** Add `internal/rules/mlNNN_<name>.go` with a `meta`
   (ID, kebab-case name, default severity, one-line summary, and a `why`
   that says how it costs minutes) and a `Check(f *load.File, s Settings)
   []Finding` method. Use `ml010_timeout_too_high.go` as a short example.
   Register it in `All()` in `internal/rules/rules.go`.
2. **Test it.** Add a table test with `runCases` in `internal/rules` that
   pins the exact `line:col` of each finding, including the cases that
   should *not* fire. Add a bad and a good fixture as
   `testdata/bad/MLNNN.yml` and `testdata/good/MLNNN.yml`, then update the
   golden outputs (run `make image` once first so the image exists):
   ```
   docker run --rm -v "$PWD:/src" -w /src minutelint-dev go test ./cmd/minutelint -update
   ```
   Check the golden diff by hand before you commit it.
3. **Document it.** Add `docs/rules/MLNNN.md`, starting with
   `# MLNNN <name>`, with the sections What it checks, Why it costs money,
   How to fix and How to disable (a test checks the heading). Add a row to
   the rules table in the README.

A few things I look for in a new rule:

- It's about minutes or money, not style or correctness (that's actionlint's
  job) or security (zizmor's).
- If it's a guess, it's `info`, and the doc says when it's wrong.
- The message says what to change, not just what's wrong.

## Pull requests

- Keep each PR to one thing.
- `make test` and `make lint` pass.
- Say in the PR what you tested and how.
- Test data is made up. Don't paste workflows, logs or tokens from private
  repos.

By sending a PR you agree it's licensed under the MIT licence in
[LICENSE](LICENSE).
