# pobear telemetry (spec)

pobear can send usage stats, so its maintainers can see whether people's first
runs work and which features get used. It is off until the user turns it on.
This document lists everything that is sent.

## Asking

The question is asked once, before the first `scrape`, `crawl`, `run` or wizard
session, and at the end of `install.sh`. The default answer is No.

- It is only asked when stdin, stdout and stderr are all terminals and `CI` is not
  set. Pipes, CI and `pobear mcp` are never asked, and neither is `pobear run -`,
  because it reads the job spec from stdin.
- Quitting without an answer (Ctrl-D or Ctrl-C) saves nothing, so the next run asks
  again.
- The question is asked again only if what pobear collects changes, and only to
  people who had said yes. Until they answer, nothing is sent. Any change to the
  events below must raise `noticeVersion` in the code.
- A build without a PostHog key (see [Builds](#builds)) can't send anything, so it
  doesn't ask.

## Controls

The first setting that applies wins:

| Setting | Effect |
|---|---|
| `DO_NOT_TRACK` | any value except `0`, `false`, `off` or `no` turns telemetry off |
| `POBEAR_TELEMETRY` | `on` or `off`; a value pobear doesn't recognize means off |
| `pobear telemetry on` / `off` | the saved answer, in `~/.pobear/telemetry.json` |

`pobear telemetry status` shows the current state, the setting that decided it and
the install ID.

For `pobear mcp`, an earlier yes applies. To decide for one MCP server only, set the
variable in its config:

```json
{ "mcpServers": { "pobear": { "command": "pobear", "args": ["mcp"], "env": { "POBEAR_TELEMETRY": "off" } } } }
```

## What is sent

One `pobear_run` event at the end of every `scrape`, `crawl` or `run` command, every
run started in the wizard and every `pobear mcp` tool call. That includes runs that
stop on a bad flag or a bad job spec, and runs stopped with Ctrl-C. `--help` and
`--print-spec` send nothing, and neither does a run stopped before it starts, such as
Ctrl-C while `pobear run -` waits for its spec.

| Property | Value |
|---|---|
| `outcome` | `success`, `partial`, `failed` or `interrupted` |
| `items_success`, `items_failed` | number of URLs, queries or crawled pages that finished |
| `requests_total` | number of fetch attempts, retries and ladder steps included |
| `requests_<step>_<result>` | the same attempts by step and result, zero counts left out. Steps: `local`, `local_headless`, `proxy`, `proxy_headless`, `provider`. Results: `success`, `blocked`, `rate_limit`, `timeout`, `other` |
| `feature_<name>` | `true` for each feature the job was set up with, even if a ladder stopped before reaching that step: `headless`, `ladder`, `provider_builtin`, `provider_custom`, `expect`. Missing when a run stops on a bad flag or credential before the job starts |
| `first_run` | `1` to `5`, only on the first five runs after telemetry is turned on |
| `failure` | sent with `first_run`: `none`, `config` (bad flags or spec), `auth` (provider credentials), `blocked`, `timeout`, `rate_limit`, `no_browser`, `network` or `other` |
| `temporary_id` | `true` when the event has a one-off ID (see [Install ID](#install-id)) |
| `$os`, `$os_version`, `$os_distro` | operating system, its version and the Linux distribution |
| `$lib`, `$lib_version`, `$go_version` | the PostHog library and the Go version pobear was built with |
| `$process_person_profile`, `$geoip_disable` | tell PostHog not to create a person profile and not to look up a location |

Each event also has a time, a random event ID and the install ID.

An attempt that sent no request is not counted: a missing credential, a browser that
didn't start, the provider request cap, or a run stopped while waiting for the rate
limit.

**Never sent:** URLs, domains, queries, headers, provider names, credentials, error
messages and file paths. As with any request, PostHog's servers see the IP address it
comes from; pobear doesn't put it in the event.

## Install ID

A random UUID, so that installs can be counted. It is created when the user turns
telemetry on, isn't derived from anything on the machine, and is stored in
`~/.pobear/telemetry.json`. `pobear telemetry off` deletes it, and turning telemetry
on again creates a new one. The count behind `first_run` is a plain number in
`~/.pobear/telemetry-runs`.

When only `POBEAR_TELEMETRY=on` turned telemetry on, there is no saved ID. Each run
then gets its own ID and `temporary_id: true`, so it can be left out of install
counts.

## Sending

Events go to PostHog's EU servers. Telemetry never changes a run's output or exit
code: each event is tried once, a failure is not reported, and pobear waits at most
one second for it before exiting. Ctrl-C ends that wait, and the exit code stays the
run's own. `pobear mcp` sends in the background, so a tool
call doesn't wait.

## Checking what is sent

`POBEAR_TELEMETRY_DEBUG=1` (any value except `0`, `false`, `off` or `no`) prints each event to stderr exactly as PostHog would get
it, and sends nothing. It also works with telemetry off:

```
$ POBEAR_TELEMETRY_DEBUG=1 pobear scrape https://example.com > /dev/null
fetched 1, errors 0, skipped 0
pobear: telemetry debug (not sent: telemetry is off): {"uuid":"...","event":"pobear_run","properties":{"outcome":"success",...}}
```

With telemetry on, a debug run counts as one of the first five.

## Builds

The PostHog key is built into release binaries (`RELEASING.md`). `go build`,
`go run` and forks don't have one, so they never ask and never send.
`pobear telemetry status` then says `off (this build has no PostHog key)`.
