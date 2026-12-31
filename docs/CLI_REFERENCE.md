# pobear CLI reference (spec)

pobear - short for polar bear. Reasoning, polar bears have one of the best sense of smell in the animal kingdom, which allows them to find ~~data~~ food in the most extreme environments.

---

## `pobear version`

No flags. Prints whatever version string was injected at build time (see
`docs/RELEASING.md`) — `dev` for a plain `go build`/`go run`, the release
tag (e.g. `v0.1.0`) for a binary built by the release pipeline. `pobear --version`
and `pobear -v` are aliases.

```
$ pobear version
pobear dev
```

---

## `pobear scrape <url|file>`

The positional argument is either a single URL, or a path to a file listing many.
Whichever it is is detected by trying to parse the argument itself as an absolute
`http`/`https` URL first; anything else is treated as a file path. A listing file
is plain text, one URL per line: blank lines and lines starting with `#` are
skipped, every other line must be an absolute `http`/`https` URL. A UTF-8 byte
order mark at the start of the file (some Windows editors save one) is ignored.
The same rules apply to a `--query-file`, minus the URL check. Every URL found
(one, or every line of the file) becomes an entry in the resulting `source.urls`.
With `--query`/`--query-file` the positional argument is left out, and the items
are search terms or product IDs for a provider template, not URLs — see
"`--query`" below.

```
$ cat urls.txt
https://example.com/a
https://example.com/b
# a comment
https://example.com/c

$ pobear scrape urls.txt --print-spec
{
  "version": 1,
  "source": { "urls": ["https://example.com/a", "https://example.com/b", "https://example.com/c"] },
  "fetch": { "use": "local" }
}
```

| Flag | Default | Notes |
|---|---|---|
| `--proxy <url>` | — | tier 1 |
| `--provider <name>` | — | tier 2 |
| `--ladder` | off | escalate from local through whichever of proxy/provider are configured, on the first block, rate limit or timeout — a no-op with neither set |
| `--ladder=<step>,<step>,…` | — | the same, through your own steps in the order given, e.g. `--ladder=local,local+chrome,provider+decodo` — see below |
| `--expect <selector>` | — | sets `fetch.expect` (`JOB_SPEC_REFERENCE.md` §4): a page succeeds only if this CSS selector matches it; otherwise it fails as `[blocked: expect]`, or climbs with `--ladder` — see below |
| `--template <name>` | the provider's `default` template, if any | selects one of the provider's declared templates — see below. Not with `--ladder=<steps>` |
| `--query <text>` | — | repeatable; in place of the URL/file argument, send this search term or product ID to a `--provider` template that takes a query (`source.queries`) — see below |
| `--query-file <path>` | — | like `--query`, one per line; blank lines and lines starting with `#` skipped, and a leading byte order mark ignored. Combines with `--query` (flag values first) |
| `--browser <name>` | — | sets `fetch.browser` (`JOB_SPEC_REFERENCE.md` §4): load pages in this installed browser, which runs their JavaScript — see below |
| `--profile chrome\|firefox\|safari` | `chrome` | local/proxy profile for plain HTTP requests: TLS fingerprint plus default headers (`JOB_SPEC_REFERENCE.md` §4); rejected with `--provider` and with a browser |
| `--render` | off | run the page's JavaScript: with `--provider`, sugar for `--opt render=true`; without it, for `--browser chrome` |
| `--geo <code>` | — | sugar for `--opt geo=<code>`; `--geo ''` is the same as leaving it out — see "Defaults and unset-option warnings" below |
| `--opt name=value` | — | repeatable; set any option the chosen provider declares — see below. With several providers in `--ladder`, `<provider>.<name>=<value>` |
| `-t, --timeout <duration>` | `30s` | per-request timeout; for a provider, only as a step in `--ladder=<steps>` |
| `-e, --extract raw\|markdown\|markdown-only-main` | — | add an extraction stage |
| `--css name=selector[@attr]` | — | repeatable; each field name must be non-empty and set at most once |
| `--include-tags <selector>` | — | repeatable; with `--extract markdown` or `markdown-only-main`, convert only the elements matching the CSS selector — see below |
| `--exclude-tags <selector>` | — | repeatable; with `--extract markdown` or `markdown-only-main`, leave out the elements matching the CSS selector — see below |
| `-H, --header "name: value"` | — | repeatable; sets `fetch.headers` (`JOB_SPEC_REFERENCE.md` §4) — each name must be non-empty and set at most once, ignoring case; replaces the `--profile` default of the same name |
| `-o, --out <path>` | stdout | write NDJSON to a file, or one file per target plus an `index.json` if `<path>` is a directory — see below |
| `-b, --bare` | off | print just the extracted value, no envelope — see below |
| `--keep-body` | off | sets `sink.body` (`JOB_SPEC_REFERENCE.md` §7): keep the raw `body` on records when `--extract`/`--css` is set; without them `body` is always kept |
| `--print-spec` | off | print the spec, don't run it — fields still at their default are omitted, see below |
| `--print-spec-verbose` | off | like `--print-spec`, but every field is shown fully resolved, defaults included |
| `--fail-on-empty` | off | exit `5` when every fetched item extracted nothing — see below |
| `-c, --concurrency <n>` | 8 | |
| `-r, --retries <n>` | 3 | |
| `--rps <n>` | 0 (unlimited) | requests/sec across every host combined |
| `--max-provider-requests <n>` | 0 (no cap) | sets `limits.maxProviderRequests` (`JOB_SPEC_REFERENCE.md` §5): stop sending requests to the provider after `n`, retries included |

