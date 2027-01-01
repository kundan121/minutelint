package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kundan121/minutelint/internal/config"
	"github.com/kundan121/minutelint/internal/history"
)

const historyUsage = `Usage: minutelint history --repo owner/name [flags]

Reads the repo's recent workflow runs from the GitHub API (read-only) and
estimates the minutes and dollars they used, and how much went to runs
that ML001, ML002 and ML003 would have prevented.

The token comes from GITHUB_TOKEN or GH_TOKEN. Public repos work without
one, but the API then allows only 60 requests an hour, and history makes one
request per run. Costs are estimates at GitHub's list prices; they ignore
your plan's included minutes.

Flags:
`

// now is replaced in tests.
var now = time.Now

func runHistory(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("minutelint history", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, historyUsage)
		fs.PrintDefaults()
	}
	repo := fs.String("repo", "", "repository as owner/name (required)")
	days := fs.Int("days", 30, "how many days back to look")
	format := fs.String("format", "text", "output format: text or json")
	maxRuns := fs.Int("max-runs", 1000, "stop after this many runs (the API returns at most 1000)")
	ratesFlag := fs.String("rates", "", "override USD per minute by runner kind or label, e.g. linux=0.008,label:my-16-core=0.042")
	apiURL := fs.String("api-url", history.DefaultAPI, "GitHub API base URL (for GitHub Enterprise Server)")
	quiet := fs.Bool("quiet", false, "don't print progress on stderr")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitClean
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		return usageError(stderr, "history: unexpected argument %q", fs.Arg(0))
	}
	owner, name, err := history.SplitRepo(*repo)
	if err != nil {
		return usageError(stderr, "history: --repo: %v", err)
	}
	if *days < 1 || *days > 400 {
		return usageError(stderr, "history: --days must be between 1 and 400")
	}
	if *maxRuns < 1 {
		return usageError(stderr, "history: --max-runs must be at least 1")
	}
	if *format != "text" && *format != "json" {
		return usageError(stderr, "history: unknown --format %q (want text or json)", *format)
	}
	rates, err := history.ParseRates(*ratesFlag)
	if err != nil {
		return usageError(stderr, "history: --rates: %v", err)
	}
	// Only the settings block matters here (fix-timeout-minutes for the
	// ML001 estimate). A config is optional.
	cfg := &config.Config{}
	if p, ok := config.Find("."); ok {
		if cfg, err = config.Load(p); err != nil {
			return usageError(stderr, "config: %v", err)
		}
	}

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	client := &history.Client{BaseURL: *apiURL, Token: token, UserAgent: "minutelint/" + version}
	until := now().UTC()
	since := until.Add(-time.Duration(*days) * 24 * time.Hour)

	var progress func(int, int)
	if !*quiet {
		progress = func(done, total int) {
			if done == total || done%25 == 0 {
				fmt.Fprintf(stderr, "minutelint: fetched jobs for %d of %d runs\n", done, total)
			}
		}
	}
	runs, jobs, err := history.Collect(context.Background(), client, owner, name, since, *maxRuns, progress)
	if err != nil {
		fmt.Fprintf(stderr, "minutelint: %v\n", err)
		return exitUsage
	}
	if len(runs) >= *maxRuns {
		fmt.Fprintf(stderr, "minutelint: stopped at %d runs (--max-runs); totals cover only those, and the monthly saving is scaled from the full %d days, so it comes out low\n", len(runs), *days)
	}
	branch, err := client.DefaultBranch(context.Background(), owner, name)
	if err != nil {
		fmt.Fprintf(stderr, "minutelint: %v\n", err)
		return exitUsage
	}
	rep := history.Analyze(runs, jobs, history.Options{
		Repo: owner + "/" + name, Since: since, Until: until,
		Rates: rates, FixTimeoutMinutes: cfg.RuleSettings().FixTimeoutMinutes,
		DefaultBranch: branch,
	})
	if *format == "json" {
		err = history.JSON(stdout, rep)
	} else {
		err = history.Text(stdout, rep)
	}
	if err != nil {
		fmt.Fprintf(stderr, "minutelint: %v\n", err)
		return exitUsage
	}
	return exitClean
}
