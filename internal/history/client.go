// Package history reads a repo's recent workflow runs from the GitHub REST
// API and estimates what they cost and how much of that was waste.
package history

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultAPI is GitHub's REST API.
const DefaultAPI = "https://api.github.com"

// perPage is the most the runs and jobs endpoints return per page.
const perPage = 100

// Run is the part of a workflow run we use.
type Run struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	WorkflowID   int64     `json:"workflow_id"`
	Path         string    `json:"path"`
	Event        string    `json:"event"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	HeadBranch   string    `json:"head_branch"`
	HeadSHA      string    `json:"head_sha"`
	RunAttempt   int       `json:"run_attempt"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	RunStartedAt time.Time `json:"run_started_at"`
	// HeadRepository is where the head commit lives: the repo itself for
	// pushes and same-repo PRs, the fork for fork PRs.
	HeadRepository RepoRef `json:"head_repository"`
}

// RepoRef identifies a repository.
type RepoRef struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
}

// Job is the part of a job we use.
type Job struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"run_id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion"`
	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Labels      []string   `json:"labels"`
	RunAttempt  int        `json:"run_attempt"`
}

// Client talks to the GitHub REST API. It only reads.
type Client struct {
	BaseURL   string // DefaultAPI if empty
	Token     string // optional; public repos work without one, at 60 requests an hour
	UserAgent string
	HTTP      *http.Client

	// Requests counts API calls made, for the summary line.
	Requests int
}

// APIError is a non-2xx response.
type APIError struct {
	Status  int
	Message string
	Reset   time.Time // when the rate limit resets, if this was a rate limit
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("GitHub API: %d %s", e.Status, e.Message)
	switch {
	case !e.Reset.IsZero():
		msg += fmt.Sprintf(" (rate limit resets at %s; set GITHUB_TOKEN for a higher limit)", e.Reset.UTC().Format(time.RFC3339))
	case e.Status == http.StatusNotFound:
		msg += " (check owner/name; private repos need a token that can read Actions)"
	case e.Status == http.StatusUnauthorized:
		msg += " (the token was rejected)"
	}
	return msg
}

func (c *Client) get(ctx context.Context, path string, q url.Values, v any) error {
	base := c.BaseURL
	if base == "" {
		base = DefaultAPI
	}
	u := strings.TrimRight(base, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	ua := c.UserAgent
	if ua == "" {
		ua = "minutelint"
	}
	req.Header.Set("User-Agent", ua)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	c.Requests++
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		apiErr := &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &e) == nil && e.Message != "" {
			apiErr.Message = e.Message
		}
		if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
			resp.Header.Get("X-RateLimit-Remaining") == "0" {
			if sec, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
				apiErr.Reset = time.Unix(sec, 0)
			}
		}
		return apiErr
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("GitHub API: bad JSON from %s: %w", path, err)
	}
	return nil
}

// ErrBadRepo is returned for a --repo that isn't owner/name.
var ErrBadRepo = errors.New("repo must be owner/name")

// SplitRepo splits "owner/name".
func SplitRepo(s string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(s, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", ErrBadRepo
	}
	return owner, name, nil
}

// DefaultBranch returns the name of the repo's default branch.
func (c *Client) DefaultBranch(ctx context.Context, owner, repo string) (string, error) {
	var resp struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.get(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), nil, &resp); err != nil {
		return "", err
	}
	return resp.DefaultBranch, nil
}

// Runs lists workflow runs created on or after since, newest first, up to
// max runs. The API itself returns at most 1000 runs for a date filter.
func (c *Client) Runs(ctx context.Context, owner, repo string, since time.Time, limit int) ([]Run, error) {
	var out []Run
	for page := 1; ; page++ {
		q := url.Values{
			"created":  {">=" + since.UTC().Format("2006-01-02")},
			"per_page": {strconv.Itoa(perPage)},
			"page":     {strconv.Itoa(page)},
		}
		var resp struct {
			TotalCount   int   `json:"total_count"`
			WorkflowRuns []Run `json:"workflow_runs"`
		}
		if err := c.get(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/actions/runs", q, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.WorkflowRuns {
			if r.CreatedAt.Before(since) {
				continue // the date filter is by day; trim to the exact time
			}
			out = append(out, r)
			if limit > 0 && len(out) >= limit {
				return out, nil
			}
		}
		if len(resp.WorkflowRuns) < perPage {
			return out, nil
		}
	}
}

// Jobs lists every job of a run, including jobs from earlier attempts.
func (c *Client) Jobs(ctx context.Context, owner, repo string, runID int64) ([]Job, error) {
	var out []Job
	for page := 1; ; page++ {
		q := url.Values{
			"filter":   {"all"},
			"per_page": {strconv.Itoa(perPage)},
			"page":     {strconv.Itoa(page)},
		}
		var resp struct {
			Jobs []Job `json:"jobs"`
		}
		path := fmt.Sprintf("/repos/%s/%s/actions/runs/%d/jobs", url.PathEscape(owner), url.PathEscape(repo), runID)
		if err := c.get(ctx, path, q, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Jobs...)
		if len(resp.Jobs) < perPage {
			return out, nil
		}
	}
}
