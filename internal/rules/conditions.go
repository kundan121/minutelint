package rules

import (
	"regexp"
	"slices"
	"strings"

	"github.com/rhysd/actionlint"
)

// These read if: conditions as text. They only answer yes when every
// alternative of an || chain says so, and don't try to evaluate anything else.

var (
	eventIs    = regexp.MustCompile(`github\.event_name\s*==\s*'([a-z_]+)'`)
	eventIsNot = regexp.MustCompile(`github\.event_name\s*!=\s*'([a-z_]+)'`)
)

// spaceAfterNot matches the gap in "! x", which means the same as "!x".
var spaceAfterNot = regexp.MustCompile(`!\s+`)

var triggerContext = regexp.MustCompile(`github\.event_name|pull_request\.head\.repo`)

// negatesTrigger reports whether a !( ... ) group in cond covers the event name
// or the head repo. That turns a comparison inside into its opposite, so such
// conditions aren't read. !(cancelled()) and the like don't matter.
func negatesTrigger(cond string) bool {
	for {
		i := strings.Index(cond, "!(")
		if i < 0 {
			return false
		}
		cond = cond[i+2:]
		if triggerContext.MatchString(group(cond)) {
			return true
		}
	}
}

// group returns s up to the ) that closes an already open (, skipping quoted
// strings, or all of s if there is none.
func group(s string) string {
	depth, quoted := 1, false
	for i, c := range s {
		switch {
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				return s[:i]
			}
		}
	}
	return s
}

func everyAlternative(cond string, re *regexp.Regexp, match func(event string) bool) bool {
	cond = spaceAfterNot.ReplaceAllString(cond, "!")
	if cond == "" || negatesTrigger(cond) {
		return false
	}
	for _, alt := range strings.Split(cond, "||") {
		found := false
		for _, m := range re.FindAllStringSubmatch(alt, -1) {
			found = found || match(m[1])
		}
		if !found {
			return false
		}
	}
	return true
}

// onlyOn reports whether the condition limits a job to the given events.
func onlyOn(cond string, events ...string) bool {
	return everyAlternative(cond, eventIs, func(e string) bool { return slices.Contains(events, e) })
}

// neverOn reports whether the condition rules an event out.
func neverOn(cond, event string) bool {
	return everyAlternative(cond, eventIsNot, func(e string) bool { return e == event })
}

// statusCheck matches if: conditions that let a job run after a job it
// needs was skipped: always(), failure(), cancelled() and !cancelled().
// Function names in expressions are case-insensitive, so Always() counts too.
var statusCheck = regexp.MustCompile(`(?i)\b(always|failure|cancelled)\s*\(`)

// everyJob reports whether each job's if: passes test. A job also passes if
// every job it needs does (when those are skipped, it's skipped too). That
// second part doesn't hold when the job's if: uses a status check like
// always().
func everyJob(w *actionlint.Workflow, test func(cond string) bool) bool {
	js := jobs(w)
	if len(js) == 0 {
		return false
	}
	memo := map[string]bool{}
	visiting := map[string]bool{}
	var passes func(id string) bool
	passes = func(id string) bool {
		if v, ok := memo[id]; ok {
			return v
		}
		j := w.Jobs[id]
		if j == nil || visiting[id] {
			return false
		}
		visiting[id] = true
		ok := j.If != nil && test(j.If.Value)
		if !ok && len(j.Needs) > 0 && (j.If == nil || !statusCheck.MatchString(j.If.Value)) {
			ok = true
			for _, n := range j.Needs {
				if n == nil || !passes(strings.ToLower(n.Value)) {
					ok = false
					break
				}
			}
		}
		visiting[id] = false
		memo[id] = ok
		return ok
	}
	for _, j := range js {
		if !passes(strings.ToLower(j.ID.Value)) {
			return false
		}
	}
	return true
}
