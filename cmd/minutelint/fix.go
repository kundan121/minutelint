package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kundan121/minutelint/internal/fix"
	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/load"
)

const fixUsage = `Usage: minutelint fix [flags] [path ...]

Fixes ML001 (adds timeout-minutes) and ML002 (adds a concurrency block that
cancels superseded runs) in place. Only lines are added; the rest of each
file is left as it was. Disabled rules and minutelint:ignore comments are
respected. Other findings are left for you.

Exit codes: 0 done (or nothing to fix), 2 usage error or a file that
couldn't be fixed.

Flags:
`

func runFix(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("minutelint fix", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, fixUsage)
		fs.PrintDefaults()
	}
	dryRun := fs.Bool("dry-run", false, "print a diff instead of changing files")
	timeout := fs.Int("timeout-minutes", 0, "timeout-minutes value for ML001 (default: settings.fix-timeout-minutes, or 30)")
	cfgPath := fs.String("config", "", "config file (default: .minutelint.yml in the target directory, then the current directory)")

	paths, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitClean
		}
		return exitUsage
	}
	if *timeout < 0 {
		return usageError(stderr, "--timeout-minutes must be at least 1")
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	cfg, err := loadConfig(*cfgPath, paths)
	if err != nil {
		return usageError(stderr, "config: %v", err)
	}
	opts := fix.Options{TimeoutMinutes: cfg.RuleSettings().FixTimeoutMinutes}
	if *timeout > 0 {
		opts.TimeoutMinutes = *timeout
	}

	code := exitClean
	var nFixes, nFiles, nSeen int
	seen := map[string]bool{}
	for _, p := range paths {
		files, err := load.Find(p)
		if err != nil {
			return usageError(stderr, "%v", err)
		}
		for _, path := range files {
			key := filepath.Clean(path)
			if seen[key] || cfg.Ignored(path) {
				continue
			}
			seen[key] = true
			nSeen++
			name := filepath.ToSlash(path)
			f, err := load.ReadFile(path)
			if err != nil {
				return usageError(stderr, "%v", err)
			}
			res, err := fix.File(f, lint.CheckFile(f, cfg), opts)
			if err != nil {
				fmt.Fprintf(stderr, "minutelint: %s: %v\n", name, err)
				code = exitUsage
				continue
			}
			for _, s := range res.Skipped {
				fmt.Fprintf(stderr, "%s:%d: %s not fixed: %s\n", name, s.Line, s.RuleID, s.Reason)
			}
			if !res.Changed() {
				continue
			}
			nFixes += len(res.Changes)
			nFiles++
			if *dryRun {
				fmt.Fprint(stdout, fix.Diff(name, res.Old, res.New))
				continue
			}
			if err := writeKeepMode(path, res.New); err != nil {
				fmt.Fprintf(stderr, "minutelint: %v\n", err)
				code = exitUsage
				continue
			}
			for _, c := range res.Changes {
				fmt.Fprintf(stdout, "%s:%d: %s %s\n", name, c.Line, c.RuleID, c.Desc)
			}
		}
	}
	if nSeen == 0 {
		fmt.Fprintf(stderr, "minutelint: no workflow files found\n")
		return code
	}
	verb := "fixed"
	if *dryRun {
		verb = "would fix"
	}
	fmt.Fprintf(stderr, "%s %s in %s\n", verb, plural(nFixes, "finding", "findings"), plural(nFiles, "file", "files"))
	return code
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func writeKeepMode(path string, data []byte) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, st.Mode().Perm())
}
