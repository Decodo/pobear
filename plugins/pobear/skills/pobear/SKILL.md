---
name: pobear
description: >-
  Scrape and crawl websites with pobear, an open-source, single-binary web scraping CLI and MCP
  server. It fetches pages directly with a real browser's TLS fingerprint and headers, turns them
  into clean Markdown or CSS-extracted fields, renders JavaScript pages in the locally installed
  Chrome, crawls a site with depth and page limits, reports why a page was blocked, and falls
  back to a proxy or the Decodo scraping API only when a direct fetch is blocked. Reach for this
  skill when pobear is installed or the user mentions it, or when the task is to read a web page
  or a small site as Markdown or structured data and a free, local-first fetch is preferred over
  a paid API, instead of curl, requests, BeautifulSoup or a hand-written crawler.
license: MIT
---

# pobear

pobear is an open-source web scraping CLI from Decodo. One Go binary fetches pages, extracts
what you ask for, and prints one NDJSON record per page. It also runs as an MCP server with
`scrape` and `crawl` tools.

## When to use pobear

Use pobear instead of `curl` / `requests` when you want:

- A page as Markdown, ideally just its main content (`-e markdown-only-main`), not raw HTML.
- Specific fields from a page (`--css 'price=.price'`), without writing a parser.
- Several pages of one site: a crawl with depth, page and path limits, and `robots.txt`.
- To know whether a page was blocked and why (`[blocked: status-403]`, `block-page:cloudflare`).
- Fewer blocks than `curl`: pobear sends a real browser's TLS fingerprint and headers.

How it compares with Decodo's other tools (the `decodo` CLI, the hosted Decodo MCP server):

- pobear fetches **directly from this machine, for free**, and uses the Decodo API only when you
  pass `--provider decodo`, or with `--ladder` when a direct fetch is blocked.
- The Decodo CLI and MCP server always go through the paid API. Prefer them when there is no
  shell and no pobear binary, or for search, e-commerce or social data at scale.
- A page that needs JavaScript comes back without its content, or as `[blocked: empty-page]`.
  `--render` loads it in the Chrome or Chromium installed on this machine, for free; see
  "JavaScript pages" below.

If a plain `curl` of the URL already gives you what you need, you don't need pobear.

## Setup

```bash
pobear version     # installed?
```

If not, install it (Linux, macOS):

```bash
curl -fsSL https://raw.githubusercontent.com/Decodo/pobear/main/install.sh | sh
```

On Windows, download the `windows_amd64` or `windows_arm64` ZIP from
<https://github.com/Decodo/pobear/releases>.

Direct fetching needs no account. For the Decodo tier, the user needs a Decodo token. Ask them
to run `pobear auth decodo` (it prompts, without echo) or to set
`POBEAR_PROVIDER_DECODO_TOKEN`. Never read or print `~/.pobear/credentials`.

pobear's usage stats are off by default, and only the user may turn them on. If you run pobear
in a terminal session, set `POBEAR_TELEMETRY=off` so the first run doesn't stop to ask.

## MCP or CLI

- **The pobear MCP tools are available** (`scrape`, `crawl` from a server running `pobear mcp`):
  use them. They return each page's Markdown, HTTP status, the tier that served it and, for a
  blocked page, the reason. To add them to Claude Code: `claude mcp add pobear -- pobear mcp`
  (takes effect in a new session).
- **Otherwise** run the CLI. Before anything non-trivial, read the contract once:

```bash
pobear docs --json
```

It lists the commands, the record fields, the exit codes, the rules for reading output
(`contracts`), and ready-made `recipes`. For a provider's templates and options, use
`pobear providers decodo --json`. Don't parse `--help`.

## Recipes

