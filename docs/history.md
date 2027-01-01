# minutelint history

`minutelint history` looks at what your workflows actually ran, not just what
the YAML says. It reads the last N days of workflow runs and their jobs from
the GitHub REST API and adds up billable minutes and estimated cost per
workflow, per runner and per job. Then it sorts the waste into buckets and
tells you which rule's fix would have prevented each one.

```
minutelint history --repo owner/name            # last 30 days
minutelint history --repo owner/name --days 7 --format json
```

It only reads (GET requests to the repo, Actions runs and jobs endpoints) and
never changes anything.

## Token

The token comes from `GITHUB_TOKEN` or `GH_TOKEN`. It needs read access to
Actions on the repo; for a fine-grained token that's "Actions: read".

Public repos work without a token, but then the API allows only 60 requests
an hour. history makes one request per page of runs (100 runs), one per run
and one for the repo's default branch, so without a token keep `--days` small or set `--max-runs`.

## What the numbers mean

- **Billable minutes:** each job's run time rounded up to a whole minute,
  which is how GitHub bills. Skipped jobs count as 0.
- **Estimated cost:** minutes times the per-minute list price for the runner
  the job used. The default prices come from
  [GitHub's pricing page](https://docs.github.com/en/billing/reference/actions-runner-pricing),
  which I checked on 2026-12-15. They live in one table in
  `internal/history/rates.go`. Override them with
  `--rates linux=0.008,macos=0.08` (kinds: `linux`, `linux-1-core`,
  `linux-arm64`, `windows`, `windows-arm64`, `macos`, `self-hosted`).
- **Runner kind** comes from the job's labels. Self-hosted jobs cost 0 here,
  since GitHub's pricing page doesn't bill them per minute. Larger runners
  have custom labels I can't price, so they're priced as the standard runner
  for their OS, and the output says how many jobs that was.
- **Your own labels:** `--rates label:my-16-core=0.042` prices every job with
  that `runs-on` label, ignoring case. If a job has several priced labels, the
  first one wins.

## Waste buckets

| Bucket | What counts | Fixed by |
|---|---|---|
| PR runs that kept going after a newer push | A `pull_request` run still going when a run for a newer commit on the same branch of the same head repo started (so two forks that both use `patch-1` don't count against each other). Counts the minutes after the newer run started. | [ML002](rules/ML002.md) |
| Jobs that ran into the 6-hour cap | Jobs on GitHub-hosted runners that ran 355 minutes or more, which almost certainly means no `timeout-minutes`. Counts the minutes beyond `fix-timeout-minutes` (default 30). That's an upper bound: a job that really needs an hour would need a bigger timeout. Self-hosted jobs are left out, since their cap is 5 days. | [ML001](rules/ML001.md) |
| Push runs of a commit that also ran as a PR | The same workflow ran the same commit for `push` and `pull_request`, from the same branch of the same repo. Counts the push run. Pushes to your default branch never count, since they would still run after the fix, even if you opened a PR from that branch. | [ML003](rules/ML003.md) |
| Earlier attempts of re-run jobs | Jobs from attempts before the last one. Usually flaky tests. | no rule |
| Cancelled runs | Minutes spent by runs that ended up cancelled. | no rule |

The last line adds up the rule-backed buckets and scales them to a 30-day
month: "Fixing ML002, ML001 and ML003 would save about X minutes / $Y a
month". Run `minutelint` on the repo to see where those rules fire.

A job's minutes are only saved once. If a stuck PR job was superseded, the
timeout bucket counts only what's left after the superseded minutes, and a
duplicate push run counts in full under ML003 and not again under ML001. The
re-run and cancelled buckets are for information and can overlap with the
others; they aren't in the saving line.

If `--max-runs` stops collection early, the saving is still scaled from the
full `--days` window, so it comes out low. history warns when that happens.

## What it can't tell you

Please read the numbers as estimates.

- It doesn't know your plan. Included free minutes, spending limits and
  discounts aren't visible through this API, so the dollar figure is the list
  price of the minutes, not your bill.
- Standard runners are free on public repos. For a public repo the figure is
  what the same runs would cost on a private repo.
- Prices change. The table records where it came from and when I checked
  it; `--rates` overrides it.
- The runs endpoint returns at most 1000 runs for a date range, so very busy
  repos get cut off. history says so when it stops early.
- Buckets are heuristics. A job that legitimately runs for 6 hours lands in
  the timeout bucket.
- Larger runners are priced as standard runners, so their cost comes out
  low unless you give their label a price with `--rates label:NAME=USD`.