Not every flag gets a single-letter shorthand — `pflag` limits a shorthand to exactly
one ASCII character, so it's reserved for flags that are frequent enough to be worth
it and don't collide with something more central. `--proxy`/`--provider`/`--profile`
all start with `p` and are equally central, so none of them claims it rather than
picking a winner; `--render` is itself sugar for `--opt` or `--browser`, so it doesn't
need its own shortcut; `--print-spec`/`--print-spec-verbose`/`--rps` are debugging/advanced knobs
left fully explicit on purpose. `--css` keeps its full name too — its value
(`name=selector[@attr]`) is already the verbose part, so a shorter flag name saves
little. `--expect` has no letter either: `-e` is `--extract`'s. `--header` is the one repeatable, verbose-valued flag that does claim a
letter (`-H`): it's the one place pobear intentionally matches a convention from
outside its own flag set (curl's `-H`) rather than picking freely, since anyone
reaching for a header flag already expects that letter.

`crawl`'s own flags follow the same reasoning (below) — notably
`--ignore-robots` is deliberately never abbreviated, since it disables a
legal/courtesy default and shouldn't be easy to fat-finger.

### `--browser` — loading pages in a real browser

`--browser chrome` loads each page in the Chrome or Chromium installed on this
machine, so content built by JavaScript is there to extract. It works for `scrape`
and `crawl`, directly or through `--proxy`. `--render` without `--provider` is short
for `--browser chrome`; next to `--browser <name>` it adds nothing.

```
$ pobear scrape https://example.com --render --print-spec
{
  "version": 1,
  "source": { "urls": ["https://example.com"] },
  "fetch": { "use": "local", "browser": "chrome" }
}
```

- Other browsers can be added as manifests (`BROWSER_REFERENCE.md`). The name is
  checked when the job runs, so `--print-spec` accepts an unknown one.
- It can't be combined with `--provider`, `--ladder`, `--query`, `--profile` or
  `--no-redirects`: exit `3`. To use a browser on a ladder, name it in a step
  (`--ladder=local,local+chrome`, see below).
- A browser that isn't installed or doesn't start ends the run with exit `5` before
  any page is fetched.
- With `--expect`, the page has until `--timeout` to show the element. If it never
  does, every retry waits that long too, so by default a page takes about 90
  seconds to fail; lower `-t` or `-r` to shorten that.

```
$ pobear scrape https://example.com --browser crome
pobear: --browser must be one of chrome, got "crome"
$ echo $?
3
```

### `--ladder` — escalating to a higher tier when blocked

`--proxy`/`--provider` pick which additional tiers are configured; `--ladder` decides
whether a `[blocked]`, rate-limited or timed-out fetch climbs from `local` through whichever of
them are set instead of failing outright. It moves up on the first such attempt; only the
last configured tier spends the full `--retries` budget on them (see `JOB_SPEC_REFERENCE.md`
§4 for the full escalation rule). It always starts at `local` regardless of which of `--proxy`/
`--provider` are set, so it's also what lets `--proxy` and `--provider` be set
together at all — without it, that combination is ambiguous (which tier actually
fetches?) and rejected:

```
$ pobear scrape https://example.com --proxy http://p.test --provider decodo
pobear: both --proxy and --provider are set -- add --ladder to escalate between them, or remove one
$ echo $?
3
```

With `--provider` on the ladder, a site that blocks every direct fetch sends every
page to the provider, which is usually the tier you pay for. `--max-provider-requests <n>`
caps that: after `n` provider requests, retries included, a page that still needs the
provider fails as `[providerCap]` instead, and the run exits `3`
(`JOB_SPEC_REFERENCE.md` §5, `limits.maxProviderRequests`).

`--ladder` with neither `--proxy` nor `--provider` set is a valid no-op — there's
nothing above `local` to climb to, so it behaves exactly like not passing `--ladder`
at all:

```
$ pobear scrape https://example.com --ladder --print-spec
{
  "version": 1,
  "source": { "urls": ["https://example.com"] },
  "fetch": { "use": "local", "ladder": true }
}
```

### `--ladder=<steps>` — choosing the steps yourself

A comma-separated list replaces the fixed order: pobear tries the steps from left to
right, and moves on when one is blocked, rate-limited or times out.

| Step | Fetches |
|---|---|
| `local` | directly from this machine |
| `proxy` | through `--proxy` |
| `local+<browser>`, `proxy+<browser>` | the same, in an installed browser, e.g. `local+chrome` |
| `provider+<name>` | through that provider, e.g. `provider+decodo` |
| `provider` | through the one named by `--provider` |
| `provider+<name>+render`, `provider+render` | the same, with the provider's `render` option on |

```
$ pobear scrape https://example.com --ladder=local,local+chrome,provider+decodo+render --geo us --print-spec
{
  "version": 1,
  "source": { "urls": ["https://example.com"] },
  "fetch": {
    "ladder": ["local", "local+chrome", "provider+decodo+render"],
    "providers": { "decodo": { "options": { "geo": "us" } } }
  }
}
```

- **The `=` is required.** Plain `--ladder` takes no value, so in `--ladder local,proxy`
  the list would be read as another argument; that's an error showing the right spelling.
- **Several providers:** say which one a setting is for:
  `--opt acme.geo=us --opt beta.geo=de`. `--geo` is rejected there. With one provider the
  prefix isn't needed.
- **Provider steps use the provider's default template:** `--template`, `--query` and
  `--query-file` are rejected, and so is a provider whose templates have no default.
- **`--browser` and `--render` are rejected:** name the browser, or add `+render`, in a step.
- **Unused settings are errors:** a `--proxy`, `--profile` or `--provider` that no step
  uses, or `--geo` or `--opt` without a provider step. So is a repeated step.
- **Everything is checked before the first request.** An unknown provider or browser
  exits `3`, a missing credential `1`, and a browser that isn't installed `5`.
  A browser starts only when a page reaches its step; if it then doesn't start, the page
  fails and doesn't move on to the next step (`JOB_SPEC_REFERENCE.md` §4).
- **Output:** each item also has a `step`, and so has each of its `attempts`. A failed
  URL's stderr line lists the steps tried:

```
https://example.com/a [blocked: status-403] after local, local+chrome: tiers: http status 403: …
```

### `--expect <selector>` — what a successful page must contain

pobear recognizes some challenge pages (§4 of `JOB_SPEC_REFERENCE.md`), but not
every one: an interstitial with real text on it answers with a normal `200`, and
the fetch succeeds. `--expect` lets you say what a good page looks like instead.
Name an element every real page has, and a page without it fails as
`[blocked: expect]`:

```
$ pobear scrape https://example.com/product --css 'price=.price' --expect '.price'
https://example.com/product [blocked: expect]: tiers: http status 200: no element matches expect selector ".price"
fetched 0, errors 1, skipped 0
$ echo $?
5
```

Like any block, it's retried up to `--retries` on the last tier, and with
`--ladder` it climbs to the next configured tier at once. A page that needed the
climb carries the reason on its record:
`"blockReason":"expect","attempts":[{"tier":"local","status":200,"reason":"expect",…},…]`.

- A page that matches succeeds even when it's short: `--expect` replaces the
  near-empty check. Known vendors' challenge pages, challenge headers and error
  statuses are still blocked first.
- Any `2xx` except `204` is checked, whatever its content type, so a JSON or
  plain-text response never matches. `html`, `head` and `body` match every page.
- A comma means "any of": `--expect 'h1.title, .price'`. The `@attr` suffix
  `--css` accepts isn't allowed here.
- On `crawl`, every page must match, the seeds included, and a page that fails
  isn't searched for links, so pick a selector your listing pages have too.
- With `--provider`, it's matched against the page the provider returns, and
  each retry is another provider request (`--max-provider-requests` caps them).

### `--print-spec` vs `--print-spec-verbose` — sane defaults, or every field resolved

`--print-spec` omits any field still sitting at its default — the same "every
other field takes its default" spec a hand-written job file is allowed to rely on
(see `JOB_SPEC_REFERENCE.md` §10). `--print-spec-verbose` prints the identical
spec with every default filled in, for when you want to see exactly what the
engine will use without having to hold the defaults table in your head:

```
$ pobear scrape https://ip.decodo.com --print-spec
{
  "version": 1,
  "source": { "urls": ["https://ip.decodo.com"] },
  "fetch": { "use": "local" }
}
```

```
$ pobear scrape https://ip.decodo.com --print-spec-verbose
{
  "version": 1,
  "source": { "urls": ["https://ip.decodo.com"] },
  "fetch": { "use": "local", "ladder": false, "profile": "chrome", "timeout": "30s", "noRedirects": false },
  "limits": { "concurrency": 8, "rps": 0, "retries": 3, "backoff": "exponential", "pluginConcurrency": 0, "pluginTimeout": "30s", "maxProviderRequests": 0 },
  "stages": [],
  "sink": { "use": "stdout", "body": false }
}
```

Both are equally valid input to `pobear run` — the minimal form because every
omitted field has a defined default, the verbose form because it's just that
same document spelled out in full.

```
$ pobear scrape https://example.com --extract markdown
{"url":"https://example.com","finalUrl":"https://example.com","parentUrl":"","status":200,"depth":0,
 "data":{"markdown":"# Example Domain\n\nThis domain is for use in…"},"tier":"local"}
fetched 1, errors 0, skipped 0          # ← this line is on stderr
```

`--extract markdown-only-main` converts only the page's main content, leaving out
navigation, the site header and footer, sidebars and cookie-consent banners
(`JOB_SPEC_REFERENCE.md` §6). Its key is the type name, so `jq` reads it as
`.data["markdown-only-main"]`:

```
$ pobear scrape https://books.toscrape.com/ --extract markdown-only-main
{"url":"https://books.toscrape.com/", …, "data":{"markdown-only-main":"# All products\n\n**1000** results…"},"tier":"local"}
```

`--include-tags` and `--exclude-tags` narrow either Markdown type with CSS
selectors: include converts only the matching elements, and exclude leaves out
matching elements with everything inside them. Both are repeatable, and a comma inside one value
is a selector list, not a separator. Set without `--extract markdown` or
`--extract markdown-only-main`, or with a selector that isn't valid CSS, they
exit `3`. How they combine with `markdown-only-main`'s own cleanup, and when the
two types give different output, is in `JOB_SPEC_REFERENCE.md` §6.

```
$ pobear scrape https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html \
    --extract markdown --include-tags '.product_main' --exclude-tags '.alert, hr, .star-rating' --bare
# A Light in the Attic

£51.77

In stock (22 available)
```

```
$ pobear scrape https://example.com --css 'title=h1' --css 'link=a@href'
{"url":"https://example.com", …, "data":{"title":["Example Domain"],"link":["https://www.iana.org/domains/example"]}}
```

### `-H, --header` — extra request headers

Repeatable, `"name: value"` shape (curl's own `-H` convention), each name set at
most once; names are case-insensitive, as in HTTP. This is the CLI surface for
`fetch.headers` (`JOB_SPEC_REFERENCE.md` §4) — the only way to set it from
`scrape`/`crawl` directly, without hand-writing a job spec and running it with
`pobear run`. A `--header` replaces the `--profile` default with the same name,
in any letter case (`-H 'user-agent: x'` replaces the profile's `User-Agent`);
the defaults themselves never appear in `--print-spec` output, since they come
from `profile`:

```
$ pobear scrape https://example.com --header 'X-Custom: 1' --print-spec
{
  "version": 1,
  "source": { "urls": ["https://example.com"] },
  "fetch": { "use": "local", "headers": { "X-Custom": "1" } }
}
```

A repeated header name is rejected rather than silently keeping the last one,
same as a repeated `--css` field name:

```
$ pobear scrape https://example.com --header 'X-Custom: 1' --header 'X-Custom: 2'
pobear: --header "X-Custom" is set more than once
$ echo $?
3
$ pobear scrape https://example.com --header 'User-Agent: a' --header 'user-agent: b'
pobear: --header "user-agent" duplicates "User-Agent"; header names are case-insensitive
$ echo $?
3
```

### `empty` in the summary — extraction came back with nothing

When a job declares stages, the summary counts items whose stages produced no
value at all, and appends `empty N` when that count is non-zero:

```
$ pobear crawl https://example.com --depth 2 --css 'price=.price'
fetched 200, errors 0, skipped 0, empty 200
```

A css field that matched nothing writes an empty list, and `raw`/`markdown`/`markdown-only-main`
write an empty string; either counts as empty. An item is only empty when **every**
field came back empty — one field matching is enough to count it as extracted.

Without `--expect` (above), this is the closest pobear gets to reporting a soft
block it doesn't recognize. A
`200` challenge page from a known anti-bot vendor (Amazon's CAPTCHA, Cloudflare,
DataDome, PerimeterX, Google Search) is classified as `[blocked]` like a `403`, so `--ladder`
climbs past it, and so is a `200` page that is empty or has fewer than 50 visible
characters (see JOB_SPEC_REFERENCE.md §4). Any other interstitial answers with a
normal `200` and real HTML.
What pobear can say is that the selectors you asked for found nothing, which is the same signal a
challenge page, a layout change, or a wrong selector all produce. `empty 200` out
of 200 is unmistakable; a handful is worth a look. `--expect` turns that guess
into a rule: a page without the element you name fails instead of counting as
empty.

`--fail-on-empty` turns the total case into a non-zero exit, for pipelines that
must not silently record a run of blank items:

```
$ pobear crawl https://example.com --css 'price=.price' --fail-on-empty
fetched 200, errors 0, skipped 0, empty 200
pobear: every fetched item extracted nothing (200 items)
$ echo $?
5
```

It fires only when every fetched item was empty. A run where some items extracted
data is a normal partial result, not a failure. It applies the same way with
`--bare` and with `--out <dir>`: the output is still written, then pobear exits `5`.

A near-empty page is not part of `empty N`. It is a failed fetch, counted in
`errors N` with a `[blocked: empty-page]` line, so a run where some pages came
back near-empty exits `4` and one where all of them did exits `5`, with or
without `--fail-on-empty`. The same goes for a page that fails `--expect`
(`[blocked: expect]`). `empty N` only counts pages that were fetched fine
and whose stages then extracted nothing.

A per-URL failure prints one detail line per failure before the summary,
naming the URL, its fault kind in brackets (followed by the reason from
`JOB_SPEC_REFERENCE.md` §4 when it adds something, e.g. `[blocked: empty-page]`),
and the underlying error —
same stderr stream, same for `scrape` and `crawl`. For an HTTP-status-based
failure (local/proxy) or a provider-tier failure, that error also includes
a snippet of the actual response body (up to 500 characters), when the
response had one — usually the most direct way to see *why* a request was
rejected, since it's often the server's own explanation:

```
$ pobear scrape https://example.com/blocked
https://example.com/blocked [blocked: status-403]: tiers: http status 403: automated traffic detected
fetched 0, errors 1, skipped 0
$ echo $?
5
```

`--extract` and `--css` compose freely — each adds its own stage to the pipeline
(§6 of `JOB_SPEC_REFERENCE.md`), so `--extract markdown --css title=h1` produces
both a stage using `markdown` and a stage using `css`, writing `data.markdown` and `data.title`
in the same item. The only place the combination matters is `--bare` (below), which
requires the *total* result to be a single value across every stage.

### `--bare` — just the extracted value, no envelope

Strips the response down to one bare string, no envelope. Valid only when exactly
one URL is targeted and at most one extraction result would otherwise land in `data`
— one bare `--extract` stage, or exactly one `--css` field. More than one field is
ambiguous and rejected. Since `css` always writes a list (`JOB_SPEC_REFERENCE.md` §6),
`--bare` additionally requires that field's list to hold exactly one element — one
CSS field matching zero or 2+ elements is also rejected as ambiguous, same as multiple
fields.

```
$ pobear scrape https://example.com --extract markdown --bare
# Example Domain

This domain is for use in illustrative examples...
```

If neither `--extract` nor `--css` is set, `--bare` falls back to the raw fetched
body — the same content `--extract raw` would put in `data.raw`, without needing
that stage at all:

```
$ pobear scrape https://example.com --bare
<!doctype html><html>...
```

```
$ pobear scrape https://example.com --css 'title=h1' --css 'link=a@href' --bare
pobear: --bare requires at most one extracted value, but 2 fields are set (title, link)
$ echo $?
3
```

The "exactly one URL" half of the rule is checked just as early, before any
fetch: a `urls.txt` naming more than one URL is rejected the same way, for
the same reason (`scrape <url|file>` is the only way to hand `--bare` more
than one URL — the positional argument takes exactly one URL or one file of
them):

```
$ pobear scrape urls.txt --bare
pobear: --bare requires exactly one URL to be targeted, got 2
$ echo $?
3
```

`crawl` only ever takes one seed argument, but following links can still
discover more than one page, so `--bare` there requires `--depth 0` (seeds
only) — anything deeper is rejected before the crawl starts, not after it
runs:

```
$ pobear crawl https://example.com --bare
pobear: --bare requires --depth 0 -- crawling deeper can discover more than one page, and --bare only ever prints a single value (use --out <dir> to write one file per page instead)
$ echo $?
3
```

### `--out <path>` — directory mode: one file per target, plus an index

`<path>` is treated as a directory if it already exists as one, or if it ends
in a trailing `/` (or the OS path separator) and hasn't been created yet —
that trailing slash is how you tell the CLI "make this a directory" before it
exists. Anything else — an existing file, or a bare path with no trailing
slash — is file mode: a single NDJSON file, as above.

In directory mode, every target gets its own file, named by a sequential,
zero-padded index in fetch order (`0001`, `0002`, …), not by URL — URLs can
collide or contain characters that are awkward as filenames. Without `--bare`,
each file is that target's full NDJSON line (`0001.json`), so `body` is left out
after `--extract`/`--css` unless `--keep-body` is set; with `--bare`, each
file holds just the extracted value (`0001.html`). Unlike file mode, `--bare`
in directory mode does not require exactly one target — and a single item's
extraction failing (its field missing, or a `--css` match producing 0 or 2+
elements) only fails that one entry, not the whole run.

Every target — succeeded, failed, or skipped — also gets an entry in
`index.json`. In `crawl`, a discovered link can be skipped instead of fetched
(out of scope, excluded by `--include`/`--exclude`, disallowed by
`robots.txt`, or the `--max-pages` budget was already spent); a link that's
merely a duplicate of one already seen is silently dropped and never becomes
an entry at all.

```json
[
  { "url": "https://example.com/a", "file": "0001.json", "succeeded": true, "status": 200 },
  { "url": "https://example.com/b", "succeeded": false, "error": "https://example.com/b [blocked: status-403]: tiers: http status 403: automated traffic detected" },
  { "url": "https://example.com/c", "succeeded": false, "skipped": true, "error": "https://example.com/c: disallowed by robots.txt" }
]
```

`error` holds the exact same message the stderr failure line would show for
that URL (skipped entries get an analogous one-line reason). Neither a
failed nor a skipped entry has a `file` field, since nothing was written for
it; `skipped` distinguishes "the fetch itself failed" from "this URL was
never attempted by design."

For `scrape --query`, an entry carries `query` in place of `url`, and a failed
query's `error` starts with the query in double quotes, the same as its stderr
line:

```json
[
  { "query": "iphone 15", "file": "0001.json", "succeeded": true, "status": 200 },
  { "query": "best headphones", "succeeded": false, "error": "\"best headphones\" [http: status-500]: tiers: provider status 500" }
]
```

```
$ pobear crawl https://example.com --depth 1 --extract markdown --out ./pages/
fetched 2, errors 1, skipped 0
$ ls ./pages
0001.json  0002.json  index.json
```

### `--opt name=value` — provider-declared fields

Every provider manifest declares its own set of accepted fields (types, allowed
values, defaults). `--render`/`--geo` are just the two common ones promoted to
dedicated flags; anything else a provider accepts goes through `--opt`, validated
against that provider's own declared options — not a fixed list built into the CLI.
`--template`, `--geo` and `--opt` all need `--provider`, with or without
`--ladder`; without it they're a usage error. `--geo` and `--opt` also work with a
provider step in `--ladder=<steps>`. `--render` without `--provider` opens
a browser instead (see "`--browser`" above).

```
$ pobear scrape https://example.com --provider decodo --opt geo=us --print-spec
{
  "version": 1,
  "source": { "urls": ["https://example.com"] },
  "fetch": { "use": "provider", "name": "decodo", "options": { "geo": "us" } }
}
```

```
$ pobear scrape https://example.com --provider decodo --opt sessionId=abc
pobear: decodo has no option "sessionId"
$ echo $?
3

$ pobear scrape https://example.com --opt render=true          # no --provider set
pobear: --opt needs --provider to be set
$ echo $?
3
```

#### Defaults and unset-option warnings

A manifest can give an option a `default` (`PROVIDER_REFERENCE.md` §6), which fills
it in when the job leaves it out. That happens when the request is sent, so
`--print-spec` shows only what you set. An option marked `warnIfUnset` also prints
one warning line on stderr before the run when the job leaves it out. It doesn't
change the exit code, and `--print-spec` doesn't print it.

Decodo's templates that take a `geo` default to US results and warn, since a page
fetched without one can come back from another country (prices in the wrong
currency, for example). The default is `us` for most templates, the ZIP code
`10001` for Amazon targets, and `United States` for Bing, the formats those
targets accept. An Amazon ZIP code suits the default `.com` domain; with another
`domain`, pass a `--geo` of your own:

```
$ pobear scrape https://www.amazon.com/dp/B0EXAMPLE --provider decodo --template amazon
pobear: warning: no geo set for decodo (template amazon), using "10001"; pass --opt geo=<value> to choose
...
fetched 1, errors 0, skipped 0
```

`--geo <code>` (or `--opt geo=<code>`) sets the country and removes the warning.
`--opt geo=` sets it to empty: the provider receives no `geo` at all, and nothing
is printed. `--geo ''` doesn't do that; it counts as not set, so it gets the
default and the warning. `pobear run` warns the same way for a spec without
`fetch.options.geo`, with the hint `set fetch.options.geo to choose`.

Every `--provider` also needs a saved credential (see `pobear auth <provider>` below) —
without one, the CLI fails before any fetch is attempted:

```
$ pobear scrape https://example.com --provider decodo
pobear: missing credential for provider "decodo" (run: pobear auth decodo)
$ echo $?
1
```

### `--template <name>` — when a provider has more than one mode

Some providers accept a completely different field set depending on what kind of
page you're asking for — Decodo's `universal` template takes `render`/`geo`; its
`google` template takes `page_count` and `parse` as well. `--opt` is always
validated against whichever template is currently selected, not the provider's
full field list.

```
$ pobear scrape https://www.google.com/search?q=pobear --provider decodo --template google --opt page_count=2 --print-spec
{
  "version": 1,
  "source": { "urls": ["https://www.google.com/search?q=pobear"] },
  "fetch": { "use": "provider", "name": "decodo", "template": "google", "options": { "page_count": 2 } }
}
```

```
$ pobear scrape https://example.com --provider decodo --opt page_count=2    # no --template: wrong mode for this field
pobear: decodo template "universal" has no option "page_count" (did you mean --template google?)
$ echo $?
3
```

The suggestion only names a template that takes the same kind of item as the
command line: a URL here, a query with `--query`.

If a provider declares only one template, or marks one `default: true`, omitting
`--template` just uses it — the flag only becomes required when there's a real
choice to make.

### `--query <text>` — templates that take a search term or product ID

Some provider templates don't take a URL at all: Decodo's `google_search` takes a
search term, `walmart_product` a product ID. Such a template declares
`input: query` (`PROVIDER_REFERENCE.md` §8), and its items come from `--query`
(repeatable) or `--query-file` instead of the positional argument. A search term
and a product ID are both passed as `--query`; the template decides which API
field the value goes into.

```
$ pobear scrape --provider decodo --template walmart_product --query 5253396052 --query 00123 --print-spec
{
  "version": 1,
  "source": { "queries": ["5253396052", "00123"] },
  "fetch": { "use": "provider", "name": "decodo", "template": "walmart_product" }
}
```

Queries go straight to the provider: there's no page to fetch directly, so
`--provider` is required, and `--proxy`, `--ladder` and `--profile` are
rejected. Each `--query` value is one item, commas and spaces included. In a
`--query-file`, a line starting with `#` is a comment, so pass a query that
starts with `#` with `--query`.

Mixing up the kinds is an error before anything is sent, with exit `3`:

```
$ pobear scrape --provider decodo --query "iphone 15"    # universal, the default template, takes a URL
pobear: decodo template "universal" takes a URL, not --query; templates that take a query: amazon_bestsellers, amazon_pricing, …, youtube_subtitles
$ pobear scrape https://example.com --provider decodo --template google_search
pobear: decodo template "google_search" takes a query: pass --query instead of a URL
$ pobear crawl https://example.com --provider decodo --template google_search
pobear: decodo template "google_search" takes a query; crawl only follows URLs
```

`pobear run` checks the same rule on `source.queries`/`source.urls` against the
template's `input` (`JOB_SPEC_REFERENCE.md` §8).

### Discovering a provider's fields — built for agents, not just humans

Free-text `--help` is fine for a person skimming, but fragile for a program parsing
it. Two ways to find out what a provider accepts, one for each:

```
$ pobear scrape --provider decodo --help
...generic scrape flags...

Provider "decodo" — 2 templates (default: universal). Pass --template to switch.

  universal (default)
    --opt render=<bool>                default: false
    --opt geo=<string>                 pattern: ^[a-z]{2}$

  amazon_product (input: query, use --query)
    --opt domain=<enum: com|co.uk|de>  default: com
```

```
$ pobear providers decodo --json
{"name":"decodo","templates":[
  {"name":"universal","default":true,"input":"url","options":[
    {"name":"render","type":"bool","default":false},
    {"name":"geo","type":"string","pattern":"^[a-z]{2}$","warnIfUnset":true}]},
  {"name":"amazon_product","input":"query","options":[
    {"name":"domain","type":"enum","values":["com","co.uk","de"],"default":"com"}]}
]}
```

Each template's `input` is always present, `url` or `query`, so a program
doesn't need to know the manifest default. A manifest without templates carries
a top-level `"input"` instead.

`--json` is the stable contract for programmatic use — it's the manifest's own
validated schema, re-serialized, not text scraped from a help screen. An agent
driving `pobear` should call this once per provider it plans to use, not parse
`--help`.

---

## `pobear crawl <url>`

Takes exactly one starting URL, which must be an absolute `http`/`https` URL (a
list file, as `scrape` takes, isn't accepted) — there's no CLI flag to add extra seeds. A crawl
with multiple seeds (`source.crawl.seeds` with 2+ entries) is only reachable by
writing the job spec directly and running it with `pobear run`.

Everything `scrape` has, plus:

| Flag | Default | Notes |
|---|---|---|
| `-d, --depth <n>` | 1 | link-following depth; `0` = seeds only |
| `--max-pages <n>` | 100 | |
| `--max-duration <duration>` | no limit | stop the whole crawl after this long, even if `max-pages` isn't reached |
| `-s, --scope same-host\|same-domain\|any` | `same-host` | |
| `-i, --include <glob>` | — | repeatable |
| `--exclude <glob>` | — | repeatable; wins over include |
| `--sitemap` | **on** | also seed from `/sitemap.xml`; pass `--sitemap=false` to turn off |
| `--ignore-robots` | off | `robots.txt` is respected by default |
| `--no-redirects` | off | treat a `3xx` response as a dead end instead of following it |
| `--rps <n>` | **16** | (different default from `scrape`) |

`--timeout` (above, inherited from `scrape`) caps one fetch; `--max-duration` caps the
whole crawl — a crawl can have thousands of individually-fast fetches and still run
long past the point you wanted it to stop.

```
$ pobear crawl https://example.com --depth 2 --print-spec
{
  "version": 1,
  "source": { "crawl": { "seeds": ["https://example.com"], "depth": 2, "sitemap": true } },
  "fetch": { "use": "local" },
  "limits": { "rps": 16 }
}
```

`limits.rps` and `source.crawl.sitemap` are printed even though `16` and `true` are
`crawl`'s own defaults, because a bare spec defaults `rps` to `0` and `sitemap` to
`false`. "Omitted" means "`pobear run` would apply this same value anyway", so any
field where `crawl`'s CLI default differs from the spec default is written out —
otherwise piping the spec into `run` would silently produce a different job.

`--print-spec-verbose` shows the same job with every default filled in, including
the ones `crawl` sets differently than `scrape` (`limits.rps: 16` here, not `0`):

```
$ pobear crawl https://example.com --depth 2 --print-spec-verbose
{
  "version": 1,
  "source": { "crawl": { "seeds": ["https://example.com"], "depth": 2,
    "maxPages": 100, "maxDuration": "", "scope": "same-host", "include": [], "exclude": [],
    "sitemap": true, "robots": "respect" } },
  "fetch": { "use": "local", "ladder": false, "profile": "chrome", "timeout": "30s", "noRedirects": false },
  "limits": { "concurrency": 8, "rps": 16, "retries": 3, "backoff": "exponential", "pluginConcurrency": 0, "pluginTimeout": "30s", "maxProviderRequests": 0 },
  "stages": [],
  "sink": { "use": "stdout", "body": false }
}
```

```
$ pobear crawl https://example.com --depth 1 --extract markdown --out pages.ndjson
fetched 2, errors 0, skipped 0
$ cat pages.ndjson
{"url":"https://example.com/","finalUrl":"https://example.com/","parentUrl":"","status":200,"depth":0,"data":{"markdown":"# Example Domain..."},"tier":"local"}
{"url":"https://example.com/about","finalUrl":"https://example.com/about","parentUrl":"https://example.com/","status":200,"depth":1,"data":{"markdown":"# About..."},"tier":"local"}
```

`parentUrl` is the page a URL was discovered on — empty for a seed, otherwise the
`url` of whichever fetched page linked to it. Useful for debugging a crawl's shape
and for reconstructing the link graph afterward; it's carried on every item
regardless of extraction stage, not just when crawling.

---

## `pobear run <job.yaml|->`

| Flag | Default | Notes |
|---|---|---|
| `--print-spec` | off | print the parsed spec, don't run it — fields at their default are omitted |
| `--print-spec-verbose` | off | like `--print-spec`, but every field is shown fully resolved, defaults included |

Pass `-` instead of a path to read the spec from stdin — which means the output of
`--print-spec` from any other command is itself a valid input to `run`:

```
$ pobear run examples/job.yaml
{"url":"https://books.toscrape.com/","status":200, …}
{"url":"https://books.toscrape.com/catalogue/page-2.html","status":200, …}
fetched 50, errors 0, skipped 0
```

```
$ pobear scrape https://ip.decodo.com --print-spec | pobear run -
{"url":"https://ip.decodo.com","status":200, …}
fetched 1, errors 0, skipped 0
```

```
$ echo 'fetch: {use: local}' > bad.yaml     # neither urls nor crawl set
$ pobear run bad.yaml
pobear: spec: `source` must set exactly one of `urls`, `queries` or `crawl`, got none
$ echo $?
3
```

---

## `pobear providers [name]`

| Flag | Default | Notes |
|---|---|---|
| `--json` | off | machine-readable schema instead of the human-readable table — see below |

With no name, lists every installed manifest, one line each:

```
$ pobear providers
decodo       https://data.decodo.com/v1/scrape templates: universal (default), amazon_product
```

```
$ pobear providers                    # no manifests installed
no providers installed (looked in providers)
```

With a name, describes that one manifest in full — every template, every option,
its type, constraints, and default:

```
$ pobear providers decodo
decodo — https://data.decodo.com/v1/scrape

  universal (default)
    render   bool                              default: false
    geo      string   pattern: ^[a-z]{2}$

  amazon_product (input: query)
    domain   enum: com, co.uk, de              default: com
```

A template whose `input` is `query` is marked `(input: query)`: its items come
from `scrape --query`, not a URL (see "`--query`" above). A manifest without
templates is marked the same way, on a line of its own above its options.

`--json` prints the same information as a stable, parseable document instead —
see the `--template` section above for an example. This is the recommended way for
an agent to learn a provider's fields; `--help`/the table above are for a human
skimming, not for a program to parse.

```
$ pobear providers bogus-provider
pobear: unknown provider "bogus-provider"
$ echo $?
3
```

---

## `pobear docs`

| Flag | Default | Notes |
|---|---|---|
| `--json` | off | the same content as a parseable document |

Prints the contract for driving pobear from a script or agent: the command list,
what goes to stdout versus stderr, the fields on an emitted item, the exit codes,
the named contracts below, and recipes for common tasks. It exists because
pobear ships as a single binary — an agent that installed it has no repository,
so anything documented only in `/docs` never reaches it.

```
$ pobear docs --json
{
  "version": "0.1.0",
  "commands": [{"name": "auth", "summary": "Save a credential for a provider"}, ...],
  "exitCodes": [{"code": 0, "meaning": "everything succeeded"}, ...],
  "output": {
    "stdout": "one NDJSON object per fetched item",
    "stderr": "any `pobear: warning:` lines (provider options left unset, before the run), the `fetched N, errors N, skipped N` summary, and one detail line per failed URL or query (a query in double quotes)",
    "itemFields": ["url", "query", "finalUrl", "parentUrl", "status", "body", "depth", "data", "tier", "blockReason", "attempts"]
  },
  "contracts": [{"id": "provider-schema", "summary": "..."}, ...],
  "recipes": [{"id": "find-by-name", "summary": "...", "steps": ["json=$(pobear scrape ...)", "url=$(... | jq ...)", "pobear scrape \"$url\" ..."]}]
}
```

Each contract carries a stable `id` — `provider-schema`, `spec-round-trip`,
`bare-output`, `item-subject`, `item-body`, `empty-extraction`, `soft-block`, `block-reason`,
`telemetry`. The `summary` wording may be
edited; an `id` is the handle a caller keys off, so renaming one is a breaking
change to the contract rather than a rewording.

A recipe is a task written out as shell lines to run in order (`steps`), with
the same `id` rule. Each step is one command, so its exit code is that
command's: stop at the first step that exits non-zero. `find-by-name` finds a
page whose URL the caller doesn't know: it searches Google through the
`decodo` provider's `google_search` template with `--opt parse=true --bare`
(with no extraction, `--bare` prints the parsed result as it came), takes the
first organic result's URL with `jq`, then scrapes that URL with `--ladder`,
so the provider is only used if a direct fetch is blocked. The search and the
`jq` are separate steps rather than one pipeline: a pipeline's exit code is
`jq`'s, which would hide a failed search (a missing credential exits `1`). With
no organic result, `jq -e` and `// empty` make the second step exit non-zero
with an empty `$url`, rather than passing the string `null` on.

`exitCodes` is generated from the same constants the CLI exits with, and
`itemFields` is pinned on both sides by tests, so neither can drift from the
behaviour it describes without a test failing.

---

## `pobear mcp`

No flags. Runs an [MCP](https://modelcontextprotocol.io) server on stdin/stdout,
so an MCP client (Claude Code, an IDE, the MCP Inspector) can scrape and crawl
through pobear as tool calls instead of running it as a subprocess and parsing
NDJSON. It is not run by hand: the client starts it and talks to it.

```
$ claude mcp add pobear -- pobear mcp
```

Any other client takes the same command in its server config:

```json
{ "mcpServers": { "pobear": { "command": "pobear", "args": ["mcp"] } } }
```

The server offers two tools, `scrape` and `crawl`. Each one builds a job spec
from its input the same way the matching command builds one from flags, runs it
in-process, and returns the result as the tool's structured content (also
serialized as JSON in its text content). Credentials, provider manifests and browser
manifests are the same ones the CLI uses: a provider needs `pobear auth <provider>`
before a tool call can use it. A tool call can name an installed browser, but not a
program to run or its arguments. The browser is started for each call and closed when
the call ends.

The server never asks about usage stats. Each tool call follows the saved answer, or
`POBEAR_TELEMETRY` in the server's `env` (`TELEMETRY.md`).

stdout carries the protocol and nothing else: no NDJSON, no summary line, no
warnings. Warnings come back inside the tool result instead.

| Exit code | When |
|---|---|
| 0 | the client closed stdin (the normal way a session ends) |
| 3 | `pobear mcp` was given an argument |
| 5 | the transport failed; the error is printed to stderr |
| 129, 130, 143 | stopped by a signal; running tool calls are cut off and their browser is closed |

### Tool inputs

`url` is the only required input. Every other input is optional, and leaving it
out (or passing `0`, `false` or `""`) means the default.

Both tools take these fetch inputs:

| Input | CLI flag | Default |
|---|---|---|
| `url` | positional argument | — (required; one absolute `http`/`https` URL) |
| `extract` | `--extract` | `markdown-only-main` (also `markdown` or `raw`) |
| `css` | `--css`, as `{"name": "selector"}` | — |
| `includeTags` | `--include-tags`, as a list | — |
| `excludeTags` | `--exclude-tags`, as a list | — |
| `ladder` | `--ladder`: `true`, or a list of steps such as `["local", "local+chrome"]` | off |
| `proxy` | `--proxy` | — |
| `provider` | `--provider` | — |
| `template` | `--template` | the provider's default |
| `render` | `--render` | off |
| `browser` | `--browser` | — |
| `geo` | `--geo` | — |
| `options` | `--opt`, as `{"name": "value"}` | — (provider only) |
| `providers` | `--opt` for each provider in a list of steps, as `{"acme": {"options": {"geo": "us"}}}` | — |
| `headers` | `--header`, as `{"Name": "value"}` | — |
| `expect` | `--expect` | — |
| `timeout` | `--timeout` | `30s` |
| `maxChars` | — | `40000` for `scrape`, `2000` for `crawl` |

With several providers in `ladder`, set their options in `providers`; `geo` and `options`
are for a single provider and can't be combined with it. `template` can't be combined with
a list of steps.

A `css` or `options` key can't contain `=`, and a `headers` key can't contain
`:`; any of these keys that is empty or only spaces is refused too. Each is a
tool error.

`crawl` also takes:

| Input | CLI flag | Default | CLI default |
|---|---|---|---|
| `depth` | `--depth` | 1 | 1 |
| `maxPages` | `--max-pages` | **10** | 100 |
| `maxDuration` | `--max-duration`, must be > 0 | **`2m`** | no limit |
| `scope` | `--scope` | `same-host` | `same-host` |
| `include` | `--include`, as a list | — | — |
| `exclude` | `--exclude`, as a list | — | — |
| `sitemap` | `--sitemap` | **off** | on |
| `ignoreRobots` | `--ignore-robots` | off | off |

The defaults that differ from the CLI keep one tool call inside what an agent
can read: MCP clients limit how much of a tool result they show inline (Claude
Code saves large results to a file and cuts off at 25,000 tokens by default),
so a crawl returns at most 10 pages of 2,000 characters, about 20,000 in all,
unless asked for more, and stops after 2 minutes. The sitemap is off so that a small
page budget goes to the links on the requested page rather than to sitemap
entries. `depth: 0` means the default of 1; use `scrape` for a single page.

Scrape always fetches exactly one URL: there is no list input and no `query`
input for templates that take a search term — call the tool once per URL.
Concurrency, retries, rps and the provider request cap stay at the `scrape` and
`crawl` command defaults.

### Tool results

`scrape` returns one page; `crawl` returns `pages` plus `succeeded`, `failed`
and `skipped` counts. A page has these fields, each left out when empty except
`depth`, which every crawl page has (`0` for the starting URL):

| Field | Meaning |
|---|---|
| `url`, `finalUrl` | the requested URL, and where redirects ended |
| `parentUrl`, `depth` | crawl only: the page the link was found on, and how many links away from the starting URL it is |
| `ok` | `true` if the page was fetched and its stages ran |
| `status` | HTTP status of the last attempt |
| `tier` | the fetch tier that served the page, or the last one tried if it failed |
| `step` | with a list of steps in `ladder`, the step that served the page, or the last one tried |
| `blockReason` | why a tier was blocked: on a failed page, why it failed; on a successful page, the block the ladder got past |
| `attempts` | one entry per attempt (`tier`, `step`, `status`, `reason`, `ms`): on a failed page always, on a successful page only when it took more than one |
| `markdown` | the page as markdown (`extract: markdown` or `markdown-only-main`) |
| `body` | the response body (`extract: raw`) |
| `truncated` | `markdown` or `body` was cut at `maxChars` characters |
| `data` | the `css` fields |
| `error`, `kind` | on a failed page, the error and its class (`blocked`, `rateLimit`, `timeout`, `network`, `http`, …) |
| `warnings` | top level, not per page: the warnings the CLI prints to stderr, naming tool inputs instead of flags (for example a provider option left unset: `set options.geo to choose`) |

A blocked or failed page is a normal result with `ok: false`, not a tool
error, so it still carries its tier, status and block reason:

```json
{
  "url": "https://example.com/pricing",
  "ok": false,
  "status": 403,
  "tier": "proxy",
  "blockReason": "challenge-header:cloudflare",
  "attempts": [
    {"tier": "local", "status": 403, "reason": "status-403", "ms": 212},
    {"tier": "proxy", "status": 403, "reason": "challenge-header:cloudflare", "ms": 640}
  ],
  "error": "tiers: http status 403: challenge header (cloudflare)",
  "kind": "blocked"
}
```

A tool error (`isError: true`, the message as text, no structured content) means
nothing was fetched: an invalid input (a relative `url`, an unknown extractor,
`proxy` and `provider` without `ladder`, `template` or `options` without
`provider`, `browser` with `provider` or `ladder`, an unknown `browser`, an invalid,
repeated or unusable step in `ladder`, an invalid `css`, `includeTags` or `excludeTags` selector,
`includeTags` or `excludeTags` with `extract: raw`), a spec the input can't produce, a
provider with no saved credential (`missing credential for provider "decodo"
(run: pobear auth decodo)`), a browser that isn't installed, or a job that couldn't run at all. Messages name
the tool input, not the CLI flag or the job spec field:

```
extract must be one of raw, markdown, markdown-only-main, got "css"
maxDuration must be > 0, got "0s"
includeTags needs extract markdown or markdown-only-main
```

In `crawl`, pages that were fetched come first, sorted by depth then URL, then
the failed pages, sorted the same way. Skipped URLs (out of scope, excluded, disallowed
by `robots.txt`, over `maxPages`) are only counted.

### Trying it by hand

Use the MCP Inspector, which starts the server and keeps the session open:

```
$ npx @modelcontextprotocol/inspector pobear mcp
```

Piping requests in (`printf '...' | pobear mcp`) usually prints nothing: stdin
closes as soon as the input is written, which ends the session and drops any
request still in flight. A client keeps stdin open for the whole session.

---

## `pobear auth <provider>`

No flags. Prompts for a secret on stderr. When stdin is a real terminal, the
keystrokes aren't echoed at all as you type (the same as a `sudo` password
prompt — no asterisks either, just nothing shown until you hit Enter). When
stdin isn't a terminal (piped input, e.g. `echo "$TOKEN" | pobear auth decodo`,
or a script/CI feeding it directly), there's nothing to suppress, so it reads
the piped line as-is.

```
$ pobear auth decodo
decodo token:
saved POBEAR_PROVIDER_DECODO_TOKEN to /Users/you/.pobear/credentials
```

```
$ pobear auth bogus-provider
pobear: unknown provider "bogus-provider"
$ echo $?
3
```

An empty secret is rejected and nothing is written, so hitting Enter at the
prompt can't overwrite a working credential with nothing:

```
$ pobear auth decodo
decodo token:
pobear: no secret entered; POBEAR_PROVIDER_DECODO_TOKEN left unchanged
$ echo $?
3
```

---

## `pobear telemetry <status|on|off>`

No flags. Shows or changes whether pobear sends usage stats. They are off until the
user turns them on; `TELEMETRY.md` lists everything that is sent.

```
$ pobear telemetry on
telemetry: on (saved in /Users/you/.pobear/telemetry.json)

$ pobear telemetry status
telemetry: on (saved in /Users/you/.pobear/telemetry.json)
install ID: 09165313-cee2-415c-b5c9-27004fdd484b
```

The part in parentheses is the setting that decided it. `DO_NOT_TRACK` and
`POBEAR_TELEMETRY` win over the saved answer, and `on` or `off` says so:

```
$ DO_NOT_TRACK=1 pobear telemetry on
saved as on, but another setting wins
telemetry: off (DO_NOT_TRACK is set)
```

A build without a PostHog key, such as `go build`, is always off:

```
$ pobear telemetry status
telemetry: off (this build has no PostHog key)
```

Any other argument exits `3`. `install.sh` runs `pobear telemetry ask`, which is left
out of `--help`: it asks the question if it hasn't been answered yet, and does
nothing without a terminal.

### The question on the first run

The first `scrape`, `crawl`, `run` or wizard session in a terminal asks before it
starts. The question goes to stderr, and anything except `y` or `yes` means no:

```
$ pobear scrape https://example.com

Help improve pobear by sharing usage stats?

  Sent:        run results, counts, the features used and your operating system,
               with a random ID so installs can be counted
  Never sent:  URLs, domains, queries, headers, provider names, credentials,
               error messages, file paths

Stats are stored in PostHog (EU).

Send usage stats? [y/N]
```

---

## `pobear` (no arguments) / `pobear wizard`

Either launches interactive mode: a full-screen terminal UI, not a one-shot Q&A.
Treat every screen below as an illustration of intended behavior, not a guarantee
of exact wording or layout.

**Navigation model:**
- A main menu of actions. Selecting one opens a **form screen** for it — every
  field for that action is visible and editable at once, in any order, not asked
  one-by-one.
- `esc` always goes back a screen (form → menu), never quits outright.
- Editing one field can change what else is on screen: irrelevant fields disappear,
  newly-relevant fields appear, defaults change to match. The form always reflects
  a single valid job spec for the current field values — there's no state where
  the visible fields don't correspond to something the spec would actually accept.
- Actions (`Save`, `Run`) sit at the bottom of every form and act on the
  spec as currently filled in.

### Main menu

```
┌─ pobear ───────────────────────────────────────────┐
│                                                    │
│   › Scrape a page                                  │
│     Crawl a site                                   │
│     Manage providers                               │
│     Quit                                           │
│                                                    │
└────────────────────────────────────────────────────┘
  ↑/↓ move   enter select   q quit
```

### Scrape — form screen, initial state

The `URL` field is a small text area, not a single line — paste or type one URL
per line to scrape several pages in one run. `Local`, `Proxy`, and `Provider` are
three rows, one per fetch tier, each starting unconfigured (`— not set`); `Browser`
is `off` (see "Loading pages in a browser" below); `Extract`
defaults to `bare` (no extraction stage; the scraped page is returned as-is, same
as CLI's default `--extract ""`).

```
┌─ Scrape ─────────────────────────────────────────────────────── esc: back to menu ─┐
│                                                                                    │
│› URL            (one per line)                                                     │
│  Local          — not set      (enter to configure)                                │
│  Proxy          — not set      (enter to configure)                                │
│  Provider       — not set      (enter to configure)                                │
│  Browser        off            (←/→ to load pages in an installed browser)         │
│  Extract        bare           (the fetched body, no envelope)                     │
│  Concurrency    8                                                                  │
│  Retries        3                                                                  │
│  [ Save as job.yaml ]                                                              │
│  [ Run ]                                                                           │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
  ↑/↓ move   enter edit   esc back
```

### Each tier row opens its own screen

Pressing `enter` on `Local`, `Proxy`, or `Provider` pushes a dedicated screen for
that tier; each tier's own fields live there and nowhere else: `Profile` for
`Local`; `Proxy URL` and `Profile` for `Proxy`; `Provider`, `Template`, and that
provider's declared options for `Provider`. Every tier screen ends with three
buttons: `[ Save changes ]`, `[ Clear ]` and `[ Close ]`.

On these screens `enter` on a field moves to the next row, and `←`/`→` change a
choice field such as `Profile`. `enter` on `[ Save changes ]` saves the screen's
fields and returns to the main form. `[ Close ]` and `esc` return without saving,
so the tier keeps its previous values — including its provider, template and
options after picking others. While the screen differs from how it opened, the
border hint reads `unsaved changes · esc: discard` instead of `esc: cancel`;
undoing the edit brings `esc: cancel` back. `[ Clear ]` stays on the screen and empties the
tier there: `Profile` goes to `off` on `Local`, `Proxy URL` is emptied on
`Proxy`, and `Provider` goes back to `— not set`; the cursor moves to the first
row. `[ Save changes ]` then unsets the tier, and `[ Close ]` keeps it as it was.
On `Provider` and `Template`, `enter` opens a picker instead (see "Choosing a
provider or template" below). The footer follows the cursor: `enter next` on a
field, `enter choose provider` / `enter choose template` on those two rows, and
`enter save changes`, `enter clear` and `enter close` on the buttons.

`Local`'s `Profile` starts with `off`, and shows `off` until the tier is
configured. Picking a browser profile and choosing `[ Save changes ]` configures
it; saving with `off` leaves it unset. `Local` and `Proxy` share the profile, so
saving `Local` as `off` keeps the profile `Proxy` uses; `Proxy`'s `Profile` has
no `off`. A fresh `Local` screen:

```
┌─ Local ────────────────────────────────────────────────────────────── esc: cancel ─┐
│                                                                                    │
│› Profile        off            (don't fetch directly)                              │
│  [ Save changes ]                                                                  │
│  [ Clear ]                                                                         │
│  [ Close ]                                                                         │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
  ↑/↓ move   ←/→ change   enter next   esc cancel
```

Back on the main form, the row shows a `✓` and a short summary of that tier's own
configuration once it's been saved — after `→` to `chrome` and `[ Save changes ]`,
`Local` reads `✓ chrome`; a tier never saved, or saved empty, reads `— not set`:

```
│› Local          ✓ chrome       (enter to configure)                                │
│  Proxy          — not set      (enter to configure)                                │
│  Provider       — not set      (enter to configure)                                │
```

### Provider — same fields as before, now on their own screen

Selecting `Provider` and pressing `enter` opens a screen with `Provider` plus
whatever fields **that provider's manifest declares** (`PROVIDER_REFERENCE.md`
§6) below it. Until a provider is chosen, `Provider` reads `— not set` and is the
only field; with no provider installed at all it reads `(none configured)`.
Decodo's `universal` template declares options such as `render`, `headless`,
`proxy_pool` and `geo`, so those are what show up — a provider with a `device`
option instead would show `Device`, not those. The form isn't hardcoded to any
provider's fields; it reads them the same way `--opt` validation does. An option
field left empty isn't sent at all, the same as leaving out `--opt`; clearing a
field that shows a default (such as `Geo`) sends no value instead, the same as
`--opt geo=`. The real Decodo manifest declares many templates, so `Provider`
here is immediately followed by a `Template` field:

```
┌─ Provider ─────────────────────────────────────────────────────────── esc: cancel ─┐
│                                                                                    │
│  Provider       decodo         (enter to choose)                                   │
│› Template       universal      (enter to choose)                                   │
│  Render         false          (universal option)                                  │
│  Headless       html           (universal option)                                  │
│  Proxy pool     premium        (universal option)                                  │
│  Geo            us             (universal option)                                  │
│  Locale                        (universal option)                                  │
│  Device type                   (universal option)                                  │
│  Http method                   (universal option)                                  │
│  Payload                       (universal option)                                  │
│  Session id                    (universal option)                                  │
│  [ Save changes ]                                                                  │
│  [ Clear ]                                                                         │
│  [ Close ]                                                                         │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
  ↑/↓ move   enter choose template   esc cancel
```

If `Provider` has no stored credential, pressing `enter` on `[ Run ]` back on the
main form shows an error naming the provider and pointing at `Manage providers`
(or `pobear auth <name>`) instead of starting the run — `Save` never checks,
since writing a spec to disk doesn't call the provider at all. Picking a
different provider re-reads that provider's manifest and swaps the field list
below it accordingly, resetting `Template` and its options. Back on the main
form, `Provider`'s summary combines both: `✓ decodo / universal`.

Any provider that declares two or more templates gets this `Template` field —
regardless of whether one is marked `default` — so every template the CLI's
`--template` flag can reach is reachable from the wizard too, not just the
default. It defaults to the manifest's `default: true` template if one exists,
otherwise the first declared template. Picking a different template re-reads that
template's declared options and swaps the field list below it, the same way
picking a provider does. If the manifest has only one template, the `Template`
field never appears at all — there's nothing to choose.

### Choosing a provider or template

On the `Provider` or `Template` row, `enter`, `→`, or typing a character opens a
list of every installed provider, or every template the provider declares, with
the current one highlighted. A typed character becomes the start of the filter.
Typing filters the list to names that contain the text anywhere, ignoring case,
so `search` finds `amazon_search`, `google_search` and the rest. `backspace`
widens it again. Templates that take a query instead of a URL are marked
`(query)`. The box keeps its height while you filter, and the line at the bottom
counts the matches:

```
┌─ Template ───────────────────────────────────────────── enter: pick   esc: cancel ─┐
│Filter  amazon                                                                      │
│                                                                                    │
│› amazon                                                                            │
│  amazon_bestsellers       (query)                                                  │
│  amazon_pricing           (query)                                                  │
│  amazon_product           (query)                                                  │
│  amazon_search            (query)                                                  │
│  amazon_sellers           (query)                                                  │
│                                                                                    │
│                                                                                    │
│                                                                                    │
│                                                                                    │
│                                                                                    │
│6 of 34 templates                                                                   │
└────────────────────────────────────────────────────────────────────────────────────┘
  ↑/↓ move   type to filter   enter pick   esc cancel
```

When the list is longer than the box, it scrolls with the cursor and the bottom
line shows which part is visible, for example `1-10 shown · 34 templates`. With
no match the list reads `no templates match "<text>"` (or `providers`), and
`enter` does nothing.

`enter` picks the highlighted entry and returns to the `Provider` screen with the
cursor on the next row: `Template` after a provider, the template's first option
after a template, or `[ Save changes ]` when there are no more fields. Picking a
different provider or template resets the options to the manifest's defaults;
picking the current one again keeps them. `esc` returns without changing
anything. A pick is part of the `Provider` screen's edits: `[ Save changes ]`
saves it, and `[ Close ]` or `esc` there discards it along with everything else.

### A template that takes a query

When the chosen template takes a search term or product ID instead of a URL
(`input: query`, e.g. Decodo's `google_search` or `walmart_product` — see
"`--query`" above), the main form follows it: the text area is relabelled
`Query`, one per line, and the `Local`, `Proxy`, `Browser` and `Ladder` rows are hidden, since a
query can only go to the provider. The job is built as `source.queries` with
`fetch.use: provider`, the same spec `scrape --query` produces. Whatever was
configured on `Local`, `Proxy`, `Browser` or `Ladder` is kept, not cleared: switching back to a
template that takes a URL brings the rows back as they were.

On the results screen, each row shows its query where a URL would be, and the
item detail's JSON carries `query` instead of `url`/`finalUrl`. On the Crawl
form, the template picker leaves templates that take a query out (a crawl only
follows URLs), and a provider with no template that takes a URL isn't offered
there at all.

```
│› Query          (one per line)                                                     │
│  Provider       ✓ decodo / google_search (enter to configure)                      │
│  Extract        bare           (the fetched body, no envelope)                     │
```

### Configuring more than one tier turns on escalation automatically

With the `Ladder` row empty, configuring more than one tier —
`Local` and `Provider`, say — is itself what turns escalation on: `fetch.use`
becomes the lowest configured tier, `fetch.ladder` becomes `true`, and a fetch
that comes back blocked, rate-limited or timed out climbs to the next configured tier up
(`JOB_SPEC_REFERENCE.md` §4). Configuring exactly one tier behaves exactly as
before — `fetch.use` is that tier, `ladder` stays `false`:

```
│   › Local          ✓ chrome        (enter to configure)                              │
│      Proxy          — not set     (enter to configure)                               │
│      Provider        ✓ decodo / universal     (enter to configure)                   │
```

This produces `fetch: {use: local, ladder: true, name: decodo, template:
universal, ...}` — `Local` fetches first, escalating to `Provider` only on a
block, rate limit or timeout. `Save`/`Run` require at least one tier configured, unless
`Browser` is on or `Ladder` lists steps; pressing
`[ Run ]` with all three still `— not set` shows `✗ configure at least one of
Local/Proxy/Provider` instead of starting.

### Loading pages in a browser

The `Browser` row on both forms is the wizard's `--browser`: `←`/`→` go through
`off`, `chrome` and the browsers added as manifests (`BROWSER_REFERENCE.md`).

```
│  Local          — not set      (enter to configure)                                │
│  Proxy          ✓ http://p.test (enter to configure)                               │
│  Provider       — not set      (enter to configure)                                │
│› Browser        chrome         (runs the page's JavaScript; Profile isn't used)    │
```

With no tier configured, the browser fetches directly; with `Local` or `Proxy` it
uses that one, and the tier's `Profile` has no effect. With both, or with `Provider`,
`Save` and `Run` show an error instead, for example `✗ Browser can't be combined with
Provider: use Ladder, e.g. local+chrome,provider`.

### Choosing the ladder steps

The `Ladder` row on both forms takes the same comma-separated steps as
`--ladder=<steps>`. Leave it empty for the behaviour described above.

```
│  Local          — not set      (enter to configure)                                │
│  Proxy          ✓ http://p.test (enter to configure)                               │
│  Provider       — not set      (enter to configure)                                │
│  Browser        off            (←/→ to load pages in an installed browser)         │
│› Ladder         local,proxy+chrome                                                 │
```

- The steps decide what runs; the tier rows only supply settings. `Proxy` sets the
  proxy, `Provider` the provider and options of a plain `provider` step, and
  `Local` or `Proxy` the profile. `local` works with the `Local` row not set.
- Another provider can be a step (`provider+acme`), with its default
  options. To set options for several providers, edit the saved job.
- Provider steps use the default template, so another one in `Template` is an error.
- A configured tier that no step uses is an error, and so is a `Browser` other than `off`.
- With a template that takes a query, the row is hidden and its steps aren't used.

Quitting with `ctrl+c` while a job runs cancels it and closes its browser first; a
second `ctrl+c` quits at once.

### Changing "Extract" reacts the same way

Moving `Extract` to `css fields` replaces the single-line field with an editable
list; `bare` and `raw` return the fetched body untouched (`bare` adds no stage
and strips the result envelope in item detail too; `raw` adds a `raw` stage, so
the body is in `data.raw` inside the envelope), and `markdown` and
`markdown-only-main` add a markdown-conversion stage. The
hint next to `Extract` describes the current choice and changes as you cycle:

```
│   Extract     › css fields               (name=selector pairs below)                 │
│     title         h1                                                                 │
│     price         .price@data-value                                                  │
│     + add field                                                                      │
```

With `markdown` or `markdown-only-main`, two text areas appear under `Extract`,
the form's version of `--include-tags` and `--exclude-tags`: one CSS selector per
line, growing to four rows and then scrolling, like the URL field. Blank lines are
ignored. Switching `Extract` to another type hides them and leaves them out of the
job, and switching back brings back what you typed:

```
│  Extract        markdown-only-main (main content only, no nav/footer/banners)      │
│    Include tags .post                                                              │
│                 #main, article                                                     │
│    Exclude tags .promo                                                             │
```

### Crawl — same form model, different fields and defaults

```
┌─ Crawl ──────────────────────────────────────────────────────── esc: back to menu ─┐
│                                                                                    │
│› Starting URL                                                                      │
│  Local          — not set      (enter to configure)                                │
│  Proxy          — not set      (enter to configure)                                │
│  Provider       — not set      (enter to configure)                                │
│  Depth          1              (0 = seeds only)                                    │
│  Max pages      100            (stop after this many pages)                        │
│  Scope          same-host      (same-host / same-domain / any)                     │
│  Sitemap        true           (also seed from /sitemap.xml)                       │
│  Robots         respect        (respect / ignore robots.txt)                       │
│  Extract        bare           (the fetched body, no envelope)                     │
│  Per-host rps   16             (0 = unlimited)                                     │
│  Concurrency    8                                                                  │
│  Retries        3                                                                  │
│  [ Save as job.yaml ]                                                              │
│  [ Run ]                                                                           │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
  ↑/↓ move   enter edit   esc back
```

`Local`/`Proxy`/`Provider` behave exactly as in `Scrape`'s form above — same tier
screens, same automatic escalation once more than one is configured.

### Results — after `[ Run ]`

Pressing `[ Run ]` replaces the form with a scrollable list, one row per fetched
URL, status and a short detail preview alongside each. When a run configures more
than one tier, each row also names which tier actually served that URL — a row
reading `✓ 200 (proxy) title: ...` means that URL escalated to (or was served
directly by) `proxy`, not whatever tier the run started at. With steps in Ladder, it
names the step instead, e.g. `(local+chrome)`. `enter` on a row opens
its full detail; `w` writes every result to disk; `esc` returns to the form. If
any URL came back blocked, rate-limited or timed out, a tip line appears above the list
suggesting a higher tier (Proxy or Provider) to auto-escalate past it next time.

### Manage providers

Lists every loaded manifest — embedded and on-disk merged — with whether a
credential is stored for each (the `✓`/`✗` before the name). `enter` drills
into a manifest's full schema (same information as `pobear providers <name>`,
scrollable); `a` opens a masked input to set or replace that provider's
credential, saving and overwriting immediately on submit, the same as
`pobear auth <name>` does today — there's no separate confirm step; `d`
deletes an on-disk manifest after a `y`/`n` confirmation. A provider that's
only available via the embedded copy (nothing on disk with that name) can't
be deleted from here — there's no file to remove.

```
┌─ Manage providers ─────────────────────────────────────────────────────────────────┐
│                                                                                    │
│  › ✓ decodo    https://data.decodo.com/v1/scrape                                   │
│    ✗ acme      https://acme.example.com/scrape                                     │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
  ↑/↓ move   enter view   a auth   d delete   esc back
```

### Field reference

| Form field | Job spec field |
|---|---|
| single page / crawl (menu choice) | `source.urls` vs `source.crawl` |
| URL / Starting URL | `source.urls[]` / `source.crawl.seeds[]` |
| Depth | `source.crawl.depth` |
| Scope | `source.crawl.scope` |
| Local / Proxy / Provider (tier rows, each opens its own screen) | which tiers get configured determines `fetch.use` (the lowest configured tier) and `fetch.ladder` (`true` once 2+ are configured) |
| Ladder | `fetch.ladder` as a list of steps, in place of `fetch.use` |
| Profile (on the Local/Proxy tier screens) | `fetch.profile` (local/proxy only) |
| Proxy URL (on the Proxy tier screen) | `fetch.proxy` |
| Provider (on the Provider tier screen) | `fetch.name` |
| Template (on the Provider tier screen, multi-template providers only) | `fetch.template` |
| provider-declared fields (e.g. Headless / Geo, on the Provider tier screen) | `fetch.options.<name>` (provider only, per-manifest, per-template) |
| Extract (`bare`) | no stage added; also strips the envelope in item detail (CLI equivalent: `--bare`) |
| Extract (`raw`/`markdown`/`markdown-only-main`/`css fields`) | a stage in the pipeline (`raw` / `markdown` / `markdown-only-main` / `css`) |
| Include tags / Exclude tags (with `markdown` or `markdown-only-main`) | that stage's `includeTags` / `excludeTags`, one entry per line |
| Max pages (crawl only) | `source.crawl.maxPages` |
| Sitemap (crawl only) | `source.crawl.sitemap` |
| Robots (crawl only) | `source.crawl.robots` (`respect` / `ignore`) |
| Per-host rps (crawl only) | `limits.rps` |

---

## `pobear __rpc`

Hidden — no flags, not run by hand. Speaks the wire protocol on stdin/stdout. What SDKs spawn, never what a person types.

---

## Errors that aren't command-specific

```
$ pobear bogus
pobear: unknown command "bogus"
$ echo $?
3

$ pobear scrape --nope
pobear: unknown flag: --nope
$ echo $?
3
```

An invalid flag value is reported in terms of the flag, even when the rule it
breaks is a job spec rule. `pobear run` reports the spec path instead, since
that's what the file contains:

```
$ pobear scrape https://example.com --timeout soon
pobear: --timeout is not a valid duration: "soon"

$ pobear run job.yaml      # fetch.timeout: soon
pobear: spec: `fetch.timeout` is not a valid duration: "soon"
```

A command called without an argument it requires prints that error, then the
command's full help (flags and all) — same as `--help` would, minus the
provider-schema section below:

```
$ pobear scrape
pobear: scrape requires a URL or file argument

Usage:
  pobear scrape <url|file> [flags]

Flags:
  ...
$ echo $?
3
```

## Driving pobear from an agent

Everything an agent needs to run pobear as a subprocess and consume the result
without parsing prose. Each rule below is a contract, not a convention.

The installed binary carries this same contract: `pobear docs` prints it, and
`pobear docs --json` emits it as a parseable document. An agent with only the
binary and no access to this repository should start there; the last line of
`pobear --help` points to it. The pobear agent skill (`plugins/pobear/skills/pobear/SKILL.md`,
installed as a Claude Code plugin or by hand, see the README) tells an agent
when to use pobear at all, and points it here.

**Speak MCP if the agent can.** An MCP client gets `scrape` and `crawl` as
tools from `pobear mcp`, with results as structured tool output instead of
NDJSON and exit codes — see [`pobear mcp`](#pobear-mcp). The rest of this section
is the contract for running pobear as a subprocess.

**Discover a provider's fields from the schema, never from `--help`.**
`--help` is free text for a human skimming; its wording and layout can change.
`providers <name> --json` re-serializes the manifest's own validated schema, so
it is the stable surface:

```
$ pobear providers decodo --json
{"name":"decodo","templates":[{"name":"universal","default":true,"options":[...]}]}
```

**Build a spec, inspect it, then run it.** `--print-spec` prints the job spec
instead of running it, and that output is valid, equivalent input to `run -`.
This lets an agent construct a job from flags, check or store it, and execute it
as a separate step:

```
$ pobear scrape https://example.com --print-spec | pobear run -
```

`--print-spec-verbose` prints the same job with every default filled in. Neither
form requires a provider credential, so a spec can be generated on a machine
that has never run `pobear auth`.

**Results are on stdout, progress is on stderr.** Every fetched item is one
NDJSON object on stdout. The `fetched N, errors N, skipped N` summary, the
per-failure detail lines and any `pobear: warning:` lines go to stderr.
Redirecting stdout therefore captures exactly the data and nothing else:

```
$ pobear scrape https://example.com --css 'title=h1' > items.ndjson
fetched 1, errors 0, skipped 0          # ← stderr, still on the terminal
```

**Use `--bare` for a single value.** It drops the envelope and prints just the
extracted value, which suits substitution into another command. It requires at
most one extracted field and rejects anything ambiguous:

```
$ pobear scrape https://example.com --css 'title=h1' --bare
Example Domain

$ pobear scrape https://example.com --css 'a=h1' --css 'b=p' --bare
pobear: --bare requires at most one extracted value, but 2 fields are set (a, b)
```

**Branch on the exit code, not on the message text.** The codes are listed in
full below: `0` success, `1` auth, `3` usage, invalid spec or provider request
cap reached, `4` partial, `5` fatal. `4` is the one worth handling deliberately — some items succeeded and
their data is on stdout, so a run that exits `4` is still worth consuming.

**Skip the usage stats question.** In a terminal, a pseudo-terminal included, the
first run stops to ask about [usage stats](#pobear-telemetry-statusonoff). Set
`POBEAR_TELEMETRY=off` to skip it. Without a terminal pobear never asks and sends
nothing, unless the user turned the stats on. That is the user's decision, not the agent's.

**Check `empty` before trusting a successful run.** pobear classifies a known
vendor's challenge page and an empty or near-empty `200` page as `[blocked]`, but
a challenge page it doesn't recognize answers with a normal `200` and real text,
so that fetch cannot be classified the way a `403` can. What pobear can report is that the stages you asked for extracted nothing:

```
$ pobear scrape https://example.com --css 'price=.price'
fetched 1, errors 0, skipped 0, empty 1
```

`empty N` equal to the fetched count is the signal that a run succeeded
mechanically and produced no data — a challenge page, a layout change, or a
wrong selector all look like this. `--fail-on-empty` turns the all-empty case
into exit `5` for pipelines that must not record a run of blank items. To catch
it per page instead, pass `--expect '<selector>'` naming an element every good
page has: a page without it fails as `[blocked: expect]` (exit `4` or `5`), or
climbs with `--ladder`, instead of counting as `empty`.

---

## Exit codes, at a glance

| Code | Meaning |
|---|---|
| 0 | everything succeeded |
| 1 | auth failure |
| 3 | usage error or invalid spec (nothing was fetched), or the provider request cap was reached (`limits.maxProviderRequests`, `JOB_SPEC_REFERENCE.md` §5) — the latter even when other items succeeded |
| 4 | partial failure (some items failed) |
| 5 | fatal (everything failed, or unclassified) |
| 129, 130, 143 | stopped by a signal: `128` plus its number, so `130` for Ctrl-C, `143` for SIGTERM, `129` for SIGHUP (a closed terminal) |

**Stopping a run:** the first Ctrl-C (or SIGTERM, SIGHUP) starts no new pages, cuts
off the running ones, closes the browser and prints the summary. Pages that had
finished stay in the output, with `--out <folder>` too; pages cut off are neither
output nor counted as errors. `--bare` prints nothing, since its one page was cut
off. A second Ctrl-C quits at once, which can leave a browser's temporary
files behind; another SIGTERM or SIGHUP changes nothing.

`2` is deliberately left unused: it's the exit status Go's own runtime uses for
an unrecovered panic, so a bare `2` from `pobear` always means an actual crash,
never a classified job outcome.
