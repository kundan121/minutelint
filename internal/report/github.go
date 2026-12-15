package report

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

// GitHub writes one workflow command per finding, which GitHub Actions turns
// into an annotation on the file and line:
//
//	::warning file=.github/workflows/ci.yml,line=7,col=3,title=ML001 missing-timeout::job "build" has no ...
//
// It writes nothing when there are no findings.
func GitHub(w io.Writer, res *lint.Result) error {
	for _, f := range res.Findings {
		props := []string{"file=" + escapeProperty(filepath.ToSlash(f.File))}
		if f.Line > 0 {
			props = append(props, fmt.Sprintf("line=%d", f.Line))
			if f.Col > 0 {
				props = append(props, fmt.Sprintf("col=%d", f.Col))
			}
		}
		props = append(props, "title="+escapeProperty(f.RuleID+" "+f.RuleName))
		msg := f.Message
		if f.Why != "" {
			msg += "\n" + f.Why
		}
		if _, err := fmt.Fprintf(w, "::%s %s::%s\n", githubLevel(f.Severity), strings.Join(props, ","), escapeData(msg)); err != nil {
			return err
		}
	}
	return nil
}

// githubLevel maps a severity to a workflow command. GitHub has no "info";
// "notice" is the closest.
func githubLevel(s rules.Severity) string {
	switch s {
	case rules.SeverityError:
		return "error"
	case rules.SeverityWarning:
		return "warning"
	}
	return "notice"
}

// escapeData and escapeProperty follow the escaping in @actions/core
// (packages/core/src/command.ts).
func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func escapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}
