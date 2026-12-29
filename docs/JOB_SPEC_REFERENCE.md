# pobear job spec reference (spec)

This is a specification, not a record of a built system. It is the authoritative,
field-by-field rulebook for the job spec — the one document every front end (CLI
flags, a hand-written file, an SDK) produces and the engine is the only thing that
ever executes. `--print-spec`, on any command that supports it, shows this
document with every field still at its default omitted (§10); `--print-spec-verbose`
shows the same document with every default filled in, the way §11 spells out every
field's syntax. `fetch.options` carries provider-specific fields, each validated
against the schema the selected provider itself declares.

---

## 1. Top-level shape

```yaml
version: 1

source:
  urls: [https://a.test]         # exactly one of urls / queries / crawl
  queries: ["iphone 15"]
  crawl: { seeds: [https://a.test] }

fetch:
  use: local

limits: {}

stages: []

sink:
  use: stdout
```

| Key | Required | §  |
|---|---|---|
| `version` | yes | §2 |
| `source` | yes | §3 |
| `fetch` | yes | §4 |
| `limits` | no (all fields default) | §5 |
| `stages` | no (default `[]`) | §6 |
| `sink` | no (default `{use: stdout}`) | §7 |

A spec is written as YAML or JSON — one schema, two encodings. Every field name
below is exact and case-sensitive; an unrecognized key anywhere in the document is
a validation error (§8), not a silently-ignored typo.

---

## 2. `version`

| Rule |
|---|
| Must be the integer `1`. Absent, or any other value, is rejected. |

---

## 3. `source`

**Rule:** exactly one of `urls`, `queries` or `crawl` must be set. More than one
set, or none, is rejected at validation time.

### 3.1 `source.urls`

| Type | Rule |
|---|---|
| list of strings | non-empty; every entry an absolute `http`/`https` URL |

### 3.2 `source.crawl`

| Field | Type | Default | Rule |
|---|---|---|---|
| `seeds` | `[]string` | — (required) | non-empty; every entry an absolute `http`/`https` URL |
| `depth` | `int` | `0` in a bare spec; the CLI's `--depth` defaults it to `1` | `0` = seeds only, no link-following; negative rejected |
| `maxPages` | `int` | `100` (CLI default; no spec-level default) | must be `> 0` |
| `maxDuration` | duration string | `""` (no limit) | a positive duration (§9), or empty |
| `scope` | enum: `same-host` \| `same-domain` \| `any` | `same-host` | anything else rejected |
| `include` | `[]glob` | `[]` | doublestar glob syntax (`**` matches across `/`) |
| `exclude` | `[]glob` | `[]` | same syntax; **wins over `include`** when both match a URL |
| `sitemap` | `bool` | `false` | also seed the frontier from `/sitemap.xml` |
| `robots` | enum: `respect` \| `ignore` | `respect` | anything else rejected |

`depth`, `maxPages`, and `maxDuration` are independent stopping conditions — a crawl
stops the moment any one of them is hit.

**Dedup:** a crawl never fetches or queues the same URL twice — always on, not a
field. A `seed`, a `sitemap`-discovered URL, and a discovered link are all claimed
against the same run-scoped set the moment each is found, before it's ever added
to the frontier; a second sighting of an already-claimed URL is discarded
outright (not counted as `skipped` — it was never a missed fetch, since its
canonical form already ran or is already queued to). Two URLs are the same if
they're identical once the fragment is dropped and the query string is
canonicalized (both key order and, within a key, its own repeated values,
sorted) — `page#a` vs `page#b` and `?a=1&b=2` vs `?b=2&a=1` are the same URL.
No other normalization applies: scheme/host case, default ports, and trailing
slashes are compared exactly as given.

**`scope: same-host` and `www.`:** a leading `www.` is stripped from the host
before comparison, so `example.com` and `www.example.com` are treated as the
same host regardless of which one is the seed — this is the one normalization
`same-host` applies; any other subdomain (`blog.example.com`) is still a
different host under `same-host` (use `same-domain` for that).

**Link discovery:** every `<a href>` in a fetched HTML body is a candidate link,
resolved to an absolute URL against the page's own final URL (after redirects) —
an in-page `<base href>` override is not honored. Anything that isn't a
`http`/`https` URL once resolved (`mailto:`, `tel:`, `javascript:`, an unparsable
`href`) is silently dropped; it was never a crawlable candidate.

**What the frontier filters apply to:** `scope`, `include`/`exclude` and `robots`
are evaluated on every candidate before it is fetched, and again on the URL a
fetch actually landed on when a redirect moved it — a redirect into a disallowed
or out-of-scope URL is neither emitted nor followed. Seeds are the one exemption:
a URL the user named explicitly is fetched as asked, and keeps that exemption
through a redirect. Sitemap-sourced URLs are **not** seeds — the site chose them,
so every filter applies to them exactly as it does to a discovered link.

