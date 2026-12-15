package history

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// ruleFix says in a few words what fixing each rule means.
var ruleFix = map[string]string{
	"ML001": "ML001: set timeout-minutes",
	"ML002": "ML002: concurrency with cancel-in-progress",
	"ML003": "ML003: limit push to your default branch",
}

// commas formats 12345 as 12,345.
func commas(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func usd(f float64) string {
	return "$" + strconv.FormatFloat(f, 'f', 2, 64)
}

// Text writes the report as tables.
func Text(w io.Writer, r *Report) error {
	ew := &errWriter{w: w}
	days := int(r.Until.Sub(r.Since).Hours()/24 + 0.5)
	ew.printf("%s, last %d days (%s to %s)\n", r.Repo, days, r.Since.UTC().Format("2006-01-02"), r.Until.UTC().Format("2006-01-02"))
	ew.printf("%s runs, %s jobs, %s billable minutes, about %s\n",
		commas(r.Runs), commas(r.Jobs), commas(r.Minutes), usd(r.Cost))
	if r.Incomplete > 0 {
		if r.Incomplete == 1 {
			ew.printf("(1 run still in progress was left out)\n")
		} else {
			ew.printf("(%d runs still in progress were left out)\n", r.Incomplete)
		}
	}

	if len(r.Workflows) > 0 {
		ew.printf("\n")
		tw := tabwriter.NewWriter(ew, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "Workflow\tRuns\tMinutes\tEst. cost\n")
		for _, s := range r.Workflows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Name, commas(s.Runs), commas(s.Minutes), usd(s.Cost))
		}
		_ = tw.Flush()
	}

	if len(r.Runners) > 0 {
		ew.printf("\n")
		tw := tabwriter.NewWriter(ew, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "Runner\tMinutes\tPer minute\tEst. cost\n")
		for _, s := range r.Runners {
			fmt.Fprintf(tw, "%s\t%s\t$%s\t%s\n", s.Kind, commas(s.Minutes), strconv.FormatFloat(s.Rate, 'f', -1, 64), usd(s.Cost))
		}
		_ = tw.Flush()
	}

	if len(r.TopJobs) > 0 {
		ew.printf("\n")
		tw := tabwriter.NewWriter(ew, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "Top jobs\tRuns\tMinutes\tEst. cost\n")
		for _, s := range r.TopJobs {
			fmt.Fprintf(tw, "%s / %s\t%s\t%s\t%s\n", s.Workflow, s.Job, commas(s.Runs), commas(s.Minutes), usd(s.Cost))
		}
		_ = tw.Flush()
	}

	ew.printf("\n")
	tw := tabwriter.NewWriter(ew, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "Waste\tCount\tMinutes\tEst. cost\tFix\n")
	for _, b := range r.Waste {
		fix := ruleFix[b.Rule]
		if fix == "" {
			fix = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", b.Title, commas(b.Count), commas(b.Minutes), usd(b.Cost), fix)
	}
	_ = tw.Flush()

	ew.printf("\n")
	if len(r.MonthlySave.Rules) == 0 {
		ew.printf("Nothing here that ML001, ML002 or ML003 would have saved.\n")
	} else {
		ew.printf("Fixing %s would save about %s minutes / %s a month",
			joinAnd(r.MonthlySave.Rules), commas(r.MonthlySave.Minutes), usd(r.MonthlySave.Cost))
		if days != 30 {
			ew.printf(" (scaled from %d days)", days)
		}
		ew.printf(".\nRun minutelint on the repo to find where.\n")
	}
	if r.GuessedJobs > 0 {
		if r.GuessedJobs == 1 {
			ew.printf("1 job ran on a runner I couldn't price exactly (a larger or custom runner); it's priced as the standard runner for its OS.\n")
		} else {
			ew.printf("%d jobs ran on runners I couldn't price exactly (larger or custom runners); they're priced as the standard runner for their OS.\n", r.GuessedJobs)
		}
	}
	ew.printf("Costs are estimates at GitHub's list prices (%s, checked %s). They ignore your plan's included minutes and any discounts.\n", r.RatesSource, r.RatesChecked)
	return ew.err
}

func joinAnd(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// JSON writes the report as one indented JSON object.
func JSON(w io.Writer, r *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	n, err := e.w.Write(p)
	e.err = err
	return n, err
}

func (e *errWriter) printf(format string, a ...any) {
	_, _ = fmt.Fprintf(e, format, a...)
}
