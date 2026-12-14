// Package report writes lint results as text, JSON, SARIF or GitHub
// workflow commands.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

// Formats lists the supported --format values.
var Formats = []string{"text", "json", "sarif", "github"}

// Options holds settings that only some formats use.
type Options struct {
	// Color turns on ANSI colours in text output.
	Color bool
	// Version is the minutelint version written into SARIF.
	Version string
}

// Write writes res in the given format.
func Write(w io.Writer, format string, res *lint.Result, opts Options) error {
	switch format {
	case "text":
		return Text(w, res, opts.Color)
	case "json":
		return JSON(w, res)
	case "sarif":
		return SARIF(w, res, opts.Version)
	case "github":
		return GitHub(w, res)
	}
	return fmt.Errorf("unknown format %q (want %s)", format, strings.Join(Formats, ", "))
}

const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiDim    = "\x1b[2m"
	ansiRed    = "\x1b[31m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
)

func paint(on bool, code, s string) string {
	if !on {
		return s
	}
	return code + s + ansiReset
}

func severityColor(s rules.Severity) string {
	switch s {
	case rules.SeverityError:
		return ansiRed
	case rules.SeverityWarning:
		return ansiYellow
	default:
		return ansiCyan
	}
}

// Text writes one line per finding, then a summary:
//
//	.github/workflows/ci.yml:7:3: warning ML001 job "build" has no ... (missing-timeout)
func Text(w io.Writer, res *lint.Result, color bool) error {
	for _, f := range res.Findings {
		_, err := fmt.Fprintf(w, "%s:%d:%d: %s %s %s %s\n",
			paint(color, ansiBold, f.File), f.Line, f.Col,
			paint(color, severityColor(f.Severity), f.Severity.String()),
			paint(color, ansiBold, f.RuleID),
			f.Message,
			paint(color, ansiDim, "("+f.RuleName+")"))
		if err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w, Summary(res))
	return err
}

// Summary is the last line of text output, e.g.
// "3 findings in 2 files (2 warnings, 1 info)".
func Summary(res *lint.Result) string {
	files := plural(len(res.Files), "file", "files")
	if len(res.Findings) == 0 {
		return "no findings in " + files
	}
	c := Count(res.Findings)
	var parts []string
	if n := c[rules.SeverityError]; n > 0 {
		parts = append(parts, plural(n, "error", "errors"))
	}
	if n := c[rules.SeverityWarning]; n > 0 {
		parts = append(parts, plural(n, "warning", "warnings"))
	}
	if n := c[rules.SeverityInfo]; n > 0 {
		parts = append(parts, plural(n, "info", "info"))
	}
	return fmt.Sprintf("%s in %s (%s)",
		plural(len(res.Findings), "finding", "findings"), files, strings.Join(parts, ", "))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Count returns the number of findings per severity.
func Count(fs []rules.Finding) map[rules.Severity]int {
	c := map[rules.Severity]int{}
	for _, f := range fs {
		c[f.Severity]++
	}
	return c
}

type jsonReport struct {
	Files    []string        `json:"files"`
	Findings []rules.Finding `json:"findings"`
	Summary  jsonSummary     `json:"summary"`
}

type jsonSummary struct {
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Info     int `json:"info"`
}

// JSON writes the whole result as one indented JSON object.
func JSON(w io.Writer, res *lint.Result) error {
	c := Count(res.Findings)
	out := jsonReport{
		Files:    res.Files,
		Findings: res.Findings,
		Summary: jsonSummary{
			Errors:   c[rules.SeverityError],
			Warnings: c[rules.SeverityWarning],
			Info:     c[rules.SeverityInfo],
		},
	}
	if out.Files == nil {
		out.Files = []string{}
	}
	if out.Findings == nil {
		out.Findings = []rules.Finding{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
