package rules

import (
	"regexp"
	"strings"
	"time"

	"github.com/rhysd/actionlint"
	"github.com/robfig/cron/v3"

	"github.com/kundan121/minutelint/internal/load"
)

type frequentScheduleRule struct{ meta }

var frequentSchedule = &frequentScheduleRule{meta{
	id:       "ML008",
	name:     "frequent-schedule",
	severity: SeverityWarning,
	summary:  "schedule runs very often, or forks can run it too",
	why: "A cron every few minutes adds up to thousands of runs a month. And without an " +
		"if: github.repository == 'owner/repo' guard, every fork that turns Actions on runs the schedule as well.",
}}

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// minInterval returns the shortest gap between runs of a cron spec, looking
// at one week of runs. ok is false if the spec doesn't parse.
func minInterval(spec string) (time.Duration, bool) {
	sched, err := cronParser.Parse(spec)
	if err != nil {
		return 0, false
	}
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC) // a Monday
	end := start.Add(8 * 24 * time.Hour)
	prev := sched.Next(start.Add(-time.Minute))
	shortest := time.Duration(0)
	for i := 0; i < 20000; i++ {
		next := sched.Next(prev)
		if next.IsZero() || next.After(end) {
			break
		}
		if gap := next.Sub(prev); shortest == 0 || gap < shortest {
			shortest = gap
		}
		prev = next
	}
	return shortest, shortest > 0
}

// statusCheck matches if: conditions that let a job run after a job it
// needs was skipped: always(), failure(), cancelled() and !cancelled().
// Function names in expressions are case-insensitive, so Always() counts too.
var statusCheck = regexp.MustCompile(`(?i)\b(always|failure|cancelled)\s*\(`)

// guarded reports whether every job only runs in one repository. A job
// counts as guarded if its own if: checks github.repository, or if every job
// it needs is guarded (when those are skipped, it's skipped too). The second
// part doesn't hold when the job's if: uses a status check like always().
func guarded(w *actionlint.Workflow) bool {
	js := jobs(w)
	if len(js) == 0 {
		return false
	}
	memo := map[string]bool{}
	visiting := map[string]bool{}
	var jobGuarded func(id string) bool
	jobGuarded = func(id string) bool {
		if v, ok := memo[id]; ok {
			return v
		}
		j := w.Jobs[id]
		if j == nil || visiting[id] {
			return false
		}
		visiting[id] = true
		ok := j.If != nil && strings.Contains(j.If.Value, "github.repository")
		if !ok && len(j.Needs) > 0 && (j.If == nil || !statusCheck.MatchString(j.If.Value)) {
			ok = true
			for _, n := range j.Needs {
				if n == nil || !jobGuarded(strings.ToLower(n.Value)) {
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
		if !jobGuarded(strings.ToLower(j.ID.Value)) {
			return false
		}
	}
	return true
}

// GitHub doesn't run schedules more often than every 5 minutes.
const githubMinSchedule = 5 * time.Minute

func (r *frequentScheduleRule) Check(f *load.File, s Settings) []Finding {
	var out []Finding
	for _, e := range f.Workflow.On {
		sched, ok := e.(*actionlint.ScheduledEvent)
		if !ok {
			continue
		}
		for _, entry := range sched.Schedules {
			if entry == nil || entry.Cron == nil {
				continue
			}
			gap, ok := minInterval(entry.Cron.Value)
			if !ok || gap >= time.Duration(s.ScheduleMinInterval)*time.Minute {
				continue
			}
			out = append(out, r.at(f, entry.Cron.Pos,
				"cron %q runs every %d minutes at its fastest (limit %d), up to %d runs a day",
				entry.Cron.Value, int(gap.Minutes()), s.ScheduleMinInterval, int((24*time.Hour)/max(gap, githubMinSchedule))))
		}
		if !guarded(f.Workflow) {
			fd := r.at(f, sched.Pos,
				"scheduled workflow has no if: github.repository == 'owner/repo' guard on its jobs, so forks with Actions enabled run it too")
			// Very common and only costs fork owners, so this half is info.
			fd.Severity = SeverityInfo
			out = append(out, fd)
		}
	}
	return out
}
