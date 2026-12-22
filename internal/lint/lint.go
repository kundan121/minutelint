// Package lint runs the rules over workflow files and applies the config
// and inline ignore comments.
package lint

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kundan121/minutelint/internal/config"
	"github.com/kundan121/minutelint/internal/load"
	"github.com/kundan121/minutelint/internal/rules"
)

// Parse errors are reported under this pseudo-rule. It can't be disabled:
// a file we can't parse is a file we didn't check.
const (
	SyntaxRuleID   = "ML000"
	SyntaxRuleName = "syntax-error"
)

// Result is the outcome of a run.
type Result struct {
	// Files are the workflow files that were checked.
	Files []string
	// Findings are sorted by file, line, column and rule.
	Findings []rules.Finding
}

// Run finds workflow files under each path and checks them.
func Run(paths []string, cfg *config.Config) (*Result, error) {
	res := &Result{Findings: []rules.Finding{}}
	seen := map[string]bool{}
	for _, p := range paths {
		files, err := load.Find(p)
		if err != nil {
			return nil, err
		}
		for _, path := range files {
			key := filepath.Clean(path)
			if seen[key] || cfg.Ignored(path) {
				continue
			}
			seen[key] = true
			f, err := load.ReadFile(path)
			if err != nil {
				return nil, err
			}
			res.Files = append(res.Files, filepath.ToSlash(path))
			res.Findings = append(res.Findings, CheckFile(f, cfg)...)
		}
	}
	Sort(res.Findings)
	return res, nil
}

// CheckSource checks one workflow held in memory, such as one pasted into
// the web page. path is only used to name the file. hasDocs stands in for the
// repo that ML006 would otherwise look at.
func CheckSource(path string, src []byte, hasDocs bool, cfg *config.Config) *Result {
	f := load.Parse(path, src)
	f.HasDocs = &hasDocs
	res := &Result{
		Files:    []string{filepath.ToSlash(path)},
		Findings: append([]rules.Finding{}, CheckFile(f, cfg)...),
	}
	Sort(res.Findings)
	return res
}

// CheckFile runs every enabled rule on one file.
func CheckFile(f *load.File, cfg *config.Config) []rules.Finding {
	if f.Workflow == nil || len(f.Errors) > 0 {
		// Rules on a half-parsed tree would report nonsense.
		out := make([]rules.Finding, 0, len(f.Errors))
		for _, e := range f.Errors {
			out = append(out, rules.Finding{
				RuleID:   SyntaxRuleID,
				RuleName: SyntaxRuleName,
				Severity: rules.SeverityError,
				File:     filepath.ToSlash(f.Path),
				Line:     e.Line,
				Col:      e.Column,
				Message:  e.Message,
				Why:      "minutelint can't check a workflow it can't parse.",
			})
		}
		return out
	}
	ign := parseIgnores(f)
	settings := cfg.RuleSettings()
	var out []rules.Finding
	for _, r := range rules.All() {
		if cfg.Disabled(r.ID()) || ign.file[r.ID()] || ign.fileAll {
			continue
		}
		for _, fd := range r.Check(f, settings) {
			if ign.covers(fd) {
				continue
			}
			fd.Severity = cfg.SeverityFor(r.ID(), fd.Severity)
			out = append(out, fd)
		}
	}
	return out
}

// Sort orders findings by file, line, column, then rule ID.
func Sort(fs []rules.Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return a.RuleID < b.RuleID
	})
}

// Inline ignores:
//
//	publish: # minutelint:ignore ML001
//	# minutelint:ignore ML004, no-dependency-cache   (applies to the next line)
//	# minutelint:ignore                              (every rule)
//	# minutelint:ignore-file ML005                   (whole file)
var ignoreRe = regexp.MustCompile(`#\s*minutelint:ignore(-file)?\b([^#]*)`)

type ignores struct {
	lines   map[int]map[string]bool // line -> rule IDs ("*" = all)
	file    map[string]bool
	fileAll bool
}

func parseIgnores(f *load.File) ignores {
	ign := ignores{lines: map[int]map[string]bool{}, file: map[string]bool{}}
	for i, line := range f.Lines() {
		m := ignoreRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ids, words := ruleIDs(m[2])
		if words && len(ids) == 0 {
			// Only unknown words (a typo?): ignore nothing, so the finding stays visible.
			continue
		}
		if m[1] == "-file" {
			if len(ids) == 0 {
				ign.fileAll = true
			}
			for _, id := range ids {
				ign.file[id] = true
			}
			continue
		}
		n := i + 1
		// A comment on its own line applies to the next line.
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			n++
		}
		set := ign.lines[n]
		if set == nil {
			set = map[string]bool{}
			ign.lines[n] = set
		}
		if len(ids) == 0 {
			set["*"] = true
		}
		for _, id := range ids {
			set[id] = true
		}
	}
	return ign
}

// ruleIDs turns "ML001, no-dependency-cache" into rule IDs. Unknown words
// are dropped so a trailing explanation doesn't break the comment. words
// reports whether there was any text at all.
func ruleIDs(s string) (ids []string, words bool) {
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		words = true
		if r, ok := rules.Lookup(w); ok {
			ids = append(ids, r.ID())
		}
	}
	return ids, words
}

func (ign ignores) covers(fd rules.Finding) bool {
	set := ign.lines[fd.Line]
	return set["*"] || set[fd.RuleID]
}
