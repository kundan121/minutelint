// Command minutelint finds wasted GitHub Actions minutes in workflow files.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/kundan121/minutelint/internal/config"
	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/report"
	"github.com/kundan121/minutelint/internal/rules"
)

// version is set at build time with -ldflags "-X main.version=...". Builds
// without it, like go install ...@v0.1.0, get the module version instead.
var version = "dev"

func init() {
	if bi, ok := debug.ReadBuildInfo(); ok {
		version = moduleVersion(version, bi.Main.Version)
	}
}

// releaseVersion matches tags like v0.1.0 and v0.1.0-rc1, but not
// pseudo-versions (v0.1.1-0.20261215083000-70d1697701bf) or +dirty builds.
var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z]+)?$`)

// moduleVersion returns v unless it's "dev" and mod is a release tag, in
// which case it returns the tag without the "v", the same as a release build.
func moduleVersion(v, mod string) string {
	if v != "dev" || !releaseVersion.MatchString(mod) {
		return v
	}
	return strings.TrimPrefix(mod, "v")
}

// Exit codes.
const (
	exitClean    = 0
	exitFindings = 1
	exitUsage    = 2
)

const usage = `Usage: minutelint [flags] [path ...]
       minutelint fix [--dry-run] [path ...]
       minutelint history --repo owner/name [--days 30]

Checks GitHub Actions workflows for wasted minutes. A path can be a repo
(its .github/workflows is used), a directory of workflow files, or a file.
The default path is the current directory. "minutelint fix -h" and
"minutelint history -h" explain the other commands (to check a directory
called fix or history, write ./fix or ./history).

Exit codes: 0 no findings at or above --fail-on, 1 findings, 2 usage error.

Flags:
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "fix" {
		return runFix(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "history" {
		return runHistory(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("minutelint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	format := fs.String("format", "text", "output format: "+strings.Join(report.Formats, ", "))
	failOn := fs.String("fail-on", "warning", "exit 1 on findings at or above this severity: error, warning, info or none")
	cfgPath := fs.String("config", "", "config file (default: .minutelint.yml in the target directory, then the current directory)")
	colorMode := fs.String("color", "auto", "colour text output: auto, always or never")
	showVersion := fs.Bool("version", false, "print the version and exit")
	listRules := fs.Bool("list-rules", false, "list rules and exit")

	paths, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitClean
		}
		return exitUsage
	}
	if *showVersion {
		fmt.Fprintf(stdout, "minutelint %s\n", version)
		return exitClean
	}
	if *listRules {
		for _, r := range rules.All() {
			fmt.Fprintf(stdout, "%s  %-22s %-8s %s\n", r.ID(), r.Name(), r.DefaultSeverity(), r.Summary())
		}
		return exitClean
	}

	if !slices.Contains(report.Formats, *format) {
		return usageError(stderr, "unknown --format %q (want %s)", *format, strings.Join(report.Formats, ", "))
	}
	threshold, err := rules.ParseSeverity(*failOn)
	if err != nil {
		return usageError(stderr, "--fail-on: %v", err)
	}
	color, err := useColor(*colorMode, stdout)
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	cfg, err := loadConfig(*cfgPath, paths)
	if err != nil {
		return usageError(stderr, "config: %v", err)
	}

	res, err := lint.Run(paths, cfg)
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	if len(res.Files) == 0 {
		fmt.Fprintf(stderr, "minutelint: no workflow files found in %s\n", strings.Join(paths, ", "))
		if *format == "text" {
			// The stderr note says it all; "no findings in 0 files" would read like a pass.
			return exitClean
		}
	}
	if err := report.Write(stdout, *format, res, report.Options{Color: color, Version: version}); err != nil {
		fmt.Fprintf(stderr, "minutelint: %v\n", err)
		return exitUsage
	}

	if threshold != rules.SeverityNone {
		for _, f := range res.Findings {
			if f.Severity >= threshold {
				return exitFindings
			}
		}
	}
	return exitClean
}

func usageError(stderr io.Writer, format string, args ...any) int {
	fmt.Fprintf(stderr, "minutelint: "+format+"\n", args...)
	return exitUsage
}

// parseInterspersed lets flags come after paths: minutelint . --format json.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var paths []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return paths, nil
		}
		paths = append(paths, args[0])
		args = args[1:]
	}
}

func useColor(mode string, stdout io.Writer) (bool, error) {
	switch mode {
	case "always":
		return true, nil
	case "never":
		return false, nil
	case "auto":
		if os.Getenv("NO_COLOR") != "" {
			return false, nil
		}
		f, ok := stdout.(*os.File)
		if !ok {
			return false, nil
		}
		st, err := f.Stat()
		return err == nil && st.Mode()&os.ModeCharDevice != 0, nil
	}
	return false, fmt.Errorf("unknown --color %q (want auto, always or never)", mode)
}

// loadConfig uses --config if given, else looks in the target directory
// (when there is exactly one) and then the current directory.
func loadConfig(explicit string, paths []string) (*config.Config, error) {
	if explicit != "" {
		return config.Load(explicit)
	}
	var dirs []string
	if len(paths) == 1 {
		if st, err := os.Stat(paths[0]); err == nil && st.IsDir() {
			dirs = append(dirs, paths[0])
		}
	}
	dirs = append(dirs, ".")
	for _, d := range dirs {
		if p, ok := config.Find(d); ok {
			return config.Load(p)
		}
	}
	return &config.Config{}, nil
}
