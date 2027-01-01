package history

import (
	"math"
	"sort"
	"time"
)

// capMinutes is how long a job runs before GitHub kills it when it has no
// timeout-minutes (360). A job this long almost certainly hit that cap.
const capMinutes = 355

// Options for Analyze.
type Options struct {
	Repo              string
	Since, Until      time.Time
	Rates             Rates
	FixTimeoutMinutes int    // what minutelint fix would set; used for ML001 savings
	DefaultBranch     string // pushes to it are never counted as duplicates
}

// Report is the result of Analyze. Minutes are billable minutes (each job
// rounded up to a whole minute, as GitHub bills).
type Report struct {
	Repo         string         `json:"repo"`
	Since        time.Time      `json:"since"`
	Until        time.Time      `json:"until"`
	Runs         int            `json:"runs"`
	Jobs         int            `json:"jobs"`
	Incomplete   int            `json:"incomplete_runs"` // still running; left out
	Minutes      int            `json:"minutes"`
	Cost         float64        `json:"est_usd"`
	Workflows    []WorkflowStat `json:"workflows"`
	Runners      []RunnerStat   `json:"runners"`
	TopJobs      []JobStat      `json:"top_jobs"`
	Waste        []WasteBucket  `json:"waste"`
	MonthlySave  Saving         `json:"fixable_per_month"`
	GuessedJobs  int            `json:"jobs_with_guessed_runner"`
	Rates        Rates          `json:"rates_usd_per_minute"`
	RatesSource  string         `json:"rates_source"`
	RatesChecked string         `json:"rates_checked"`
}

// WorkflowStat is one workflow's totals.
type WorkflowStat struct {
	Name    string  `json:"name"`
	Path    string  `json:"path"`
	Runs    int     `json:"runs"`
	Minutes int     `json:"minutes"`
	Cost    float64 `json:"est_usd"`
}

// RunnerStat is one runner kind's totals.
type RunnerStat struct {
	Kind    string  `json:"kind"`
	Minutes int     `json:"minutes"`
	Rate    float64 `json:"usd_per_minute"`
	Cost    float64 `json:"est_usd"`
}

// JobStat is one job's totals across runs.
type JobStat struct {
	Workflow string  `json:"workflow"`
	Job      string  `json:"job"`
	Runs     int     `json:"runs"`
	Minutes  int     `json:"minutes"`
	Cost     float64 `json:"est_usd"`
}

// WasteBucket is minutes spent in one wasteful pattern. Rule is the static
// rule whose fix would have saved them, if there is one.
type WasteBucket struct {
	Key     string  `json:"key"`
	Title   string  `json:"title"`
	Rule    string  `json:"rule,omitempty"`
	Count   int     `json:"count"`
	Minutes int     `json:"minutes"`
	Cost    float64 `json:"est_usd"`
}

// Saving is what fixing the rule-backed buckets would save in a 30-day
// month, scaled from the period looked at.
type Saving struct {
	Rules   []string `json:"rules"`
	Minutes int      `json:"minutes"`
	Cost    float64  `json:"est_usd"`
}

// Waste bucket keys.
const (
	WasteSuperseded = "superseded"
	WasteTimeout    = "timeout-cap"
	WasteDuplicate  = "push-and-pr"
	WasteRerun      = "re-runs"
	WasteCancelled  = "cancelled"
)

type pricedJob struct {
	Job
	kind       string
	selfHosted bool // kind is a label rate for some, so it can't tell
	minutes    int
	cost       float64
}

func ceilMinutes(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int(math.Ceil(d.Minutes()))
}

func jobMinutes(j Job) int {
	if j.StartedAt == nil || j.CompletedAt == nil || j.Conclusion == "skipped" {
		return 0
	}
	return ceilMinutes(j.CompletedAt.Sub(*j.StartedAt))
}