**`robots`/`sitemap` fetching:** both `<origin>/robots.txt` and
`<origin>/sitemap.xml` are always fetched via a plain, direct HTTP request,
regardless of `fetch.use` — these files are meant to be openly fetchable by any
crawler, so there's no benefit to routing them through a configured
proxy/provider, and doing so is often incoherent anyway (a provider's `template`
is bound to a specific request shape, not a generic file fetch). Robots rules
are always matched against the wildcard `User-agent: *` group. A `robots.txt`
that 404s (or any 4xx) means no restrictions apply; any other failure (network
error, another status, or a body that fails to parse) fails closed — every URL
under that origin is treated as disallowed for the rest of the crawl, not
allowed through. `sitemap.xml` follows one level of `<sitemapindex>` recursion
(an index pointing to per-section sitemaps); gzip-compressed sitemaps aren't
supported.

### 3.3 `source.queries`

| Type | Rule |
|---|---|
| list of strings | non-empty; every entry a non-blank string; requires `fetch.use: provider` |

Items that aren't URLs: a search term, a product ID, whatever a provider template
with `input: query` takes (`PROVIDER_REFERENCE.md` §8). Each entry is one item,
sent to the provider as-is: there's no page to fetch directly, so `local` and
`proxy` never see it, and `ladder` has nothing to climb (§4 already rejects
`ladder: true` at `use: provider`).

Entries must be strings. YAML reads an unquoted `5253396052` as a number and
drops the leading zeros of `00123`, so a number is rejected rather than turned
back into text that may no longer be the ID you wrote: quote it.

---

## 4. `fetch`

| Field | Type | Valid on tier | Default | Rule |
|---|---|---|---|---|
| `use` | enum: `local` \| `proxy` \| `provider` | all | — (required, unless `ladder` is a list) | selects the tier |
| `name` | string | `provider` only | — | must name an installed, loaded provider manifest |
| `template` | string | `provider` only | the manifest's `default: true` template, if any | selects one of `name`'s declared templates; required if the manifest declares 2+ templates with none marked `default` |
| `proxy` | string (URL) | `proxy` only | — | any `http`/`https`/`socks5`/`socks5h` proxy URL |
| `browser` | string | `local`, `proxy` | — | loads each page in this installed browser, e.g. `chrome`, instead of sending a plain HTTP request (below) |
| `profile` | enum: `chrome` \| `firefox` \| `safari` | `local`, `proxy` | `chrome`; none with `browser` | browser preset for plain HTTP requests: TLS fingerprint plus that browser's default request headers (below) |
| `options` | `map[string]any` | `provider` only | `{}` | validated against the selected template's declared options (or the manifest's top-level ones, if it has no templates). A declared `default` fills an option the spec leaves out, when the request is sent; a key set to `""` sends nothing (`PROVIDER_REFERENCE.md` §6) |
| `timeout` | duration string | all | `30s` | per-request timeout. For a provider, only its steps in a `ladder` list have one (below) |
| `noRedirects` | `bool` | all | `false` | `true` = a `3xx` is the final result (a success, unless it carries a challenge header, see below); its `Location` is never followed, and in crawl mode never added to the frontier |
| `headers` | `map[string]string` | all | `{}` | extra request headers; each replaces the `profile` default of the same name (below). Values must be strings, and names must be unique ignoring case |
| `ladder` | `bool`, or a list of steps | all | `false` | `true`: escalate to the next configured tier up (proxy, then provider) on the first `blocked`, `rateLimit` or `timeout` attempt; a no-op if no tier above `use` is configured. A list: escalate through these steps instead (below) |
| `providers` | mapping | a list in `ladder` | `{}` | each provider's own `options`, by provider name (below) |
| `expect` | string (CSS selector) | all | — | a `2xx` page succeeds only if at least one element in its body matches; otherwise the attempt is `blocked` with reason `expect` (below) |

**Rule:** setting a field on a tier that doesn't support it is a validation error
naming the field and the tier — never a silent no-op. This includes `options`: it
requires `use: provider`, and every key in it must be declared by `name`'s manifest
with a compatible type and value.

**`ladder` — escalating through configured tiers when blocked:** the tier
hierarchy is fixed, `local < proxy < provider`. A tier is "configured" purely by
whether its own fields are set — `proxy` for the `proxy` tier, `name` for the
`provider` tier — there's no separate per-tier enable flag; `local` is always
configured, since it takes no fields of its own. With `ladder: false` (the
default), `proxy`/`name`/`template`/`options` must exactly match `use` — the rule
this section documents throughout. With `ladder: true`, that rule relaxes one
direction only: each of those fields may belong to any tier at or above `use`,
never below. `ladder: true` with nothing above `use` configured to climb to is a
valid no-op — behaviorally identical to `ladder: false` — except at `use:
provider`, where it's rejected instead: there's no tier above provider, ever, so
the field can only be a mistake. When an attempt comes back `blocked`,
`rateLimit` or `timeout` and a configured tier exists above the current one, the
fetch moves up to that tier straight away — no further same-tier retries and no
backoff wait. On the last configured tier, those three kinds are retried up to
`limits.retries` like any other fault. Every other fault kind (`network`,
`http`, `auth`, …) never escalates: it's retried on the same tier up to
`limits.retries`, then returned as-is, from whichever tier hit it. An earlier
non-escalating failure doesn't block escalation: a `network` error followed by a
`blocked` attempt moves up on that second attempt. The envelope's `tier` field (§7)
reports which tier actually served each URL, whether or not `ladder` ever climbed.

