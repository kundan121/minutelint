// Command scan runs a survey of public repos: it picks popular, active,
// non-fork repos, downloads only their .github/workflows files, and turns
// minutelint's JSON output into totals.
//
//	go run ./scripts/scan fetch  -out /data -n 1000 -date 2026-12-22
//	(cd /data && minutelint --format json --fail-on none repos/* > findings.json)
//	    # use a released minutelint, e.g. go install .../cmd/minutelint@v0.1.1
//	go run ./scripts/scan report -data /data
//	go run ./scripts/scan sample -data /data -rule ML002 -n 30
//
// fetch needs a token in GITHUB_TOKEN. It only reads.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

// Repo is one scanned repository. repos.json names projects, so it stays
// with the data and is not part of any published result.
type Repo struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Stars    int      `json:"stars"`
	PushedAt string   `json:"pushed_at"`
	Commit   string   `json:"commit"`
	Files    int      `json:"files"`
	Skipped  []string `json:"skipped,omitempty"`
}

// Selection records how the repos were picked.
type Selection struct {
	Date       string `json:"date"`
	Query      string `json:"query"`
	Candidates int    `json:"candidates"`
	NoWorkflow int    `json:"no_workflow"`
	Failed     int    `json:"failed"`
	Selected   int    `json:"selected"`
	MaxStars   int    `json:"max_stars"`
	MinStars   int    `json:"min_stars"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: scan fetch|report|sample [flags]")
		os.Exit(2)
	}
	cmds := map[string]func([]string) error{"fetch": fetch, "report": report, "sample": sample}
	cmd, ok := cmds[os.Args[1]]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
	if err := cmd(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// graphql runs one query. Partial errors (a repo that vanished, say) leave
// that field null and are not fatal.
func graphql(token, query string, out any) error {
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return err
	}
	var last error
	for attempt := range 5 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt*attempt) * 5 * time.Second)
		}
		req, err := http.NewRequest(http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", "minutelint-scan")
		client := &http.Client{Timeout: 5 * time.Minute}
		res, err := client.Do(req)
		if err != nil {
			last = err
			fmt.Fprintln(os.Stderr, "retrying:", err)
			continue
		}
		raw, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			last = err
			fmt.Fprintln(os.Stderr, "retrying:", err)
			continue
		}
		if res.StatusCode != http.StatusOK {
			last = fmt.Errorf("github: %s", res.Status)
			fmt.Fprintln(os.Stderr, "retrying:", last)
			if wait := res.Header.Get("Retry-After"); wait != "" {
				if d, err := time.ParseDuration(wait + "s"); err == nil {
					time.Sleep(d)
				}
			}
			continue
		}
		var env struct {
			Data   json.RawMessage `json:"data"`
			Errors []struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			last = err
			continue
		}
		var bad error
		for _, e := range env.Errors {
			if e.Type != "NOT_FOUND" {
				bad = errors.New("github: " + e.Message)
			}
		}
		if bad == nil && (len(env.Data) == 0 || string(env.Data) == "null") {
			bad = errors.New("github: empty response")
		}
		if bad != nil {
			last = bad
			fmt.Fprintln(os.Stderr, "retrying:", bad)
			continue
		}
		return json.Unmarshal(env.Data, out)
	}
	return last
}

type candidate struct {
	NameWithOwner string `json:"nameWithOwner"`
	Stars         int    `json:"stargazerCount"`
	PushedAt      string `json:"pushedAt"`
}

type repoData struct {
	DefaultBranchRef *struct {
		Target struct {
			OID string `json:"oid"`
		} `json:"target"`
	} `json:"defaultBranchRef"`
	Object *struct {
		Entries []struct {
			Name   string `json:"name"`
			Type   string `json:"type"`
			Mode   int    `json:"mode"`
			Object *struct {
				Text        *string `json:"text"`
				IsTruncated bool    `json:"isTruncated"`
			} `json:"object"`
		} `json:"entries"`
	} `json:"object"`
}

const symlinkMode = 0o120000

func fetch(args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ExitOnError)
	out := fs.String("out", "", "data directory (must be empty)")
	n := fs.Int("n", 1000, "number of repos with workflows to collect")
	date := fs.String("date", time.Now().UTC().Format(time.DateOnly), "scan date")
	days := fs.Int("active-days", 90, "a repo is active if pushed within this many days")
	if err := fs.Parse(args); err != nil {
		return err
	}
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" || *out == "" {
		return errors.New("fetch needs -out and GITHUB_TOKEN")
	}
	day, err := time.Parse(time.DateOnly, *date)
	if err != nil {
		return err
	}
	if err := checkEmpty(*out); err != nil {
		return err
	}
	base := fmt.Sprintf("is:public fork:false archived:false mirror:false pushed:>=%s",
		day.AddDate(0, 0, -*days).Format(time.DateOnly))
	sel := Selection{Date: *date, Query: base + " sort:stars-desc"}
	var repos []Repo
	seen := map[string]bool{}
	maxStars := 0 // 0: no upper bound yet

	for len(repos) < *n {
		stars := "stars:>=100"
		if maxStars > 0 {
			stars = fmt.Sprintf("stars:100..%d", maxStars)
		}
		cursor, lowest, fresh := "", 0, 0
		for len(repos) < *n {
			after := ""
			if cursor != "" {
				after = fmt.Sprintf(", after: %q", cursor)
			}
			var page struct {
				Search struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []candidate `json:"nodes"`
				} `json:"search"`
			}
			q := fmt.Sprintf(`query { search(type: REPOSITORY, first: 50, query: %q%s) {
				pageInfo { hasNextPage endCursor }
				nodes { ... on Repository { nameWithOwner stargazerCount pushedAt } } } }`,
				base+" "+stars+" sort:stars-desc", after)
			if err := graphql(token, q, &page); err != nil {
				return err
			}
			var batch []candidate
			for _, c := range page.Search.Nodes {
				lowest = c.Stars
				if c.NameWithOwner != "" && !seen[c.NameWithOwner] {
					seen[c.NameWithOwner] = true
					batch = append(batch, c)
					fresh++
				}
			}
			for len(batch) > 0 && len(repos) < *n {
				k := min(5, len(batch))
				if err := fetchBatch(token, *out, batch[:k], *n, &sel, &repos); err != nil {
					return err
				}
				batch = batch[k:]
			}
			fmt.Fprintf(os.Stderr, "candidates %d, selected %d, at %d stars\n", sel.Candidates, len(repos), lowest)
			if !page.Search.PageInfo.HasNextPage {
				break
			}
			cursor = page.Search.PageInfo.EndCursor
		}
		if fresh == 0 {
			break
		}
		maxStars = lowest
	}

	sel.Selected = len(repos)
	if len(repos) > 0 {
		sel.MaxStars, sel.MinStars = repos[0].Stars, repos[len(repos)-1].Stars
	}
	if err := writeJSON(filepath.Join(*out, "selection.json"), sel); err != nil {
		return err
	}
	return writeJSON(filepath.Join(*out, "repos.json"), repos)
}

// checkEmpty refuses a directory with files from an earlier run, finished or
// not: they would be counted along with the new ones.
func checkEmpty(out string) error {
	for _, name := range []string{"repos", "repos.json"} {
		if _, err := os.Stat(filepath.Join(out, name)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s already holds a scan, or part of one", out)
		}
	}
	return nil
}

func fetchBatch(token, out string, batch []candidate, n int, sel *Selection, repos *[]Repo) error {
	var q strings.Builder
	q.WriteString("query {")
	for i, c := range batch {
		owner, name, _ := strings.Cut(c.NameWithOwner, "/")
		fmt.Fprintf(&q, ` r%d: repository(owner: %q, name: %q) {
			defaultBranchRef { target { oid } }
			object(expression: "HEAD:.github/workflows") { ... on Tree { entries {
				name type mode object { ... on Blob { text isTruncated } } } } } }`, i, owner, name)
	}
	q.WriteString("}")
	data := map[string]*repoData{}
	if err := graphql(token, q.String(), &data); err != nil {
		// A repo with a lot of workflow text can time a whole batch out, so
		// go one at a time, and count a repo that still fails on its own.
		if len(batch) > 1 {
			for i := range batch {
				if err := fetchBatch(token, out, batch[i:i+1], n, sel, repos); err != nil {
					return err
				}
			}
			return nil
		}
		fmt.Fprintln(os.Stderr, "giving up on one repo:", err)
		data = nil
	}
	for i, c := range batch {
		if len(*repos) >= n {
			return nil
		}
		sel.Candidates++
		d := data[fmt.Sprintf("r%d", i)]
		if d == nil || d.DefaultBranchRef == nil {
			sel.Failed++
			continue
		}
		r := Repo{
			ID: fmt.Sprintf("%04d", len(*repos)+1), Name: c.NameWithOwner,
			Stars: c.Stars, PushedAt: c.PushedAt, Commit: d.DefaultBranchRef.Target.OID,
		}
		dir := filepath.Join(out, "repos", r.ID, ".github", "workflows")
		if d.Object != nil {
			for _, e := range d.Object.Entries {
				ext := strings.ToLower(filepath.Ext(e.Name))
				if e.Type != "blob" || (ext != ".yml" && ext != ".yaml") {
					continue
				}
				// Names come from someone else's repo: never let one leave dir.
				if e.Name != filepath.Base(e.Name) || strings.ContainsAny(e.Name, `/\`) ||
					e.Mode == symlinkMode || e.Object == nil || e.Object.Text == nil || e.Object.IsTruncated {
					r.Skipped = append(r.Skipped, e.Name)
					continue
				}
				if err := os.MkdirAll(dir, 0o750); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(dir, e.Name), []byte(*e.Object.Text), 0o600); err != nil {
					return err
				}
				r.Files++
			}
		}
		if r.Files == 0 {
			sel.NoWorkflow++
			continue
		}
		*repos = append(*repos, r)
	}
	return nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Finding is the part of minutelint's JSON output the report needs.
type Finding struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
}

type output struct {
	Findings []Finding `json:"findings"`
}

// repoID returns the "0001" part of repos/0001/.github/workflows/x.yml.
func repoID(file string) string {
	parts := strings.Split(filepath.ToSlash(file), "/")
	for i, p := range parts {
		if p == "repos" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

// key splits a finding into the groups that are counted separately. ML008
// has a solid half (frequency, warning) and a guess (fork guard, info).
func key(f Finding) string {
	if f.RuleID == "ML008" && f.Severity == "info" {
		return "ML008-fork-guard"
	}
	return f.RuleID
}

// Count is one row of the totals.
type Count struct {
	Repos    int `json:"repos"`
	Files    int `json:"files"`
	Findings int `json:"findings"`
}

// Totals is the publishable result: numbers only, no project names.
type Totals struct {
	Selection Selection `json:"selection"`
	// Files is all workflow files; Unparsed could not be checked at all.
	Files    int `json:"files"`
	Unparsed int `json:"unparsed_files"`
	Jobs     int `json:"jobs"`
	// Denominators, counted over files that parse.
	ReposParsed   int `json:"repos_parsed"`
	ReposWithPR   int `json:"repos_with_pull_request"`
	ReposCanSet   int `json:"repos_with_a_job_that_can_set_timeout"`
	JobsNoTimeout int `json:"jobs_without_timeout"`
	// Of those, the ones whose runs-on lists the self-hosted label.
	SelfHostedNoTimeout int              `json:"self_hosted_jobs_without_timeout"`
	JobsCanSet          int              `json:"jobs_that_can_set_timeout"`
	ReposNoLimits       int              `json:"repos_with_no_timeout_at_all"`
	Rules               map[string]Count `json:"rules"`
}

func selfHosted(r *actionlint.Runner) bool {
	if r == nil {
		return false
	}
	if r.LabelsExpr != nil && strings.Contains(r.LabelsExpr.Value, "self-hosted") {
		return true
	}
	return slices.ContainsFunc(r.Labels, func(l *actionlint.String) bool {
		return strings.Contains(l.Value, "self-hosted")
	})
}

func onPR(w *actionlint.Workflow) bool {
	for _, e := range w.On {
		if h, ok := e.(*actionlint.WebhookEvent); ok && h.Hook != nil &&
			(h.Hook.Value == "pull_request" || h.Hook.Value == "pull_request_target") {
			return true
		}
	}
	return false
}

func report(args []string) error {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	data := fs.String("data", "", "data directory")
	findings := fs.String("findings", "findings.json", "minutelint JSON output, inside the data directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	t := Totals{Rules: map[string]Count{}}
	var repos []Repo
	var out output
	if err := readJSON(filepath.Join(*data, "selection.json"), &t.Selection); err != nil {
		return err
	}
	if err := readJSON(filepath.Join(*data, "repos.json"), &repos); err != nil {
		return err
	}
	if err := readJSON(filepath.Join(*data, *findings), &out); err != nil {
		return err
	}
	for _, r := range repos {
		files, err := load.Find(filepath.Join(*data, "repos", r.ID))
		if err != nil {
			return err
		}
		parsed, pr, canSet, set := false, false, 0, 0
		for _, path := range files {
			f, err := load.ReadFile(path)
			if err != nil {
				return err
			}
			t.Files++
			if f.Workflow == nil || len(f.Errors) > 0 {
				t.Unparsed++
				continue
			}
			parsed = true
			pr = pr || onPR(f.Workflow)
			for _, j := range f.Workflow.Jobs {
				if j == nil {
					continue
				}
				t.Jobs++
				if j.WorkflowCall != nil {
					continue
				}
				canSet++
				switch {
				case j.TimeoutMinutes != nil:
					set++
				case selfHosted(j.RunsOn):
					t.SelfHostedNoTimeout++
				}
			}
		}
		t.JobsCanSet += canSet
		if canSet > 0 {
			t.ReposCanSet++
		}
		t.JobsNoTimeout += canSet - set
		if parsed {
			t.ReposParsed++
		}
		if pr {
			t.ReposWithPR++
		}
		if canSet > 0 && set == 0 {
			t.ReposNoLimits++
		}
	}
	seenRepo, seenFile := map[string]bool{}, map[string]bool{}
	for _, f := range out.Findings {
		k := key(f)
		c := t.Rules[k]
		c.Findings++
		if id := k + " " + repoID(f.File); !seenRepo[id] {
			seenRepo[id] = true
			c.Repos++
		}
		if id := k + " " + f.File; !seenFile[id] {
			seenFile[id] = true
			c.Files++
		}
		t.Rules[k] = c
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(t)
}

// pick returns up to n findings of one rule for checking by hand: a seeded
// random choice, at most one per repo so one big project can't fill it.
func pick(all []Finding, rule string, n int, seed uint64) []Finding {
	var match []Finding
	for _, f := range all {
		if key(f) == rule {
			match = append(match, f)
		}
	}
	rng := rand.New(rand.NewPCG(seed, 0))
	rng.Shuffle(len(match), func(i, j int) { match[i], match[j] = match[j], match[i] })
	seen := map[string]bool{}
	var out []Finding
	for _, f := range match {
		if len(out) == n {
			break
		}
		if id := repoID(f.File); !seen[id] {
			seen[id] = true
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

func sample(args []string) error {
	fs := flag.NewFlagSet("sample", flag.ExitOnError)
	data := fs.String("data", "", "data directory")
	findings := fs.String("findings", "findings.json", "minutelint JSON output, inside the data directory")
	rule := fs.String("rule", "", "rule ID")
	n := fs.Int("n", 30, "how many")
	seed := fs.Uint64("seed", 1, "random seed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var out output
	if err := readJSON(filepath.Join(*data, *findings), &out); err != nil {
		return err
	}
	for _, f := range pick(out.Findings, *rule, *n, *seed) {
		fmt.Printf("%s:%d\t%s\n", f.File, f.Line, f.Message)
	}
	return nil
}
