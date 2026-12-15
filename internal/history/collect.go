package history

import (
	"context"
	"time"
)

// Collect fetches up to limit runs created since since, and the jobs of
// every completed one. progress, if set, is called after each run's jobs
// are fetched.
func Collect(ctx context.Context, c *Client, owner, repo string, since time.Time, limit int, progress func(done, total int)) ([]Run, map[int64][]Job, error) {
	runs, err := c.Runs(ctx, owner, repo, since, limit)
	if err != nil {
		return nil, nil, err
	}
	jobs := make(map[int64][]Job, len(runs))
	total := 0
	for _, r := range runs {
		if r.Status == "completed" {
			total++
		}
	}
	n := 0
	for _, r := range runs {
		if r.Status != "completed" {
			continue
		}
		js, err := c.Jobs(ctx, owner, repo, r.ID)
		if err != nil {
			return nil, nil, err
		}
		jobs[r.ID] = js
		n++
		if progress != nil {
			progress(n, total)
		}
	}
	return runs, jobs, nil
}
