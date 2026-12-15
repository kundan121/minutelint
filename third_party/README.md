# Third-party licences

The minutelint binary includes these Go modules. Their licence files are in
`licenses/`, copied by [go-licenses](https://github.com/google/go-licenses)
with `make licenses`. Release archives ship this directory.

| Module | Licence |
|---|---|
| github.com/bmatcuk/doublestar/v4 | MIT |
| github.com/clipperhouse/uax29/v2 | MIT |
| github.com/fatih/color | MIT |
| github.com/mattn/go-colorable | MIT |
| github.com/mattn/go-isatty | MIT |
| github.com/mattn/go-runewidth | MIT |
| github.com/mattn/go-shellwords | MIT |
| github.com/rhysd/actionlint | MIT |
| github.com/robfig/cron/v3 | MIT |
| go.yaml.in/yaml/v4 | Apache-2.0 (with NOTICE) |
| golang.org/x/sync | BSD-3-Clause |
| golang.org/x/sys | BSD-3-Clause |
| gopkg.in/yaml.v3 | MIT and Apache-2.0 (with NOTICE) |

Test-only dependencies (github.com/santhosh-tekuri/jsonschema/v6 and what it
pulls in) aren't in the binary, so they aren't listed here; see NOTICE.
