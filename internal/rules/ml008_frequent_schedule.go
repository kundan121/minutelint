package rules

import (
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

// guarded reports whether every job only runs in one repository.
func guarded(w *actionlint.Workflow) bool {
	return everyJob(w, func(cond string) bool { return strings.Contains(cond, "github.repository") })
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