**`ladder` as a list — choosing the steps:** the steps run in the order given, any
order, and replace `use`.

```yaml
fetch:
  ladder: [local, local+chrome, proxy+chrome, provider+decodo, provider+acme+render]
  proxy: http://user:pass@proxy.example:8080
  providers:
    decodo: {options: {geo: us}}
    acme: {options: {geo: de}}
```

| Step | Meaning |
|---|---|
| `local`, `proxy` | a plain HTTP request, directly or through `fetch.proxy` |
| `local+<browser>`, `proxy+<browser>` | the same, loaded in that installed browser |
| `provider+<name>` | that provider |
| `provider` | the provider in `fetch.name` |
| `provider+<name>+render`, `provider+render` | the same, with its `render` option set to `true`; the provider's default template must declare a `bool` option called `render` |

- **Moving on** works as with `ladder: true`: `blocked`, `rateLimit` and `timeout` go to
  the next step at once, the last step retries them, and any other fault never moves on.
- **Timeouts:** `timeout` applies to provider steps too, counted from when the request is
  sent. Rendering can take longer than the default 30 seconds. A request that timed out
  counts towards `maxProviderRequests`, and the provider may still charge for it.
  Outside a list, provider requests have no time limit.
- **Provider options:** `name` and `options` are for one provider; `providers` holds the
  options of several. The two can't be mixed. A step for a provider with no options of its
  own uses that provider's defaults.
- **Templates:** a provider step always uses the provider's default template, so
  `template` and `source.queries` can't be combined with a list.
- **Not combined with** `use` or `browser` either: the steps say both.
- **Unused fields are errors:** `proxy` without a `proxy` step, `profile` without a plain
  `local` or `proxy` step, `name` or an entry of `providers` that no step uses. So is a
  step that appears twice.
