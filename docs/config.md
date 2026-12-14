# Configuration

minutelint looks for `.minutelint.yml` (or `.minutelint.yaml`) in the
directory you point it at, then in the current directory. It doesn't walk up
parent directories, so if you run `minutelint path/to/repo/.github/workflows`
from somewhere else, pass `--config path/to/repo/.minutelint.yml`.
`--config <file>` overrides the lookup.

```yaml
# Turn rules off, by ID or name.
disable: [ML005]

# Change a rule's severity: error, warning or info.
severity:
  ML004: warning
  missing-timeout: error

# Skip workflow files. Glob patterns, ** works. Matched against the path as
# given on the command line and relative to the config file.
ignore:
  - .github/workflows/legacy-*.yml

# Thresholds. These are the defaults.
settings:
  matrix-max-jobs: 12        # ML007
  schedule-min-interval: 15  # ML008, minutes
  max-timeout-minutes: 120   # ML010
  fix-timeout-minutes: 30    # value minutelint fix adds for ML001
```

Unknown keys and unknown rule IDs are errors (exit code 2), so a typo doesn't
silently do nothing.

## Inline comments

```yaml
jobs:
  publish: # minutelint:ignore ML001
    # minutelint:ignore ML005 we test on macOS on purpose
    runs-on: macos-latest
```

- On the same line as the finding, or on a comment line directly above it.
  It only covers the very next line: a blank line or another comment in
  between breaks it.
- List rule IDs or names, separated by commas or spaces. Words that aren't
  rules are skipped, so you can add a reason.
- A bare `# minutelint:ignore` ignores every rule on that line. If you list
  only words that aren't rules (a typo like `ML01`), nothing is ignored.
- `# minutelint:ignore-file ML005` anywhere in the file turns a rule off for
  that file. A bare `# minutelint:ignore-file` turns them all off.

## Exit codes

- `0`: no findings at or above `--fail-on`
- `1`: findings at or above `--fail-on` (default `warning`, so info findings alone don't fail)
- `2`: usage error: bad flag, bad config, path not found

Workflows that don't parse are reported as `ML000 syntax-error` (severity
error), and no other rules run on them.