// Analyze prices runs and their jobs and sorts waste into buckets. jobs is
// keyed by run ID.
func Analyze(runs []Run, jobs map[int64][]Job, opts Options) *Report {
	rates := opts.Rates
	if rates == nil {
		rates = DefaultRates()
	}
	rep := &Report{
		Repo: opts.Repo, Since: opts.Since, Until: opts.Until,
		Rates: rates, RatesSource: RatesSource, RatesChecked: RatesChecked,
		Workflows: []WorkflowStat{}, Runners: []RunnerStat{}, TopJobs: []JobStat{}, Waste: []WasteBucket{},
	}

	var done []Run
	priced := map[int64][]pricedJob{}
	runMin := map[int64]int{}
	wf := map[int64]*WorkflowStat{}
	runner := map[string]*RunnerStat{}
	type jobKey struct{ wf, job string }
	jobStats := map[jobKey]*JobStat{}

	for _, r := range runs {
		if r.Status != "completed" {
			rep.Incomplete++
			continue
		}
		done = append(done, r)
		w := wf[r.WorkflowID]
		if w == nil {
			w = &WorkflowStat{Name: r.Name, Path: r.Path}
			wf[r.WorkflowID] = w
		}
		w.Runs++
		for _, j := range jobs[r.ID] {
			kind, guessed := Classify(j.Labels)
			selfHosted := kind == KindSelfHosted
			if k, ok := rates.labelKind(j.Labels); ok {
				kind, guessed = k, false
			}
			if guessed && jobMinutes(j) > 0 {
				rep.GuessedJobs++
			}
			p := pricedJob{Job: j, kind: kind, selfHosted: selfHosted, minutes: jobMinutes(j)}
			p.cost = float64(p.minutes) * rates[kind]
			priced[r.ID] = append(priced[r.ID], p)
			rep.Jobs++
			rep.Minutes += p.minutes
			rep.Cost += p.cost
			runMin[r.ID] += p.minutes
			w.Minutes += p.minutes
			w.Cost += p.cost
			rs := runner[kind]
			if rs == nil {
				rs = &RunnerStat{Kind: kind, Rate: rates[kind]}
				runner[kind] = rs
			}
			rs.Minutes += p.minutes
			rs.Cost += p.cost
			k := jobKey{r.Name, j.Name}
			js := jobStats[k]
			if js == nil {
				js = &JobStat{Workflow: r.Name, Job: j.Name}
				jobStats[k] = js
			}
			js.Runs++
			js.Minutes += p.minutes
			js.Cost += p.cost
		}
	}
	rep.Runs = len(done)

	for _, w := range wf {
		rep.Workflows = append(rep.Workflows, *w)
	}
	sort.Slice(rep.Workflows, func(i, j int) bool {
		a, b := rep.Workflows[i], rep.Workflows[j]
		if a.Cost != b.Cost {
			return a.Cost > b.Cost
		}
		if a.Minutes != b.Minutes {
			return a.Minutes > b.Minutes
		}
		return a.Name < b.Name
	})
	for _, r := range runner {
		rep.Runners = append(rep.Runners, *r)
	}
	sort.Slice(rep.Runners, func(i, j int) bool {
		if rep.Runners[i].Minutes != rep.Runners[j].Minutes {
			return rep.Runners[i].Minutes > rep.Runners[j].Minutes
		}
		return rep.Runners[i].Kind < rep.Runners[j].Kind
	})
	for _, js := range jobStats {
		if js.Minutes > 0 {
			rep.TopJobs = append(rep.TopJobs, *js)
		}
	}
	sort.Slice(rep.TopJobs, func(i, j int) bool {
		a, b := rep.TopJobs[i], rep.TopJobs[j]
		if a.Minutes != b.Minutes {
			return a.Minutes > b.Minutes
		}
		if a.Workflow != b.Workflow {
			return a.Workflow < b.Workflow
		}
		return a.Job < b.Job
	})
	if len(rep.TopJobs) > 10 {
		rep.TopJobs = rep.TopJobs[:10]
	}

	buckets := map[string]*WasteBucket{
		WasteSuperseded: {Key: WasteSuperseded, Title: "PR runs that kept going after a newer push", Rule: "ML002"},
		WasteTimeout:    {Key: WasteTimeout, Title: "Jobs that ran into the 6-hour cap", Rule: "ML001"},
		WasteDuplicate:  {Key: WasteDuplicate, Title: "Push runs of a commit that also ran as a PR", Rule: "ML003"},
		WasteRerun:      {Key: WasteRerun, Title: "Earlier attempts of re-run jobs"},
		WasteCancelled:  {Key: WasteCancelled, Title: "Cancelled runs (minutes already spent)"},
	}
	add := func(key string, minutes int, cost float64) {
		b := buckets[key]
		b.Count++
		b.Minutes += minutes
		b.Cost += cost
	}

	// Final-attempt jobs only, for the per-run buckets; earlier attempts
	// go to re-runs. Returns indexes into priced[r.ID].
	final := func(r Run) []int {
		var out []int
		for i, p := range priced[r.ID] {
			if p.RunAttempt == 0 || p.RunAttempt >= r.RunAttempt {
				out = append(out, i)
			}
		}
		return out
	}

	// claimed is how many of a job's minutes a rule-backed bucket already
	// counts, so the timeout bucket doesn't count them again.
	type jobRef struct {
		run int64
		i   int
	}
	claimed := map[jobRef]int{}

	for _, r := range done {
		for _, p := range priced[r.ID] {
			if p.RunAttempt > 0 && p.RunAttempt < r.RunAttempt && p.minutes > 0 {
				add(WasteRerun, p.minutes, p.cost)
			}
		}
		if r.Conclusion == "cancelled" {
			var m int
			var c float64
			for _, i := range final(r) {
				m += priced[r.ID][i].minutes
				c += priced[r.ID][i].cost
			}
			add(WasteCancelled, m, c)
		}
	}

	isPR := func(r Run) bool { return r.Event == "pull_request" || r.Event == "pull_request_target" }

	// Superseded: a PR run still going when a newer commit's run of the
	// same workflow on the same branch of the same head repo started.
	// cancel-in-progress keyed on github.ref is per PR, so two forks that
	// both use "patch-1" are different groups. With it, the minutes after
	// that point wouldn't have been spent.
	type group struct {
		wf       int64
		headRepo int64
		branch   string
		event    string
	}
	groups := map[group][]Run{}
	for _, r := range done {
		if isPR(r) {
			k := group{r.WorkflowID, r.HeadRepository.ID, r.HeadBranch, r.Event}
			groups[k] = append(groups[k], r)
		}
	}
	for _, rs := range groups {
		sort.Slice(rs, func(i, j int) bool { return rs[i].CreatedAt.Before(rs[j].CreatedAt) })
		for i, r := range rs {
			if r.Conclusion == "cancelled" {
				continue
			}
			var next *Run
			for k := i + 1; k < len(rs); k++ {
				if rs[k].HeadSHA != r.HeadSHA {
					next = &rs[k]
					break
				}
			}
			if next == nil || !next.CreatedAt.Before(r.UpdatedAt) {
				continue
			}
			var m int
			var c float64
			for _, i := range final(r) {
				p := priced[r.ID][i]
				if p.StartedAt == nil || p.CompletedAt == nil || p.minutes == 0 || !p.CompletedAt.After(next.CreatedAt) {
					continue
				}
				from := *p.StartedAt
				if next.CreatedAt.After(from) {
					from = next.CreatedAt
				}
				jm := min(ceilMinutes(p.CompletedAt.Sub(from)), p.minutes)
				claimed[jobRef{r.ID, i}] += jm
				m += jm
				c += float64(jm) * rates[p.kind]
			}
			if m > 0 {
				add(WasteSuperseded, m, c)
			}
		}
	}

	// Duplicates: a push run of a commit that also ran as a pull_request
	// for the same workflow, from the same branch of the same repo. ML003
	// suggests limiting push to the default branch, so that push run is the
	// waste. A push to the default branch would still run after the fix, so it
	// doesn't count, even when a PR was opened from that branch. A push after
	// a fast-forward or rebase merge has the PR's SHA but a different branch,
	// so it doesn't count either.
	type shaKey struct {
		wf  int64
		sha string
	}
	bySHA := map[shaKey][]Run{}
	for _, r := range done {
		if r.HeadSHA != "" {
			k := shaKey{r.WorkflowID, r.HeadSHA}
			bySHA[k] = append(bySHA[k], r)
		}
	}
	for _, rs := range bySHA {
		for _, r := range rs {
			if r.Event != "push" || runMin[r.ID] == 0 || r.HeadBranch == opts.DefaultBranch {
				continue
			}
			dup := false
			for _, pr := range rs {
				if isPR(pr) && pr.HeadBranch == r.HeadBranch && pr.HeadRepository.ID == r.HeadRepository.ID {
					dup = true
					break
				}
			}
			if !dup {
				continue
			}
			var m int
			var c float64
			for _, i := range final(r) {
				p := priced[r.ID][i]
				claimed[jobRef{r.ID, i}] += p.minutes
				m += p.minutes
				c += p.cost
			}
			add(WasteDuplicate, m, c)
		}
	}

	// Timeout: jobs that ran into GitHub's 6-hour cap. A timeout would have
	// stopped them at FixTimeoutMinutes. Minutes the superseded or duplicate
	// bucket already counts are left out, so one job is never saved twice.
	// Self-hosted jobs are left out: their cap is 5 days, so 6 hours isn't
	// a sign of a missing timeout.
	for _, r := range done {
		for i, p := range priced[r.ID] {
			if p.minutes < capMinutes || p.selfHosted {
				continue
			}
			saved := p.minutes - claimed[jobRef{r.ID, i}] - opts.FixTimeoutMinutes
			if saved <= 0 {
				continue
			}
			add(WasteTimeout, saved, float64(saved)*rates[p.kind])
		}
	}

	for _, k := range []string{WasteSuperseded, WasteTimeout, WasteDuplicate, WasteRerun, WasteCancelled} {
		rep.Waste = append(rep.Waste, *buckets[k])
	}

	days := opts.Until.Sub(opts.Since).Hours() / 24
	scale := 1.0
	if days > 0 {
		scale = 30 / days
	}
	rep.MonthlySave.Rules = []string{}
	for _, b := range rep.Waste {
		if b.Rule == "" || b.Minutes == 0 {
			continue
		}
		rep.MonthlySave.Rules = append(rep.MonthlySave.Rules, b.Rule)
		rep.MonthlySave.Minutes += b.Minutes
		rep.MonthlySave.Cost += b.Cost
	}
	rep.MonthlySave.Minutes = int(math.Round(float64(rep.MonthlySave.Minutes) * scale))
	rep.MonthlySave.Cost *= scale
	return rep
}
