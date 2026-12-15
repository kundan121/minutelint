# Security

## Reporting a problem

Please don't open a public issue for a security problem. Use GitHub's
private reporting instead: on the repo's **Security** tab, click **Report a
vulnerability**. I'll reply within a week.

Useful things to include: the minutelint version (`minutelint --version`),
how you ran it, and the smallest workflow file that shows the problem.

## What counts

- `minutelint fix` writing something it shouldn't, or writing outside the
  files it was given.
- `minutelint history` sending your token anywhere other than the API host it's
  pointed at, or printing it.
- The GitHub Action or the release archives running or downloading something
  other than the checked minutelint binary.

A rule that misses a costly workflow, or flags a fine one, is a normal bug.
Open an issue for that.

## Supported versions

Only the latest release gets fixes.
