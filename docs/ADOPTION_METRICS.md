# Adoption metrics (spec)

GitHub keeps a repository's views and clones for 14 days only. Once a day,
`.github/workflows/adoption-metrics.yml` runs `internal/githubstats`, which reads
this repository's numbers from the GitHub API and sends them to VictoriaMetrics.
It isn't part of the `pobear` binary and collects nothing from pobear's users.

## Metrics

| Metric | Meaning | Timestamp |
|---|---|---|
| `pobear_github_stars`, `_forks`, `_watchers` | current totals | time of the run |
| `pobear_github_open_issues`, `_open_pull_requests` | open now, counted separately | time of the run |
| `pobear_github_release_downloads{platform}` | downloads so far, summed over all published releases, prereleases included | time of the run |
| `pobear_github_views`, `_views_unique` | page views and unique visitors of one day | that day, 00:00 UTC |
| `pobear_github_clones`, `_clones_unique` | clones and unique cloners of one day | that day, 00:00 UTC |

- `platform` is the only label: `darwin`, `linux` or `windows` with `_amd64` or
  `_arm64`. Don't add labels with open-ended values (release, referrer, path).
- `checksums.txt` isn't counted. A release file that matches no platform is
  skipped with a warning.
- Daily uniques can't be added up: one person visiting on two days counts twice.

## Which days are sent

- Only finished UTC days.
- Every day since the workflow's last successful run, up to 14. The first run
  sends 14 days, a normal run sends one, and failed days are caught up by the
  next successful run.
- "Successful" means a scheduled or manual run on `main`.
- The manual run's `days` input can send more days, never fewer.
- Everything is read first and sent in one request. If a GitHub call fails, or
  GitHub has no numbers for yesterday yet, nothing is sent and the run fails.

VictoriaMetrics can't overwrite a sample, so a day sent twice is stored twice.
Query views and clones by daily maximum, never by a sum of raw samples. Use a
range query with a step of `1d` in UTC, which gives one point per day:

```
max_over_time(pobear_github_views[1d])
```

History goes back only as far as the server's retention period.

## Setup

The workflow runs on its schedule or by hand, never on pull requests. Its
secrets live in the GitHub environment `metrics`, which only `main` may use. A
repository secret would be readable by any workflow on any branch here.

Create the environment and its branch rule before the workflow reaches `main`:
GitHub creates a missing environment by itself, without any protection.

| Secret | Value |
|---|---|
| `METRICS_IMPORT_URL` | full `https` import URL, ending in `/api/v1/import/prometheus` |
| `METRICS_USERNAME`, `METRICS_PASSWORD` | a user that can only import metrics |
| `METRICS_APP_CLIENT_ID`, `METRICS_APP_PRIVATE_KEY` | a GitHub App installed on this repository only, with `Administration: read` |

The app is needed because views and clones require `Administration: read`, which
a workflow's own token can't have. That token reads everything else.

The run's log is public, so it never shows view or clone numbers, or the
server's name.

GitHub turns off scheduled workflows in a public repository after 60 days
without activity. Turn it back on from the Actions tab.

## Running it locally

Without `-push`, the metrics are printed and nothing is sent. Views and clones
need push access to the repository:

```
GITHUB_TOKEN=$(gh auth token) go run ./internal/githubstats -days 3
```