- **Checked before any request:** every provider is installed, has a credential and a
  default template that takes a URL and accepts its options, every browser is installed,
  and `proxy+<browser>` can use the proxy (Chromium can't log in to a SOCKS proxy).
- **Browsers** start when a page first reaches their step, one process per step. If one
  doesn't start then, the page fails as `network` and doesn't move on, so a broken
  browser never sends pages to a paid provider unnoticed.

On `local` and `proxy`, `blocked` covers `403`, `503`, and a `2xx` whose body is a
recognized anti-bot page (Amazon's CAPTCHA, a Cloudflare challenge, DataDome,
PerimeterX, Google Search's block page). Markers are vendor-specific, so an
unrecognized challenge page with real text on it still comes back as a successful fetch,
unless `expect` is set (below).

Also on `local` and `proxy`, two response-header signals:
- a `cf-mitigated: challenge` header (Cloudflare) makes any response `blocked`,
  whatever its status, including a `3xx` under `noRedirects`;
- a vendor cookie in `Set-Cookie` (`_abck` Akamai, `datadome` DataDome,
  `incap_ses…` Imperva, `_px…` PerimeterX; names match by prefix) makes the
  response `blocked` only together with a near-empty page (below) or a `4xx`/`5xx`
  status other than `404` and `410`. These vendors set the same cookies on
  normal pages, redirects and real not-found pages, so a cookie on its own, or
  on a `3xx`, never counts. A `401`/`407` stays `auth` and a `429` stays
  `rateLimit`: the cookie only turns an `http` failure into `blocked`.

On every tier, a `200` whose page is empty or near-empty is also `blocked`
(unless `expect` is set, which replaces this check):
- a body that is empty or only whitespace, whatever its content type;
- an HTML body with fewer than 50 visible characters. Visible means outside
  `script`, `style`, `noscript`, `template` and `title`, not counting whitespace
  or a byte order mark. A body is HTML when any of its `Content-Type` headers
  says `text/html` or `application/xhtml+xml` (a malformed parameter, such as
  `charset=` with no value, doesn't hide the type). With no `Content-Type`
  (always the case on `provider`, which never sees the target's headers), the
  body is sniffed: after skipping a byte order mark and any leading whitespace,
  it is HTML if it starts with a tag (`<` and a letter, e.g. `<meta`,
  `<noscript`, `<div`), a doctype or a comment. `<?xml …` is not HTML.

Other bodies (JSON, plain text, binary) are never counted, so a short API
response such as `{}` is still a success. Only `200` is checked: `204`, and a
3xx under `noRedirects`, are not. This also catches pages that render with
JavaScript, which serve an empty shell: with `ladder` they move up to a tier
that can render them; without it, they fail. The vendor markers and the
threshold, the challenge headers and the vendor cookies live in
`services/core/internal/fetch/tiers/block_signals.yaml`.

**`expect` — what a successful page must contain:** when set, a `2xx`
response other than `204` succeeds only if at least one element in its body
matches the selector, on every tier (on `provider`, the extracted
`response.body`, `PROVIDER_REFERENCE.md` §9). Otherwise the attempt is `blocked`
with reason `expect`: with `ladder` it moves up a tier, and on the last tier it's
retried up to `limits.retries` like any `blocked`, each retry costing a provider
request there (§5). It replaces the near-empty check above, and the vendor-cookie
rule that depends on it, so a short page that matches succeeds. Challenge
headers, block-page markers and status codes are still checked first, and win.

- The body is parsed as HTML whatever its type, so a JSON or plain-text body
  never matches, and `html`, `head` and `body` match every page, even an empty
  one, because the parser adds them.
- A comma means "any of" (`h1, .price`). The `@attr` suffix of css stage
  fields (§6) isn't accepted.
- In crawl mode every page, the seeds included, must match: a page that fails is
  a failed fetch, so its links aren't followed.
- Quote the selector in YAML: an unquoted `#main` is a comment, so the value is
  null.

Each failed attempt gets a **reason**, reported in an item's `attempts` and
`blockReason` (§7) and in a failed URL's stderr line. When several signals match,
the most specific wins, in this order:

| Reason | When |
|---|---|
| `challenge-header:<vendor>` | a challenge header, e.g. `challenge-header:cloudflare` |
| `block-page:<vendor>` | a vendor block-page marker in a `2xx` body |
| `vendor-cookie:<vendor>` | a vendor cookie together with a near-empty page or a `4xx`/`5xx` status other than `404`/`410` (`401`/`407` stay `auth`, `429` stays `rateLimit`) |
| `empty-page` | a near-empty `200` page with no vendor signal |
| `expect` | a `2xx` page with no element matching `expect`, and none of the signals above |
| `status-<code>` | any other non-2xx status, e.g. `status-403`, `status-429`, `status-404` |
| the fault kind | no response to classify: `timeout`, `network`, `provider`, `providerCap` (§5), … |

`timeout` covers both the `fetch.timeout` deadline and a connection that times
out at the socket level.

**`browser` — loading pages in a real browser:** the page is loaded in the named
browser, its JavaScript runs, and the rendered HTML goes on to the stages. `use`
still decides where the traffic comes from (this machine or `proxy`), and the
envelope's `tier` stays `local` or `proxy`.

- **Which browsers:** `chrome` ships with pobear and uses the Chrome or Chromium
  installed on this machine. More can be added as manifests in
  `$POBEAR_BROWSERS_DIR`, default `~/.pobear/browsers/` (`BROWSER_REFERENCE.md`).
- **Start-up:** the browser starts before the first page is fetched. If it isn't
  installed or doesn't start, the job fails without sending any request. (On a list of
  steps, only whether it's installed is checked then; see above.)
- Not combined with: `use: provider`, `ladder` (name the browser in a step instead), an explicit `profile` (the
  browser uses its own TLS and headers), or `noRedirects: true` (a browser always
  follows redirects).
- **When a page is ready:** once it has loaded and its network has been quiet for
  half a second. A script, API call or frame that hasn't been answered is waited for,
  up to 10 seconds; images and media aren't. A page that keeps sending short requests
  is read after 2.5 seconds. With little of `timeout` left, these waits are shorter.
  (Chromium-based browsers; an adapter decides this itself.)
- **Files:** a URL that returns a file instead of a web page (JSON, text, CSV, PDF, or
  anything sent as a download) gives the same result as without a browser: the file, not
  the browser's view of it. Binary files such as PDFs lose bytes in the output either
  way, because it is written as text. Nothing is saved to the downloads folder.
  (Chromium-based browsers; an adapter can only return HTML.)
- **Waiting:** a page that doesn't pass yet is checked again every second. A
  missing `expect` element is waited for until `timeout`; a near-empty page or a
  recognized challenge page for up to 15 seconds. An error status with no
  challenge isn't waited on. When the wait runs out, the reason is the last one
  seen (`expect`, `empty-page`, …). Each retry waits again, so a selector that
  never matches takes `timeout` × `limits.retries` per page.
- **`timeout`** covers one page, from opening it to reading its HTML. Starting the
  browser, and waiting for a free page when the browser limits how many it opens
  at once, don't count.
- **`headers`** go to the page's own host and its subdomains only, never to other
  domains the page loads from or redirects to. The page itself gets all of them. On
  its other requests, a header the page or the browser already set stays, except
  `User-Agent`, so scripts can still ask an API for JSON. `User-Agent` changes the header
  but not what the page's JavaScript sees, and sites can detect the mismatch. A
  `Cookie` header is added to the browser's cookies, next to the ones the site
  sets. Each cookie needs a name, and `__Host-` and `__Secure-` cookies need an
  `https://` page, or the page fails.
- **Cookies** are shared by all pages of one job, so a challenge passed on one
  page can carry over to the next. They're gone when the job ends.
- **Redirects in a crawl** are checked against the crawl's rules (§3.2) before they
  are followed, including redirects made by JavaScript. The one exception is a page
  whose own script reloads the same path with another query, as anti-bot checks do: it
  is requested, and then left out of the output if the rules refuse its final URL.

**`profile` — TLS fingerprint and default headers for one browser version:**
each profile pins one browser version and uses it for both the TLS ClientHello
(`github.com/refraction-networking/utls` presets `HelloChrome_133`,
`HelloFirefox_120`, `HelloSafari_16_0`, in
`services/core/internal/fetch/tiers/fingerprint.go`) and the request headers
sent with it (`tiers/headers.go`), so the two always describe the same
browser; a test fails if their versions drift apart. Moving to a newer
browser means changing both together. All three profiles claim macOS.

| | `chrome` | `firefox` | `safari` |
|---|---|---|---|
| Browser version | 133 | 120 | 16.0 |
| Default headers | `User-Agent`, `Accept`, `Accept-Language`, `sec-ch-ua`, `sec-ch-ua-mobile`, `sec-ch-ua-platform`, `Sec-Fetch-Site`/`-Mode`/`-User`/`-Dest`, `Upgrade-Insecure-Requests` | `User-Agent`, `Accept`, `Accept-Language`, `Sec-Fetch-Site`/`-Mode`/`-User`/`-Dest`, `Upgrade-Insecure-Requests` | `User-Agent`, `Accept`, `Accept-Language` |

The values are what that browser sends for a top-level navigation the user
typed in (`Sec-Fetch-Site: none`); `tiers/headers.go` has them verbatim. Safari
16.0 sends no `Sec-Fetch-*` (added in 16.4) and no `sec-ch-ua*` headers.

How they combine with `headers`: the profile's defaults are applied first, then
`headers`, and a `headers` entry replaces the default with the same name in
any letter case. A default can be replaced but not removed: an empty value is
sent as an empty header, except `User-Agent: ""`, which sends no `User-Agent`
at all.

On a redirect, the same headers go out again on the next request. Go's HTTP
client would also add a `Referer` naming the previous URL; pobear removes it,
since a browser following a redirect from a typed address sends none. A
`Referer` set in `headers` is kept on every hop.

Deliberately not set: `Accept-Encoding`, because Go's HTTP client sends
`Accept-Encoding: gzip` itself and decompresses the response only when the
request doesn't set one. Setting it in `headers` turns that off, and the body
comes back compressed. Also not set: `Priority` and `TE`, which browsers send
over HTTP/2; pobear speaks HTTP/1.1.

Where a profile still differs from the real browser: header names go out in
Go's canonical case (`Sec-Ch-Ua`) and sorted order; `Accept-Encoding` is just
`gzip`; pages reached by a crawl still send `Sec-Fetch-Site: none` and no
`Referer`.

The `provider` tier takes no `profile` and sends no default headers; its
`headers` go to the provider's API request (`PROVIDER_REFERENCE.md` §5a).

---

## 5. `limits`

| Field | Type | Default | Rule |
|---|---|---|---|
| `concurrency` | `int` | `8` | `> 0` |
| `rps` | `int` | `0` (scrape CLI) / `16` (crawl CLI); `0` in a bare spec | `0` = unlimited; negative rejected; caps total requests/sec across every host combined, not per host |
| `retries` | `int` | `3` | `>= 1` (the first attempt counts) |
| `backoff` | enum | `exponential` (CLI default) | only `exponential` is currently a valid value — anything else rejected, not silently substituted |
| `pluginConcurrency` | `int` | `0` | used only in `__rpc` mode, but validated in every mode |
| `pluginTimeout` | duration string | `30s` | used only in `__rpc` mode, but validated in every mode (must be > 0) |
| `maxProviderRequests` | `int` | `0` | `0` = no cap; negative rejected; caps the HTTP requests sent to the provider across the whole job, retries included |

`concurrency` genuinely bounds how many fetches run at once, for both a plain
URL list and a crawl's frontier. For a crawl specifically, `source.crawl.maxPages`
is an exact cap on the number of fetches dispatched, regardless of
`concurrency`: a page is admitted against the budget atomically, before its
fetch starts, so the total dispatched can never exceed `maxPages` — only the
tiny admission check is serialized, not the fetch itself, so this costs
nothing in concurrency.

`maxProviderRequests` bounds what a job can spend on a paid provider. Every
HTTP request to the provider counts, whether it's a page's first try or a
retry, whether `fetch.use` is `provider` or the provider is a rung of a
`ladder`. With several providers on the ladder, it's one cap for all of them together. Once the cap is reached, no further request goes to the provider: a
page that needs one (a retry that would go over the cap included) fails at
once, without retries and without waiting for a `rps` slot, with the fault kind `providerCap` (§4; stderr shows
`[providerCap]`), and the run exits `3` (`CLI_REFERENCE.md`, "Exit codes, at a
glance") even if other pages succeeded. Rungs before the provider keep running, but
a page that hits the cap doesn't move on to later steps. A request that fails before it's sent (an unknown manifest, a missing
credential) doesn't count. Set on a job that never reaches a provider, it has
no effect.

`__rpc` mode, and everything gated behind it (`pluginConcurrency`, `pluginTimeout`,
the `plugin` extraction method below), is deferred — not part of the v1 release. `pkg/plugin`
has been removed from the codebase; these fields stay documented as the intended
shape for when `__rpc`/SDK support lands.

---

## 6. `stages`

An ordered list of `{use: <name>, ...config}`. Applied in order; each stage reads
the fetched body and writes into the item's `data` map — no stage mutates the body,
so stages are safe to reason about independently of order. Two stages are never
allowed to write the same `data` key (see **Rules** below), so there is no
order-dependent overwrite to reason about either.

| `use` | Config | Writes |
|---|---|---|
| `raw` | — | `data.raw`: the untouched body |
| `markdown` | `includeTags`, `excludeTags` (optional, see below) | `data.markdown`: HTML converted to Markdown |
| `markdown-only-main` | `includeTags`, `excludeTags` (optional, see below) | `data["markdown-only-main"]`: Markdown of the page's main content only, without navigation, page header/footer or consent banners (see below) |
| `css` | `fields: {name: "selector"}` or `{name: "selector@attr"}` | `data[name]` per field — always a list of every matching element's value, in document order; `[]` if nothing matched |
| `plugin` | `id: "<registered id>"` | whatever the host callback returns |

**Rules:**
- `use` must be one of the five names above; anything else is rejected at load time.
- A `plugin` stage is rejected outside `__rpc` mode (there is no reverse channel to
  answer it in plain CLI mode) — a clear error, not a hang. `__rpc` mode is
  deferred (see §5), so in practice `plugin` is unreachable in v1.
- Two stages writing the same `data` key is rejected at load time, naming both
  stages involved by position — the same as any other invalid spec, never a
  silent overwrite and never something that reaches a running job. This is
  checkable statically for `raw`/`markdown`/`markdown-only-main`/`css` (their output keys are fully
  determined by their own config: a fixed name, or `fields`'s own keys), so it
  never depends on what the fetched body actually contains. A `plugin` stage's
  output key is decided by the host callback at runtime, so it's exempt from
  this check — moot in practice today since `plugin` is unreachable outside
  `__rpc` mode (deferred, see §5).

`markdown-only-main` converts the same HTML as `markdown`, after cutting it down
to the page's main content, to save tokens when the Markdown is fed to an LLM:

- **The main element:** the first `main` or `[role=main]`; otherwise the page's
  `article`, if it has exactly one (listing pages wrap every entry in its own
  `article`); otherwise `body`.
- **Removed inside it:** `script`, `style`, `noscript`, `template`, `iframe` and
  `svg`; navigation and page furniture (`nav`, `aside`, `header`, `footer`, ARIA
  landmarks such as `[role=navigation]`, and common menu, sidebar, breadcrumb,
  popup, ad, share and newsletter containers); and the banners of known
  cookie-consent managers (OneTrust, Cookiebot, Didomi, Quantcast, Usercentrics
  and others).
- **Kept:** a `header`, `footer` or `aside` (or an element with `role=banner`,
  `role=contentinfo` or `role=complementary`) inside `main` or `article`, which
  is usually the article's own title, byline, footnotes or pull quotes, and any
  element that is or contains
  `main`, `[role=main]` or `article`.
- **Fallback:** if nothing readable is left (no letter or digit in the main
  element's text or in the `alt` text of its images), the stage writes the same
  Markdown `markdown` would, without a warning.

`includeTags` and `excludeTags` are lists of CSS selectors that narrow what
either Markdown stage converts. A comma inside an entry is a CSS selector list
(`"#main, article"`), which matches the same elements as two separate entries.

- **`includeTags`:** only the matching elements are converted, in document order
  and joined by a blank line. A match inside another match is converted once,
  as part of the outer one. For `markdown-only-main` this replaces the choice of
  the main element: noise tags and consent banners are still removed from the
  whole page first, and page furniture is still removed inside each match.
  Each match counts as main content, so a `header`, `footer` or `aside` inside
  it is kept, as it would be inside `main`.
  If nothing matches, the stage writes an empty string; there is no fallback
  to the whole page.
- **`excludeTags`:** matching elements are removed last, with everything inside
  them, from whatever would otherwise be converted: the included elements, the
  main element, or the whole page when `markdown-only-main` falls back. An
  included or main element inside an excluded one is removed too, and so are
  elements `markdown-only-main` would otherwise keep, such as `main` or
  `article`. If nothing is left, the stage writes an empty string.
- An empty list means no filter.

With the same `includeTags`, the two stages convert the same elements; the
difference is the cleanup inside them. (Without `includeTags`,
`markdown-only-main` also picks the main element, while `markdown` converts the
whole page.) `markdown` converts exactly what was included, minus what was
excluded. `markdown-only-main` also removes noise tags (such as
`template` and `svg`, whose text `markdown` keeps), consent banners and page
furniture (navigation, share buttons, ads, …) inside each match. With precise
selectors the two outputs are often the same; on a cluttered page,
`markdown-only-main` saves listing every banner and share button in
`excludeTags`.

```yaml
stages:
  - use: markdown-only-main
    includeTags: [".post"]
    excludeTags: [".promo", "#related"]
```

A textual response body is decoded to UTF-8 using whatever charset the response
declares — the `Content-Type` header, a BOM, or a `<meta charset>` tag — so a
page served as, say, ISO-8859-1 reads correctly in `body` and in every extracted
value. An unrecognised charset label falls back to the HTML default of
windows-1252, matching browser behaviour. Bodies that aren't textual are left as
the bytes the server sent, since no charset applies and sniffing them would
change the content.

With `stages: []`, an item carries the untouched body in its top-level `body`
field. Once any stage runs, `body` is left out unless `sink.body: true` (§7).
`raw` doesn't fetch anything extra: it copies the same content into `data.raw`,
which is what makes it eligible for `--bare` and lets it sit alongside other
fields (`css`, `markdown`) in the same `data` map.

---

## 7. `sink`

| Field | Type | Default | Rule |
|---|---|---|---|
| `use` | enum: `stdout` \| `ndjson` \| `json` \| `yaml` \| `stream` | `stdout` | anything else rejected |
| `path` | string | — | **required** when `use` is `ndjson`/`json`/`yaml`; **rejected** when `use` is `stdout`/`stream` |
| `body` | bool | `false` | keep the raw response `body` on items of a job with stages (see below) |

An item names what was fetched with `url` (and `finalUrl`, where it ended up
after redirects) when the job's source is `urls` or `crawl`, or with `query` when
it's `queries` (§3.3). A query item has no `url`, and no `finalUrl` unless the
provider manifest's `response.finalUrl` path (`PROVIDER_REFERENCE.md` §9) found
one. A failed item's stderr line starts with that same subject; a query is
quoted (`"iphone 15" [blocked: empty-page]: …`), so a query with spaces or one
that looks like a URL can't be mistaken for one.

```json
{"query":"iphone 15","parentUrl":"","status":200,"depth":0,"data":{"markdown":"…"},"tier":"provider"}
```

An item's `body` field holds the raw response body. It's present only when the
job has no stages, or when `sink.body` is `true`. With stages, the extracted
values in `data` are the item's content, so `body` is left out unless
`sink.body: true` asks for it. With no stages, `body` is the only content and
is always present, so `sink.body` has no effect there.

Every fetched item also carries a top-level `tier` field (`local`, `proxy`, or
`provider`) — which tier actually served that URL, regardless of `sink.use`. It's
always present, even on a job that never sets `fetch.ladder`, in which case it's
just `fetch.use` echoed back on every item. When `fetch.ladder` is a list, the item
also carries `step`, the step that served it as written in the list, e.g. `proxy+chrome`
(a plain `provider` gets its name: `provider+decodo`).

When a URL needed more than one attempt (a retry on the same tier, or a step up
the ladder), its item also carries:
- `attempts`: every attempt in order, each `{"tier", "status", "reason", "ms"}`,
  plus `step` when `fetch.ladder` is a list.
  `status` is left out when no response arrived (timeout, network error), and
  `reason` (§4) is left out on the attempt that succeeded. `ms` is how long the
  tier call took, not counting `limits.rps` or backoff waits.
- `blockReason`: the reason of the most recent `blocked` or `rateLimit` attempt,
  left out when none was. A retry after a `500` or a timeout fills `attempts`
  but not `blockReason`.

An item that succeeded on its first attempt has neither field.

```json
{"url":"https://example.com/","finalUrl":"https://example.com/","parentUrl":"","status":200,"depth":0,
 "data":{"markdown":"# Example Domain"},"tier":"proxy","blockReason":"status-403",
 "attempts":[{"tier":"local","status":403,"reason":"status-403","ms":812},{"tier":"proxy","status":200,"ms":420}]}
```

- `stdout` streams NDJSON to stdout.
- `ndjson` streams NDJSON to `path` as items complete.
- `json` buffers every item and writes one JSON array to `path` on completion, so a
  reader never observes a half-written array.
- `yaml` buffers every item and writes one YAML sequence to `path` on completion —
  same buffer-until-complete shape as `json`, same field names, just YAML instead
  of JSON on disk.
- `stream` pushes items to the RPC streamer instead of a local file/stdout. Like the
  `plugin` extraction method (§6), it's only meaningful when there's a wire connection to push
  over: a `sink.use: stream` spec is rejected outside `__rpc` mode, a clear error
  rather than a hang.
- A closed sink never silently accepts more items: calling `Write` after `Close`
  returns a non-nil error, on all sink kinds.
- `Close` with zero items written still produces valid output: `json`/`yaml` write
  an empty array/sequence (`[]`, not `null`), and `ndjson` still creates `path` as
  an empty (0-byte) file — a downstream reader never sees a missing file just
  because nothing was fetched.

---

## 8. Validation — the full list

Every spec is checked before anything runs. All of the following are load-time
errors, naming the offending field, not runtime surprises three hundred pages into
a crawl:

- Unknown keys anywhere in the document (strict decoding).
- A multi-document YAML file.
- `version` missing or not `1`.
- `source`: none, or more than one, of `urls`/`queries`/`crawl` set; empty
  `urls`/`queries`/`seeds`; a non-absolute or non-`http(s)` URL anywhere in
  `urls`/`seeds`.
- `source.queries`: not a list; an entry that isn't a string (an unquoted number)
  or is blank; set without `fetch.use: provider`, which includes any list of steps in
  `fetch.ladder`.
- `source.crawl`: negative `depth`/`maxPages`; `maxDuration` not a valid duration
  or not > 0; `scope`/`robots` outside their enums; malformed `include`/`exclude`
  globs.
- `fetch`: a field set for a tier that doesn't support it (§4); `profile`/`use`
  outside their enums; `timeout` not a valid duration or not > 0.
- `fetch.browser`: not a string, or empty; set with `use: provider`, `ladder:
  true`, `profile` or `noRedirects: true`; no installed browser manifest has that
  name (checked once the manifests are loaded, before any request is sent).
- `fetch.ladder`: not a bool or a list; an empty list; a step that isn't valid or appears
  twice; a `proxy` step without `fetch.proxy`; a plain `provider` step without
  `fetch.name`; a list combined with `use`, `browser` or `template`, or with `noRedirects: true` when
  a step has a browser; a `proxy`, `profile` or `name` that no step uses.
- Checked once the manifests are loaded, before any request is sent: a step whose
  browser or provider has no manifest, or whose `+render` the provider's default template
  doesn't support, and a provider with no default template or one that takes a query.
- `fetch.providers`: set without a list in `fetch.ladder`, or together with `name` or
  `options`; an entry that no step uses, or with keys other than `options`.
- `fetch.headers`: not a mapping; a value that isn't a string (an unquoted
  number or boolean, or null); two names that differ only in letter case.
- `fetch.expect`: not a string (including an unquoted `#…`, which YAML reads as a
  comment); a string that doesn't parse as a CSS selector, the empty string
  included.
- `fetch.template`: set without `use: provider`; names a template `name`'s
  manifest doesn't declare; omitted when the manifest has 2+ templates and none
  is marked `default`.
- The provider template's `input` (`PROVIDER_REFERENCE.md` §8) doesn't match the
  source: `source.queries` needs a template with `input: query`, and
  `source.urls`/`source.crawl` one with `input: url`, including when the provider
  is only a `ladder` rung. Checked once the manifests are loaded, before any
  request is sent.
- `fetch.options`: set without `use: provider`; a key the selected template (or
  the manifest's top-level options, if it has no templates) doesn't declare; a
  value of the wrong type; an `enum` value outside `values`; a `string` value
  that doesn't match `pattern`; an `int` value outside `min`/`max`. The same goes for
  each provider's `options` in `fetch.providers`.
- `limits`: any field `<= 0` where the rule requires `> 0`; `backoff` not
  `exponential`; negative `rps` or `maxProviderRequests`; `pluginTimeout` not a
  valid duration or not > 0.
- `stages[].use` not one of the five known extraction-method names; a stage using
  `plugin` outside `__rpc` mode; a stage using `css` with no `fields`, or with a
  field whose selector (the part before any `@attr`) isn't valid CSS;
  `includeTags`/`excludeTags` on a stage other than `markdown` or
  `markdown-only-main`, not a list, or with an entry that isn't a string or
  isn't valid CSS.
- `sink.use` outside its enum; `path` missing when required, or present when
  forbidden; `sink.use: stream` outside `__rpc` mode; `sink.body` not a bool.

---

## 9. Duration and glob syntax

- **Durations** (`timeout`, `maxDuration`, `pluginTimeout`) use Go's
  `time.ParseDuration` syntax: an optional sign, then one or more decimal numbers
  each followed by a unit — `ms`, `s`, `m`, `h` — e.g. `"500ms"`, `"30s"`, `"10m"`,
  `"1h30m"`. Each must be > 0. An empty string means "no limit" wherever that's
  meaningful (`maxDuration`); it is never valid for `timeout`.
- **Globs** (`include`, `exclude`) match against the **full URL** — scheme, host,
  path, and query string together as one string — not just the path. `**` matches
  across `/` (e.g. `**/blog/**` matches any depth under `/blog/` on any host), and
  standard single-segment `*` (anything but `/`) and `?` (exactly one character)
  otherwise. Because `?` is also glob syntax, matching a literal `?` (a URL's query
  separator) requires escaping it as `\?` — e.g. `**\?*sessionid=*` excludes any URL
  with a `sessionid` query parameter, at any path.

---

## 10. Minimal valid spec

```yaml
version: 1
source: { urls: [https://example.com] }
fetch: { use: local }
```

Every other field takes its default. This is exactly what
`pobear scrape https://example.com --print-spec` produces before any optional flag
is added — `--print-spec-verbose` on the same command would spell out every one of
those defaults instead of omitting them.

---

## 11. Full annotated spec

```yaml
version: 1

source:
  crawl:
    seeds: [https://a.test]
    depth: 2
    maxPages: 100
    maxDuration: 30m
    scope: same-host
    include: ["**/blog/**"]
    exclude: ["**/tag/**"]
    sitemap: false
    robots: respect

fetch:
  use: provider
  name: decodo
  template: universal
  options: { render: true, geo: us }
  timeout: 30s
  noRedirects: false
  headers: { "X-Custom": "1" }
  expect: ".product-title"

limits:
  concurrency: 8
  rps: 2
  retries: 3
  backoff: exponential
  pluginConcurrency: 4
  pluginTimeout: 30s
  maxProviderRequests: 500

stages:
  - use: markdown
  - use: css
    fields: { title: "h1", price: ".price@text" }

sink:
  use: ndjson
  path: out.ndjson
```

---

## 12. How front ends produce this document

| Front end | Produces a spec by |
|---|---|
| CLI (`scrape`/`crawl`) | parsing flags into this document |
| `pobear run <job.yaml\|->` | parsing a file, or stdin when given `-` |
| Interactive mode (`pobear wizard`) | a reactive form over these same fields |

`--print-spec`, wherever it's available, prints exactly this document (defaults
omitted) instead of running it — the same document any of the above would otherwise
hand to the engine. `--print-spec-verbose` prints the identical document with every
default filled in; both are equally valid input to `pobear run`.