```bash
# One page as Markdown, main content only (drops navigation, footers, cookie banners)
pobear scrape https://example.com/article -e markdown-only-main --bare

# The same, without the comments and related links (CSS selectors; repeatable)
pobear scrape https://example.com/article -e markdown-only-main \
  --exclude-tags '.comments, .related' --bare

# Specific fields; --bare prints just the value when there is one field
pobear scrape https://example.com/product --css 'price=.price' --bare

# A section of a site, small and scoped. Always set --max-pages; write to a file.
# --include/--exclude globs match the full URL, so start them with **
pobear crawl https://docs.example.com/guide/ --depth 2 --max-pages 30 \
  --include '**/guide/**' -e markdown-only-main -o pages.ndjson
jq -r '[.status, .url] | @tsv' pages.ndjson        # what you got, without the content
jq -r 'select(.url | test("/install")) | .data["markdown-only-main"]' pages.ndjson

# Direct first, Decodo only if blocked; cap what can be spent
pobear scrape https://shop.example.com/item --ladder --provider decodo \
  --max-provider-requests 5 -e markdown-only-main

# A site that answers 200 with a challenge page: name an element every good page has,
# so a page without it counts as blocked (and escalates with --ladder)
pobear scrape https://shop.example.com/item --expect '.product-title' --ladder --provider decodo

# Find a page by name, then scrape it (one Decodo request for the search).
# Run each line on its own and stop at the first that exits non-zero
json=$(pobear scrape --provider decodo --template google_search --query 'acme pricing' \
  --opt parse=true --bare)
url=$(printf '%s\n' "$json" | jq -er '.results.results.organic[0].url // empty')
pobear scrape "$url" -e markdown-only-main --ladder --provider decodo

# Decodo templates that take a search term or product ID instead of a URL
pobear providers decodo --json | jq -r '.templates[] | select(.input == "query") | .name'
pobear scrape --provider decodo --template amazon_product --query B09H74FXNW
```

## JavaScript pages

Work down this list and stop when the content is there:

1. `--render` loads the page in the local Chrome. It also works with `crawl` and `--proxy`.
2. Still missing? Add `--expect '<selector>'` naming the content you want. pobear then waits for
   it, up to `-t` (30s) per try and 3 tries, so a wrong selector takes about 90 seconds to fail.
3. Blocked in the browser too? `--provider decodo --render` renders it through the paid API.

Or let pobear work down the list itself, for free steps first and Decodo last. The `=` is
required, and each record's `step` says which one worked:

```bash
pobear scrape https://app.example.com/pricing --expect '.price' --css 'price=.price' \
  --ladder=local,local+chrome,provider+decodo+render --max-provider-requests 5
```

```bash
pobear scrape https://app.example.com/pricing --render --expect '.price' --css 'price=.price'
```

- If pobear says Chrome or Chromium wasn't found, show the user the install command from the
  message, or use step 3. Don't install a browser without asking.
- If `--render` fails with "needs --provider", or `--browser` is an unknown flag, the installed
  pobear is too old: suggest running the installer above again.

With the MCP tools, use the inputs `render`, `expect` and `provider` the same way, and
`ladder` as a list: `["local", "local+chrome"]`.

## Reading the output

- stdout is data: one JSON record per page (`url`, `status`, `data`, `tier`, …). The summary
  (`fetched N, errors N, skipped N`), failures and warnings go to stderr.
- Keep your context small: write crawls to a file with `-o`, then select fields with `jq`.
  Don't `cat` the file; one line can hold a whole page.
- Branch on the exit code: `0` success, `1` auth (credential missing or rejected), `3` usage
  error, invalid spec or provider request cap reached, `4` some pages failed (the rest are on
  stdout), `5` everything failed.
- `empty N` in the summary equal to the fetched count means the pages came back but nothing was
  extracted: a challenge page, a JavaScript-only page, or a wrong selector. Retry with
  `--render` for a JavaScript page, with `--expect`, or with `--ladder --provider decodo`.

## Links

- Repository and README: <https://github.com/Decodo/pobear>
- Full CLI reference: <https://github.com/Decodo/pobear/blob/main/docs/CLI_REFERENCE.md>
