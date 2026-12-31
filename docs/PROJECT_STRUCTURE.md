## Project architecture
- Core - Go project with all scraping and crawling logic, this part is what is doing the heavy lifting, managing requests, throttling, concurrency, dedupe, understanding job specs and executing them - in simple terms “business logic” is here
- CLI - terminal tool interface to use Core, this part prints pretty “UI” in the terminal - “frontend” for the tool.
- RPC layer - Since we want to use this same logic for any SDK we might create, we’d want a way to communicate between specific programming language and core, this part should not be seen by the user. It’ll work as a separate CLI that will accept a slightly modified job spec, stream the progress and then output final response.
- SDKs - Bindings, any number of SDKs with desired languages, a small interface to interact with RPC layer.

### Project structure
```
/cmd
  /pobear
    main.go                       // builds the single `pobear` binary: wires cli, rpc and core services together (incl. the hidden `__rpc` subcommand)

/pkg
  /jobspec                        // job spec document (JOB_SPEC_REFERENCE.md): types + validation, shared by every front end and by Core
    types.go                       // the Spec type tree (§1–§7)
    parse.go                       // Parse(data, mode): strict decode + §8 validation, resolving every optional field to its default; ValidationError names the offending field
    step.go                        // one ladder step (`local`, `proxy+chrome`, `provider+decodo+render`): parsing and printing
    ladder.go                      // fetch.ladder as a switch or a list of steps, fetch.providers and their rules; Fetch.Steps() resolves any fetch config into the steps to try, Fetch.ForStep() gives one step's settings
    /testdata/validation           // one fixture per JOB_SPEC_REFERENCE.md §8 rule (input + expected outcome), walked by a single generic test
  /provider                       // provider manifest document (PROVIDER_REFERENCE.md): types + validation, shared by providerator (CLI) and the `provider` fetch tier (Core)
    template.go                    // renders a template's request.body/request.query Go-templates against .URL/.Options.<name>, and resolves which of a manifest's declared templates applies (fetch.template) — its own file since template resolution is complex enough to reason about separately from the rest of the manifest shape
  /browser                        // browser manifest document (BROWSER_REFERENCE.md): types + validation, and loading the embedded manifests merged with the user's own
  /credentials                    // shared provider-credential store (POBEAR_PROVIDER_<NAME>_<CREDENTIAL> / ~/.pobear/credentials) — written by cli/internal/providerator's provider-auth.go, read by core's provider fetch tier at request time
  /fault                          // the fault-kind taxonomy (auth/network/timeout/http/blocked/rateLimit/provider + job-level spec/parse/plugin/providerCap) — what a manifest's errors[] classifies a response into, and what pkg/exitcode's classification keys off of. With fetch.ladder it decides escalation: blocked/rateLimit/timeout move on to the next step at once (no retry on the same one) unless it is the last; every other kind except providerCap, and every kind on the last step, is retried on the same step up to limits.retries
  /exitcode                       // maps a finished job's outcome (via pkg/fault) to the CLI's process exit code (0/1/3/4/5; 2 is reserved for a Go panic); any providerCap failure makes the whole run exit 3
  /jobresult                      // what a finished job reports back to a front end: its items, counts and Usage (requests per step and result, features used), which telemetry sends
  /plugin                         // DEFERRED, not in v1 — removed from the codebase along with __rpc/SDK support (JOB_SPEC_REFERENCE.md §5). Was: the `plugin` extraction method's channel, kept global since it's meant for whatever plugins we allow creating, not specific to one extractor implementation. Reintroduce alongside services/rpc when that lands: a pluginer.go (entry point core/internal/stage/extractors/plugin.go calls, resolving a registered id and dispatching the callback, enforcing limits.pluginConcurrency/limits.pluginTimeout), a registry.go (tracks which plugin ids are currently registered by the connected RPC host), and a caller.go (the interface pluginer dispatches through, implemented by services/rpc/internal/streamer and injected, since pkg can't import services/rpc/internal directly).

/services
  /core                          // "Core" container in the diagram — the one engine that executes a spec, regardless of which front end produced it
    service.go
    build.go                     // New(paths, stdout): the one public constructor that wires up this service's whole internal/ dependency graph — public because cmd/pobear can't import services/core/internal/... directly (Go's internal-import rule); rebuilds the Fetcher/Stager/Sinker/Scrape/Crawl/Executor graph fresh per job, parameterized by that job's own resolved spec
    browser.go                   // finds the manifests of the browsers a job names and picks their drivers: fetch.browser is started before the first fetch, browsers in ladder steps are only checked for and started on first use
    usage.go                     // counts a job's requests and features into jobresult.Usage, so every front end reports the same numbers
    /internal
      /job
        parser.go                 // job-parser: load-time validation of a spec (§8) before anything runs
        executor.go                // job-executor: run loop — for a plain URL or query list, submits each item to a pool.Pool sized by limits.concurrency and collects results under a mutex; a crawl source delegates wholesale to the crawl worker instead
        /pool
          pool.go                   // pool.Pool: runs units of work with bounded concurrency, where a unit may itself Submit more work while running (the recursive-WaitGroup pattern) — what crawl.Crawl's frontier needs (dynamic, growing work) and job.Executor's fixed URL list uses as the degenerate case (nothing ever self-submits)
        /workers                   // the different things job-executor can dispatch a unit of work to
          scrape.go                 // scrape (Core worker): base per-URL pipeline — fetch -> stage -> sink one item
          links.go                  // the real workers.LinkExtractor: walks a fetched HTML body's <a href> elements via goquery (already a dependency), resolving each relative href against the page's own FinalURL; non-http(s)/malformed hrefs are silently dropped, never counted anywhere
          /crawl
            crawl.go                 // crawl (Core worker): scrape + frontier logic (depth/maxPages/maxDuration/scope/include/exclude/sitemap/robots), dispatched through the same job/pool.Pool as job.Executor's URL list -- each unit submits one more unit per surviving discovered link. limits.maxPages is an approximate cap under concurrency (can briefly overshoot by up to limits.concurrency-1, since several units can pass the budget check before any of them updates the shared count) -- an exact cap would mean serializing that check, defeating the concurrency
            dedupe.go                // claims each seed/sitemap-URL/discovered-link the moment it's found (before it's added to the frontier), so the same URL (fragment dropped, query params canonicalized) is never fetched or queued twice this crawl — always on, not a job spec field (JOB_SPEC_REFERENCE.md §3.2)
            robots.go                // the real crawl.RobotsChecker: fetches + caches <origin>/robots.txt (once per origin per crawl run) via a plain direct HTTP client — robots.txt/sitemap.xml are meant to be openly fetchable by any crawler, so neither routes through the job's configured fetch tier/proxy/provider. Parsing/matching via github.com/temoto/robotstxt, always against the wildcard `User-agent: *` group. A 4xx robots.txt response means no restrictions (matches Google's documented convention); any other failure (network error, other status, unparsable body) fails closed — every URL under that origin is treated as disallowed for the rest of the crawl
            sitemap.go               // the real crawl.SitemapFetcher: fetches <origin>/sitemap.xml the same way (plain direct client), parses via stdlib encoding/xml, follows one level of <sitemapindex> recursion into child sitemaps; no gzip support
      /fetch
        fetch.go                   // fetcher: walks the job's steps (jobspec Fetch.Steps(): one for a plain job, the configured tiers for fetch.ladder: true, or the listed steps) and dispatches each to its tier; waits on the shared Throttler (limits.rps) before every attempt, including retries, unless the tier throttles itself (ThrottlesItself: the provider tier, when it has the Throttle); on blocked/rateLimit/timeout with a step left, moves on at once, otherwise retries the same step up to limits.retries, per backoff.go's backoff timing. Records every tier call, retries included, as a tiers.Attempt (tier, step for a listed ladder, status, reason, duration; the duration leaves out any rate wait the tier records through tiers.WithWaitRecorder) on the returned Result, which is non-nil whenever a tier was called, even on failure. Its own semaphore (limits.concurrency) still exists but is now redundant with job/pool.Pool's -- kept since a single Fetcher could in principle be shared by more callers than just the one pool
        throttle.go                 // enforces limits.rps; one Throttle instance is shared by the whole job's Fetcher and the provider tier, so a crawl's frontier workers and a plain URL list's pool both pace through the same rate limit
        backoff.go                  // backoff timing only: the exponential delay before same-tier retry attempt N. Never waited on before escalating to another tier.
        /tiers                      // the different tiers fetcher can dispatch to
          local.go                   // fetch tier: direct HTTP fetch with a browser profile (chrome/firefox/safari): TLS fingerprint plus default headers
          headers.go                 // each profile's default request headers, applied before fetch.headers; their browser versions must match fingerprint.go's pinned utls presets (enforced by a test)
          signals.go                 // loads block_signals.yaml (embedded): the response signals that classify a fetch as blocked: vendor block-page markers, challenge headers and vendor cookies (local/proxy) and the near-empty 200 page threshold (every tier, unless fetch.expect is set); classification also returns a reason (e.g. status-403, empty-page) stored on Result.Reason (JOB_SPEC_REFERENCE.md §4); the file is checked at startup and a broken one panics
          expect.go                  // fetch.expect: on a 2xx (not 204) the body must match the selector, or the attempt is blocked with reason expect; called by local/proxy (classifyResponse) and provider in place of the near-empty check
          proxy.go                   // proxy tier: fetch routed through a user-supplied proxy URL
          browser.go                 // loads pages through a Driver for local/proxy when fetch.browser is set: opens a page, rechecks one that isn't ready, limits how many are open
          browser_cdp.go             // Driver for Chromium-based browsers (browser_cdp_requests.go: headers, cookies, redirect checks, proxy login; browser_cdp_file.go: URLs that return a file; browser_page.js: reads the page, shadow DOM included)
          browser_cdp_find.go        // finds the installed Chrome or Chromium without starting it; its list of locations mirrors chromedp's
          browser_exec.go            // Driver for browsers with an adapter: the JSON-lines protocol of BROWSER_REFERENCE.md §4 (_unix/_windows: stopping the whole process tree)
          budget.go                  // RequestBudget: the job's limits.maxProviderRequests cap, one atomic counter shared by every worker (nil = no cap); created per job in services/core/build.go
          wait.go                    // WithWaitRecorder/RecordWait: a per-call context value through which a self-throttling tier reports its rate wait, subtracted from the attempt duration by fetch.go
          provider.go                // provider tier: fetch via a named manifest — auth (via pkg/credentials), request templating (via pkg/provider; the item goes in as .URL or .Query, by the template's input), response JSONPath extraction, error-kind mapping (via pkg/fault); takes one request from its RequestBudget right before each HTTP call and fails with providerCap, sending nothing, once it's spent; only then waits on the job's Throttle, so a capped page never waits for a rate slot, and records that wait (tiers.RecordWait) so the attempt's ms stays the request's own time
      /stage
        stager.go                  // stager: runs the `stages` pipeline over a fetched item, in declared order, dispatching each configured stage to the Extractor its `use` selects and merging their results into one `data` map — never has to arbitrate a key collision between two stages, since `pkg/jobspec` rejects any spec where that's possible before this ever runs
        /extractors                 // the different extraction methods a stage's `use` can select — this is the "Extractor" interface stager dispatches to (raw/markdown/css/plugin are extraction methods, not stages themselves; a "stage" is the configured {use, ...config} pipeline slot they get plugged into)
          raw.go                      // `raw` extractor -> data.raw: the untouched body
          markdown.go                 // `markdown` extractor -> data.markdown
          css.go                      // `css` extractor -> data[name] per selector(@attr)
          plugin.go                   // `plugin` extractor: thin adapter into pkg/plugin's pluginer; only legal under __rpc (JOB_SPEC_REFERENCE §6)
      /sink
        sinker.go                  // sinker: reads sink.use and dispatches a finished item to whichever sink implementation is selected
        /sinks                      // the different sink implementations sinker can dispatch to — this is the "sink" interface from the diagram
          stdout.go                   // stdout sink (default): streams NDJSON to stdout
          ndjson.go                   // ndjson sink: streams NDJSON to sink.path as items complete
          json.go                     // json sink: buffers every item, writes one JSON array to sink.path on completion
          stream.go                   // stream sink: used when a job is running over RPC — pushes items to the RPC streamer instead of a local file/stdout

  /cli                           // "CLI" container in the diagram
    service.go                    // Commander: parses argv, routes to a subcommand; maps a finished job's outcome to a process exit code via pkg/exitcode
    build.go                     // New(paths, coreService, version, prompt): the one public constructor that wires up this service's whole internal/ dependency graph, same internal-import-rule reason as services/core/build.go
    /internal
      /command
        version.go                  // `pobear version` — no deps, just prints the binary version
        scrape.go                  // `pobear scrape <url|file>` / `--query` — flags -> jobgen
        crawl.go                   // `pobear crawl <url>` — everything scrape has, plus crawl-only flags -> jobgen
        run.go                     // `pobear run <job.yaml|->` — parses an already-complete spec directly, skips jobgen; loads manifests only to warn about unset provider options
        providers.go                // `pobear providers [name]` — reads providerator
        auth.go                     // `pobear auth <provider>` — calls providerator's provider-auth.go
        telemetry.go                // `pobear telemetry <status|on|off>`, plus the `ask` install.sh runs
        flags.go                   // cliError + cobra plumbing (runCobraCommand, requireExactlyOne), commonFlags struct + registerCommonFlags — shared by every subcommand above
        provider_help.go            // --provider <name> --help's live manifest listing, --opt/--template resolution against providerator, and the unset-option warnings
        spec.go                     // flags -> jobgen.Input -> job spec, print-spec/print-spec-verbose, and the run/execAndSummarize glue every subcommand calls into
        jobinput.go                 // JobParams (the scrape/crawl settings, free of cobra) and buildJobInput: params -> jobgen.Input — shared by the scrape/crawl subcommands and by mcpserver
        ladder.go                   // the --ladder flag (a switch or steps) and its settings: which provider each --opt is for
        jobs.go                     // Jobs: the exported API mcpserver calls — ScrapeSpec/CrawlSpec build a validated spec from JobParams, Collect runs it in-process through the JobRunner with the sink forced to a temp NDJSON file and reads the records back
        out.go                     // --out (file vs. directory mode) and --bare (envelope vs. bare-value output) — see CLI_REFERENCE.md
        // note: these are CLI *subcommands* (flag parsing only) — distinct from services/core/internal/job/workers' scrape.go/crawl.go, which are the actual fetch/stage/sink workers. Same names, different layer.
        // each subcommand builds its own standalone *cobra.Command (not a shared command tree) purely for its flag parsing, Args validation, and auto-generated --help; service.go's own top-level dispatch (bare invocation, unknown-command, --help listing) is unchanged and doesn't go through cobra at all. A missing required positional argument prints that command's full help (flags.go's requireExactlyOne), and `--provider <name> --help` appends that provider's live-loaded option schema (provider_help.go's wireProviderHelp) — see CLI_REFERENCE.md.
      /jobgen
        jobgen.go                  // job-generator (CLI-side): flags (or wizard form state) -> a validated job spec; what --print-spec prints
      /providerator
        providerator.go            // providerator: loads/validates installed manifests, answers "what fields does provider X accept" for providers/auth/wizard/--opt validation
        provider-auth.go            // validates the provider name via providerator, then reads/writes its credential through pkg/credentials — what `pobear auth <provider>` and the wizard's inline "no credential" prompt call into
      /telemetry                   // opt-in usage stats (TELEMETRY.md)
        consent.go                 // the saved answer and install ID in ~/.pobear/telemetry.json, and the environment variables that win over it
        ask.go                     // the question and the text saying what is sent
        run.go                     // Recorder: turns one finished run into one event; used by service.go (commands), mcpserver (tool calls) and wizard (runs)
        send.go                    // sends the event through posthog-go, or prints it in debug mode
      /wizard
        tui.go                     // terminal-ui: `pobear wizard` (or bare `pobear`) full-screen reactive form; calls providerator for live field swapping, hands result to jobgen
      /mcpserver                   // `pobear mcp` — an MCP server on stdin/stdout (modelcontextprotocol/go-sdk); its own package rather than part of /command since it isn't a cobra subcommand, and named so it doesn't clash with the SDK's `mcp` package
        command.go                 // the `pobear mcp` entry point: rejects arguments, runs the server over stdin/stdout until the client closes stdin
        server.go                  // NewServer: registers the scrape and crawl tools
        fetch.go                   // FetchInput (the fetch inputs both tools share) -> command.JobParams, and Page (one page of a tool result) built from a Record or a failed jobresult.Item, with the maxChars cut
        scrape.go                  // the `scrape` tool: one URL -> command.Jobs ScrapeSpec + Collect -> one Page
        crawl.go                   // the `crawl` tool: one start URL -> CrawlSpec + Collect -> CrawledPages (a Page plus its always-present depth), sorted, plus counts
        // note: these are MCP *tools* — distinct from /command's scrape.go/crawl.go (CLI subcommands) and core's workers of the same names. Same names, different layer. The core service mcpserver runs on writes to io.Discard, and Collect forces a file sink, so nothing but the protocol ever reaches stdout.

  /rpc                           // "RPC" container in the diagram — now drawn nested inside a larger "SDK" frame together with SDK bindings, with an explicit SDK bindings -> RPC arrow; still lives in the `pobear` binary (services/rpc), not in /sdk's per-language packages, since it's the hidden `pobear __rpc` subcommand SDKs spawn; a distinct adapter pair from the CLI's, not a re-use of it
    service.go                    // communicator: speaks the __rpc wire protocol (JSON over stdin/stdout) to whatever spawned this subprocess; implements pkg/plugin's caller interface
    /internal
      /jobgen
        jobgen.go                  // job-generator (RPC-side): wire-protocol params -> a validated job spec — separate implementation from cli/internal/jobgen, same concept
      /streamer
        streamer.go                // streamer: the reverse direction — streams results back over the wire, and carries `plugin`-stage callbacks (only usable in __rpc mode, per JOB_SPEC_REFERENCE §6)

/browsers                        // browser manifests (YAML) embedded into the binary via go:embed; extra manifests are loaded from $POBEAR_BROWSERS_DIR, default ~/.pobear/browsers — see BROWSER_REFERENCE.md

/providers                       // provider manifests (YAML) embedded into the binary via go:embed; extra manifests are loaded from $POBEAR_PROVIDERS_DIR, default ~/.pobear/providers — see PROVIDER_REFERENCE.md §13
  internal/decodogen/              // generates decodo.yaml from Decodo's published target schema (the IR sdk-go is generated from): `go generate ./providers` — see PROVIDER_REFERENCE.md §13

/.claude-plugin
  marketplace.json                // makes this repository a Claude Code plugin marketplace (`pobear`) with one plugin, `pobear` (`source: "./plugins/pobear"`); install with `/plugin install pobear@pobear`

/plugins
  /pobear                          // the Claude Code plugin. Its own folder rather than the repository root because the claude.ai directory reads and scans only the plugin folder, and holds every version of a plugin with more than 512 files for a person to review
    README.md                      // the plugin's README: the directory shows it as the listing description, so it states everything the skill runs, sends and fetches
    /.claude-plugin
      plugin.json                  // the plugin's manifest. No `version` field: Claude Code uses the commit SHA, which suits releases that commit nothing back (RELEASING.md)
    /skills/pobear
      SKILL.md                     // the pobear agent skill: when an agent should use pobear, setup, and recipes. Points to `pobear docs --json` for the contract instead of repeating it, so only the recipes can go stale: change them with the flags and templates they use

/sdk                              // "SDK bindings" in the diagram — per-language client libraries, calling into services/rpc's communicator
  /python                          // e.g. spawns `pobear __rpc` and talks to it over the wire protocol
  /js                               // same pattern as /python, different language — see "Open items" below
```

### Open items

Things the diagram implies but the reference specs don't pin down yet:

- The exact message shape of the `__rpc` wire protocol (what `services/rpc`'s
  communicator/jobgen/streamer actually send and receive) isn't specified in any
  reference doc yet.
- Whether `/sdk` ships more than one language at launch, or starts as a single
  reference implementation the manifest format is designed to allow others to copy.
- `cli/internal/wizard`'s full-screen terminal UI (`CLI_REFERENCE.md`'s
  wizard section) is built on `charmbracelet/bubbletea`, for the same reason
  `cli/internal/command` itself moved onto `spf13/cobra` for flag
  parsing/help/usage — a full-screen reactive TUI is exactly the kind of
  undifferentiated complexity a dedicated library exists to solve, more so
  than a flag parser.
