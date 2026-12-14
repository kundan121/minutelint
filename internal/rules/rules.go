// Package rules holds minutelint's checks. Each rule lives in its own file
// and reports Findings against a parsed workflow.
package rules

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

// Severity of a finding. The zero value means "none" and is only used for
// --fail-on.
type Severity int

// Severities, lowest first.
const (
	SeverityNone Severity = iota
	SeverityInfo
	SeverityWarning
	SeverityError
)

var severityNames = [...]string{"none", "info", "warning", "error"}

func (s Severity) String() string {
	if s < 0 || int(s) >= len(severityNames) {
		return fmt.Sprintf("Severity(%d)", int(s))
	}
	return severityNames[s]
}

// MarshalText makes severities show up as words in JSON.
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// ParseSeverity parses "error", "warning", "info" or "none".
func ParseSeverity(s string) (Severity, error) {
	for i, n := range severityNames {
		if strings.EqualFold(strings.TrimSpace(s), n) {
			return Severity(i), nil
		}
	}
	return SeverityNone, fmt.Errorf("unknown severity %q (want error, warning, info or none)", s)
}

// Finding is one problem in one workflow file.
type Finding struct {
	RuleID             string   `json:"rule_id"`
	RuleName           string   `json:"rule_name"`
	Severity           Severity `json:"severity"`
	File               string   `json:"file"`
	Line               int      `json:"line"`
	Col                int      `json:"col"`
	Message            string   `json:"message"`
	Why                string   `json:"why"`
	FixAvailable       bool     `json:"fix_available"`
	EstMinutesPerMonth *float64 `json:"est_minutes_per_month,omitempty"`
}

// Rule is one check.
type Rule interface {
	// ID is the stable rule ID, e.g. ML001.
	ID() string
	// Name is the short kebab-case name, e.g. missing-timeout.
	Name() string
	// DefaultSeverity is used unless the config overrides it.
	DefaultSeverity() Severity
	// Summary is a one-line description for --list-rules and docs.
	Summary() string
	// Check returns findings for one parsed, error-free workflow.
	Check(f *load.File, s Settings) []Finding
}

// meta carries the fields every rule shares.
type meta struct {
	id       string
	name     string
	severity Severity
	summary  string
	why      string
	fixable  bool
}

func (m meta) ID() string                { return m.id }
func (m meta) Name() string              { return m.name }
func (m meta) DefaultSeverity() Severity { return m.severity }
func (m meta) Summary() string           { return m.summary }

func (m meta) at(f *load.File, pos *actionlint.Pos, format string, args ...any) Finding {
	fd := Finding{
		RuleID:       m.id,
		RuleName:     m.name,
		Severity:     m.severity,
		File:         filepath.ToSlash(f.Path),
		Message:      fmt.Sprintf(format, args...),
		Why:          m.why,
		FixAvailable: m.fixable,
	}
	if pos != nil {
		fd.Line, fd.Col = pos.Line, pos.Col
	}
	return fd
}

// All returns every rule in ID order.
func All() []Rule {
	return []Rule{
		missingTimeout,
		noConcurrencyCancel,
		duplicateTriggers,
		noDependencyCache,
		expensiveRunner,
		noPathFilter,
		matrixExplosion,
		frequentSchedule,
		fullHistoryCheckout,
		timeoutTooHigh,
	}
}

// Lookup finds a rule by ID (ML001) or name (missing-timeout), ignoring case.
func Lookup(idOrName string) (Rule, bool) {
	for _, r := range All() {
		if strings.EqualFold(r.ID(), idOrName) || strings.EqualFold(r.Name(), idOrName) {
			return r, true
		}
	}
	return nil, false
}

// jobs returns the workflow's jobs in source order.
func jobs(w *actionlint.Workflow) []*actionlint.Job {
	out := make([]*actionlint.Job, 0, len(w.Jobs))
	for _, j := range w.Jobs {
		if j != nil && j.ID != nil {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID.Pos.IsBefore(out[b].ID.Pos) })
	return out
}

// webhook returns the first webhook event with one of the given names.
func webhook(w *actionlint.Workflow, names ...string) *actionlint.WebhookEvent {
	for _, e := range w.On {
		h, ok := e.(*actionlint.WebhookEvent)
		if !ok || h.Hook == nil {
			continue
		}
		for _, n := range names {
			if h.Hook.Value == n {
				return h
			}
		}
	}
	return nil
}

// actionSteps returns the uses: steps of a job.
func actionSteps(j *actionlint.Job) []*actionlint.ExecAction {
	var out []*actionlint.ExecAction
	for _, s := range j.Steps {
		if a, ok := s.Exec.(*actionlint.ExecAction); ok && a.Uses != nil {
			out = append(out, a)
		}
	}
	return out
}

// inputValue returns the string value of a with: input, and whether it is set.
func inputValue(a *actionlint.ExecAction, name string) (string, bool) {
	in, ok := a.Inputs[name]
	if !ok || in == nil || in.Value == nil {
		return "", false
	}
	return strings.TrimSpace(in.Value.Value), true
}
