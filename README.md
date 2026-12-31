# pobear · Open-source web scraping CLI with automatic fallback

*Sniff out your data with any tool you want.*

[![CI](https://github.com/Decodo/pobear/actions/workflows/ci.yml/badge.svg)](https://github.com/Decodo/pobear/actions/workflows/ci.yml)

[pobear](https://help.decodo.com/docs/pobear) is an open-source web scraping CLI for extracting structured data and crawling websites from the command line. Enable `--ladder` to automatically fall back from direct requests to your configured proxy or scraping API when requests are blocked or rate-limited.

It runs in your terminal as a single Go binary, with built-in extraction and reusable scraping jobs. Start without installing a language runtime such as Python or Node.js, and without creating an account, then keep the same extraction rules as you change fetching methods.

- **Collect the fields you need**. Extract text and attributes with CSS selectors, or convert HTML to Markdown.
- **Build repeatable workflows**. Save commands as JSON job specs, edit them, and run them from scripts or an AI agent.
- **Control your crawl**. Set depth, page limits, scope, and request rates, with sitemap discovery and `robots.txt` support.
- **Use additional fetching services when needed**. Keep direct requests for accessible pages and add a proxy or Decodo for more demanding targets.

Documentation: [CLI reference](docs/CLI_REFERENCE.md) · [Job spec reference](docs/JOB_SPEC_REFERENCE.md) · [Provider reference](docs/PROVIDER_REFERENCE.md) · [Browser reference](docs/BROWSER_REFERENCE.md)

## Quick start

Install on Linux or macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/Decodo/pobear/main/install.sh | sh
```

On Windows, download and extract the ZIP archive for your system from the [releases page](https://github.com/Decodo/pobear/releases). Choose `windows_amd64` for x64 or `windows_arm64` for ARM64, then run `pobear.exe`. The shell examples below use POSIX syntax.

Crawl a sample bookshop, extract titles and prices, and save the results:

```sh
pobear crawl https://books.toscrape.com/ --depth 1 --max-pages 10 \
  --css 'title=h3 a@title' --css 'price=.price_color' --out books.ndjson
```

Each fetched page becomes an NDJSON record in `books.ndjson`. The `data` field contains the extracted values. The page's raw HTML is left out once you extract something; add `--keep-body` to keep it in a `body` field. For example, an excerpt of `data` from a listing page:

```json
{
  "title": ["A Light in the Attic", "Tipping the Velvet"],
  "price": ["£51.77", "£53.74"]
}
```

Here, `h3 a@title` reads each book link's `title` attribute, while `.price_color` extracts the price text. Change the URL and selectors to collect the fields your workflow needs.

If you have `jq`, inspect the first record's extracted fields:

```sh
head -1 books.ndjson | jq '.data'
```

Without `--out`, results stream to stdout. Run summaries and failure details go to stderr, keeping them separate from the data you pipe or save.

Prefer an interactive interface? Run `pobear` with no arguments to open the terminal wizard, configure a scrape or crawl, inspect results, and save a job.

## What you can build

### Collect web content for research or an LLM

Crawl a documentation site and convert its pages to Markdown:

```sh
pobear crawl https://go.dev/doc/ --depth 1 --max-pages 20 \
  --extract markdown --out docs.ndjson
```

Each record includes the page URL and its Markdown in `data.markdown`. Use the output for search, summarization, or a knowledge base. Crawls stay on the same host by default; use the [crawl options](docs/CLI_REFERENCE.md#pobear-crawl-url) to control scope and filter links.

Use `--extract markdown-only-main` instead to drop navigation, headers, footers and cookie banners and keep only the page's main content. Narrow either one to parts of the page with `--include-tags` and `--exclude-tags`, which take CSS selectors.

For a single page without the result envelope:

```sh
pobear scrape https://go.dev/doc/ --extract markdown --bare
```

### Scrape a list of URLs

Create a text file with one URL per line, then use it as the input:

```sh
pobear scrape urls.txt --extract markdown --out pages.ndjson
```

This is useful when another step in your workflow already produces the URLs. Blank lines and lines beginning with `#` are ignored.

### Save a reusable scraping job

Print a job spec instead of executing the command:

```sh
pobear crawl https://books.toscrape.com/ --depth 1 --max-pages 10 \
  --css 'title=h3 a@title' --css 'price=.price_color' \
  --out books.ndjson --print-spec > books.json
```

Run the saved job whenever you need fresh data:

```sh
pobear run books.json
```

`--print-spec` produces JSON; `pobear run` accepts both JSON and YAML. Store jobs in version control, share them with a teammate, or execute them on a schedule. See the [job spec reference](docs/JOB_SPEC_REFERENCE.md) for the document structure and examples.

## Choose how to fetch data

| Method | When to use it | Setup |
| --- | --- | --- |
| Direct request | Pages accessible without an external fetching service | No account required |
| Your installed Chrome or Chromium | Pages that need JavaScript | Add `--render` |
| Your own proxy | Requests that need to go through a web scraping proxy | Add `--proxy '<proxy-url>'` |
| Decodo Web Data API | Pages requiring proxy rotation or bot protection handling, or JavaScript rendering without a local browser | Run `pobear auth decodo`, then add `--provider decodo` |

Use `--proxy` or `--provider` to select a fetching method directly. Add `--ladder` to start with direct fetching and fall back through the alternatives you configure.

To load pages in your own Chrome or Chromium, add `--render`. It works with direct requests and with `--proxy`:

```sh
pobear scrape https://quotes.toscrape.com/js/ --render --extract markdown
```

For content that appears late, name an element to wait for with `--expect '<selector>'`. Other browsers can be added with a YAML file; see the [browser reference](docs/BROWSER_REFERENCE.md).

For example, route a Markdown extraction through your proxy:

```sh
pobear scrape https://go.dev/doc/ --extract markdown \
  --proxy '<proxy-url>' --out page.ndjson
```

Replace `<proxy-url>` with your proxy's connection URL. Direct and proxy requests support Chrome, Firefox, and Safari browser profiles through `--profile`, which set a matching TLS fingerprint and default request headers; the default is Chrome. These profiles do not execute JavaScript; use `--render` for that.

Decodo is included in the binary. To add another scraping API, create a YAML configuration file using the [provider reference](docs/PROVIDER_REFERENCE.md).

### Extend your workflow with Decodo

Use Decodo's [Web Data API](https://decodo.com/web-data-api?utm_source=github&utm_medium=social&utm_campaign=pobear) to retrieve pages, then apply the same pobear extraction and output options.

1. Copy your Web Data API key from the [Decodo dashboard](https://dashboard.decodo.com/).
2. Run `pobear auth decodo`. At the `decodo token:` prompt, paste your API key and press Enter. pobear saves it for later runs.
3. Add `--provider decodo` to your scrape or crawl command.

For example, authenticate with Decodo, then use its Web Data API to extract book titles and prices and save the results to books.ndjson:

```sh
pobear auth decodo
pobear scrape https://books.toscrape.com/ \
  --css 'title=h3 a@title' --css 'price=.price_color' \
  --provider decodo --out books.ndjson
```

Enter your Decodo authentication token at the prompt. pobear saves it and uses the configured provider settings to authenticate subsequent requests.

The Decodo configuration defaults to the `universal` target, no JavaScript rendering, the Premium proxy pool (`proxy_pool=premium`), and US results on the targets that take a `geo` (`geo=us`; the ZIP code `10001` for Amazon targets and `United States` for Bing, the formats those targets accept). pobear prints a warning when it falls back to that country; `--geo <code>` picks another one. With `--provider decodo`, `--render` turns on Decodo's rendering (`headless=html`) instead of using your own browser. To inspect the available settings:

```sh
pobear scrape --provider decodo --help
```

Some Decodo targets take a search term or product ID instead of a URL. Pass those with `--query` (repeatable) or `--query-file`, and pick the target with `--template`:

```sh
pobear scrape --provider decodo --template google_search --query "web scraping api"
pobear scrape --provider decodo --template walmart_product --query 5253396052
```

For scripts and agents, use `pobear providers decodo --json` to read the supported templates, options, and defaults as structured data. Third-party service costs are separate from pobear. To limit them, add `--max-provider-requests <n>`: pobear stops sending requests to the provider after `n`, retries included, and exits with code `3` if a page needed more. See the [Web Data API documentation](https://help.decodo.com/docs/web-data-api-introduction) for service details.

### Fall back automatically when requests are blocked

After authenticating with Decodo, add `--ladder` to try direct fetching first and switch to Decodo as soon as a request is blocked, rate-limited, or times out:

```sh
pobear crawl https://books.toscrape.com/ --depth 1 --max-pages 10 \
  --css 'title=h3 a@title' --css 'price=.price_color' \
  --ladder --provider decodo --out books.ndjson
```

Add `--proxy '<proxy-url>'` as well to try your proxy between direct fetching and Decodo. Each result's `tier` field identifies the method that retrieved the page.

To choose the steps yourself, list them in order. This tries a direct request, then your own Chrome, and only then Decodo with JavaScript rendering:

```sh
pobear scrape https://quotes.toscrape.com/js/ --expect '.quote' \
  --ladder=local,local+chrome,provider+decodo+render --extract markdown
```

Each result's `step` field then shows the step that retrieved the page. See the [CLI reference](docs/CLI_REFERENCE.md) for all steps.

Fallback responds to blocked, rate-limited and timed-out fetches, known anti-bot vendors, and empty or near-empty pages (for example, a page that needs JavaScript to render). Plain `--ladder` doesn't use your own browser; add a browser step such as `local+chrome` for that. For other anti-bot vendors, add `--expect '<selector>'`: a page without that element counts as blocked, so the fallback moves past it too. See [troubleshooting](#troubleshooting).

## Automate web scraping with AI agents

### Install the pobear agent skill

The skill teaches a coding agent when to reach for pobear instead of `curl` or a paid scraping API, and gives it ready-made recipes: a page as Markdown, a scoped crawl, falling back to Decodo when blocked, and finding a page by name.

In Claude Code, install it as a plugin from this repository:

```sh
/plugin marketplace add Decodo/pobear
/plugin install pobear@pobear
```

From a shell or a script, run `claude plugin marketplace add Decodo/pobear` and then `claude plugin install pobear@pobear`. On Claude Code 2.1.275 or later, `/plugin install pobear --marketplace Decodo/pobear` does both in one step.

To install it by hand, copy the skill into your agent's skills directory. For Claude Code:

```sh
mkdir -p ~/.claude/skills/pobear
curl -fsSL https://raw.githubusercontent.com/Decodo/pobear/main/plugins/pobear/skills/pobear/SKILL.md \
  -o ~/.claude/skills/pobear/SKILL.md
```

Use `.claude/skills/pobear/` instead to add it to one project only. The skill is one `SKILL.md` file in the [Agent Skills](https://agentskills.io) format, so other agents that read skills can use the same file.

### Use pobear as an MCP server

Add pobear to Claude Code, or any other MCP client, and your agent gets `scrape` and `crawl` as tools:

```sh
claude mcp add pobear -- pobear mcp
```

Each tool returns pages as Markdown, with the HTTP status and the fetching method that served them. A blocked page comes back with the method that was tried and the reason it was blocked. See [`pobear mcp`](docs/CLI_REFERENCE.md#pobear-mcp) for every input and result field.

### Run pobear as a subprocess

For an agent or script without MCP support, run pobear as a subprocess. The binary exposes its commands, output contract, exit codes, and recipes for common tasks as machine-readable documentation:

```sh
pobear docs --json
```

Generate a job spec and pass it directly to the runner:

```sh
pobear scrape https://books.toscrape.com/ --css 'price=.price_color' \
  --print-spec | pobear run -
```

- **Discover provider settings**. Use `pobear providers decodo --json` to read the provider's supported options.
- **Process results**. Read NDJSON from stdout and run summaries, failure details and warnings (such as a provider option left unset) from stderr. A record has a `body` field (the raw page) only when nothing was extracted, or with `--keep-body`. When a page needed retries or a step up the ladder, its record also lists `attempts` and the `blockReason` it got past; a failed URL's stderr line shows the reason as `[blocked: status-403]`.
- **Handle failures**. Check the exit code before processing a run's results.
- **Catch missing data**. Add `--fail-on-empty` when an all-empty extraction should fail the job.

| Exit code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Missing or rejected provider credentials |
| `3` | Invalid command usage or job spec, or the provider request cap was reached |
| `4` | Partial failure, with some results produced |
| `5` | Fatal failure |

See [driving pobear from an agent](docs/CLI_REFERENCE.md#driving-pobear-from-an-agent) for the full contract and examples.

## Troubleshooting

A failed HTTP request is reported as a failure, and so is an empty or near-empty `200` page. A challenge page with real text can instead return HTTP `200` with HTML that contains none of the fields you requested. The fetch succeeds, but the extraction can still be empty:

```text
fetched 1, errors 0, skipped 0, empty 1
```

Check the retrieved content and your selectors before changing the fetching method. Empty extraction can indicate a changed page layout, content that requires rendering (try `--render`), or a challenge page.

To treat such pages as blocked, name an element every good page has with `--expect`. A page without it fails as `[blocked: expect]`, or, with `--ladder`, moves on to the next fetching method:

```sh
pobear scrape https://books.toscrape.com/ --css 'price=.price_color' \
  --expect '.price_color' --ladder --provider decodo --out books.ndjson
```

For pipelines, add `--fail-on-empty` to return exit code `5` when every fetched item has an empty extraction:

```sh
pobear scrape https://books.toscrape.com/ --css 'price=.price_color' \
  --fail-on-empty --out books.ndjson
```

## FAQ

### How do I scrape a website from the terminal?

Install the binary, then run `pobear scrape <url>` with the fields you want. For example, `pobear scrape https://books.toscrape.com/ --css 'price=.price_color'` prints one NDJSON record containing the extracted prices. See [Quick start](#quick-start) for a crawl example, or run `pobear` with no arguments to open the interactive terminal wizard.

### Do I need a Decodo account or proxy to use pobear?

No. Direct fetching works without an external account. You need proxy access or provider credentials only when you configure those fetching methods.

### Do I need Go installed to run pobear?

No. pobear ships as a precompiled Go binary for Linux, macOS, and Windows, so there is no Python, Node.js, or browser runtime to install. Only `--render` and `--browser` need a browser on your machine. Go is required only to build from source, as described under [Development](#development).

### How is pobear different from the Decodo CLI?

Both scrape from the command line, but they start from opposite defaults. [Decodo CLI](https://github.com/Decodo/cli) is a Node.js client for Decodo's scraping API: every request goes through Decodo, and the API's targets for search engines, eCommerce platforms, and social media are exposed as subcommands. pobear is a standalone Go binary that fetches directly by default and treats a proxy or Decodo as optional tiers you add with `--proxy`, `--provider`, or `--ladder`.

Use the Decodo CLI when you want the full API surface and its ready-made targets. Use pobear when you want one binary that runs without an account and escalates only when a page blocks you.

### Can pobear scrape JavaScript-rendered websites?

Yes. Add `--render` to load pages in the Chrome or Chromium installed on your machine; no account is needed. Without a local browser, use `--provider decodo --render` to render through Decodo. Rendering is off by default.

### What output formats does pobear support?

The default is one NDJSON object per fetched page, including page metadata, content, and extracted fields. Job specs can also save a JSON array or YAML sequence. Use `--bare` for a single extracted value, or `--out results/` to save each target separately with an `index.json` file.

### Does pobear switch fetching methods automatically?

Only when escalation is enabled. For CLI commands, add `--ladder` with your proxy or provider settings, or list your own steps with `--ladder=<steps>`. In the terminal wizard, configuring multiple fetching tiers enables escalation automatically.

### Can I use pobear with an AI agent?

Yes. Install the [pobear agent skill](#install-the-pobear-agent-skill) so the agent knows when to use pobear and how. An agent that supports MCP can add pobear as a server with `pobear mcp` and call its `scrape` and `crawl` tools. Other agents can invoke the CLI as a subprocess, discover its contract and recipes with `pobear docs --json`, and process structured output and exit codes. See [agent automation](#automate-web-scraping-with-ai-agents) for examples.

### Does pobear collect usage data?

Only if you say yes. pobear asks once, in a terminal, and the default is No. If you agree, it sends run results, counts, the features used and your operating system, with a random ID so installs can be counted. It never sends URLs, queries, headers, provider names, credentials, or error messages.

Run `pobear telemetry status`, `on`, or `off` to check or change it. For scripts, set `POBEAR_TELEMETRY=off` or `DO_NOT_TRACK=1`. See [Telemetry](docs/TELEMETRY.md) for the full list and how to print what would be sent.

## Documentation

- [CLI reference](docs/CLI_REFERENCE.md) – Commands, flags, and exit codes.
- [Job spec reference](docs/JOB_SPEC_REFERENCE.md) – Save, edit, and rerun scraping jobs.
- [Provider reference](docs/PROVIDER_REFERENCE.md) – Configure scraping API providers.
- [Browser reference](docs/BROWSER_REFERENCE.md) – Load pages in Chrome or add another browser.
- [Telemetry](docs/TELEMETRY.md) – What the opt-in usage stats contain and how to control them.
- [Project structure](docs/PROJECT_STRUCTURE.md) – Architecture and package layout.
- [Releasing](docs/RELEASING.md) – Release process and versioning.

## Installation options

<details>
<summary>Version pinning, install paths, and PATH handling</summary>

The installer downloads the latest release for your platform, verifies its checksum, checks that the binary runs, and installs it to `$HOME/.local/bin`.

If the directory isn't on your `PATH`, it tries to symlink the binary into a directory that is. Otherwise, it updates your shell's startup file and explains how to activate the change.

| Variable | Default | Effect |
| --- | --- | --- |
| `POBEAR_VERSION` | Latest release | Pin a release tag, such as `v0.1.0` |
| `POBEAR_INSTALL_DIR` | `$HOME/.local/bin` | Choose the install directory |
| `POBEAR_NO_MODIFY_PATH` | Unset | Set to `1` to print PATH instructions without creating symlinks or editing startup files |
| `POBEAR_FORCE` | Unset | Set to `1` to overwrite a different program already named `pobear` |

</details>

## Development

<details>
<summary>Build and check pobear from source</summary>

Requires Go, as specified in `go.mod`, and [golangci-lint](https://golangci-lint.run/) v2. `make ci` also requires ShellCheck. From the repository root:

```sh
make build   # Build ./bin/pobear
make test    # Run Go tests
make vet     # Run go vet
make lint    # Run golangci-lint
make fmt     # Format with gofmt and goimports
make ci      # Run Go and installer checks, tests, and build
```

</details>

pobear is maintained by [Decodo](https://decodo.com/). To report a problem or suggest a feature, [open an issue](https://github.com/Decodo/pobear/issues).

## Related repositories

- [`Decodo/cli`](https://github.com/Decodo/cli) — the `decodo` CLI for the Decodo Web Data API, with search engine, eCommerce, and social media targets as subcommands.
- [`Decodo/mcp-server`](https://github.com/Decodo/mcp-server) — hosted and self-hosted MCP server that gives IDE-based agents access to Decodo scraping.
- [`Decodo/agent-skills`](https://github.com/Decodo/agent-skills) — agent skills that teach AI coding agents when to reach for Decodo.

## License

pobear is licensed under the [MIT License](LICENSE).
