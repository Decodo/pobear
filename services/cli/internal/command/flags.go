package command

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Decodo/pobear/pkg/exitcode"
)

type cliError struct {
	code    int
	message string
}

func newCLIError(code int, format string, args ...any) *cliError {
	return &cliError{code: code, message: fmt.Sprintf(format, args...)}
}

func (e *cliError) Error() string { return e.message }

func ExitCode(err error) int {
	if err == nil {
		return exitcode.Success
	}
	if cerr, ok := errors.AsType[*cliError](err); ok {
		return cerr.code
	}
	return exitcode.Fatal
}

func (e *cliError) print(stderr io.Writer) {
	fmt.Fprintf(stderr, "pobear: %s\n", e.message)
}

var errArgsHandled = errors.New("command: argument error already reported")

func requireExactlyOne(usageNoun string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			return nil
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "pobear: %s\n\n%s", usageNoun, cmd.UsageString())
		return errArgsHandled
	}
}

func runCobraCommand(cmd *cobra.Command, args []string, stdin io.Reader, stdout, stderr io.Writer, code *int) int {
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetUsageTemplate(strings.Replace(cmd.UsageTemplate(), "{{.UseLine}}", "pobear {{.UseLine}}", 1))
	cmd.SetArgs(args)
	cmd.SetIn(stdin)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)

	if err := cmd.Execute(); err != nil {
		if errors.Is(err, errArgsHandled) {
			return exitcode.UsageError
		}
		if cerr, ok := errors.AsType[*cliError](err); ok {
			cerr.print(stderr)
			return cerr.code
		}
		fmt.Fprintf(stderr, "pobear: %v\n", err)
		return exitcode.UsageError
	}
	return *code
}

const renderBrowser = "chrome"

type commonFlags struct {
	proxy               string
	provider            string
	template            string
	browser             string
	profile             string
	render              bool
	geo                 string
	opts                []string
	timeout             string
	extract             string
	css                 []string
	includeTags         []string
	excludeTags         []string
	headers             []string
	out                 string
	bare                bool
	keepBody            bool
	ladder              ladderFlag
	expect              string
	printSpec           bool
	printSpecVerbose    bool
	failOnEmpty         bool
	concurrency         int
	retries             int
	rps                 int
	maxProviderRequests int
	wasSet              func(name string) bool
}

func registerCommonFlags(cmd *cobra.Command, f *commonFlags, defaults JobParams) {
	flags := cmd.Flags()
	f.wasSet = flags.Changed
	flags.StringVar(&f.proxy, "proxy", "", "fetch through this proxy URL (tier 2)")
	flags.StringVar(&f.provider, "provider", "", "fetch through this provider's manifest (tier 3)")
	flags.StringVar(&f.template, "template", "", "the provider template to use (default: the provider's own default template, if any)")
	flags.StringVar(&f.browser, "browser", "", "load pages in this installed browser, which runs their JavaScript, e.g. chrome (local or --proxy only)")
	flags.StringVar(&f.profile, "profile", defaults.Profile, "local/proxy browser profile (TLS fingerprint + default headers): chrome, firefox, or safari")
	flags.BoolVar(&f.render, "render", false, "run the page's JavaScript: shorthand for --browser chrome, or for --opt render=true with --provider")
	flags.StringVar(&f.geo, "geo", "", "sugar for --opt geo=<code>")
	flags.StringArrayVar(&f.opts, "opt", nil, "set a provider option as name=value (repeatable); with several providers in --ladder, provider.name=value")
	flags.StringVarP(&f.timeout, "timeout", "t", defaults.Timeout, "per-request timeout")
	flags.StringVarP(&f.extract, "extract", "e", "", "add an extraction stage: raw, markdown or markdown-only-main")
	flags.StringArrayVar(&f.css, "css", nil, "add a css extraction field as name=selector[@attr] (repeatable)")
	flags.StringArrayVar(&f.includeTags, "include-tags", nil, "with --extract markdown or markdown-only-main, convert only elements matching this CSS selector (repeatable)")
	flags.StringArrayVar(&f.excludeTags, "exclude-tags", nil, "with --extract markdown or markdown-only-main, leave out elements matching this CSS selector (repeatable)")
	flags.StringArrayVarP(&f.headers, "header", "H", nil, "add a request header as \"name: value\" (repeatable)")
	flags.StringVarP(&f.out, "out", "o", "", "write NDJSON to this file instead of stdout, or one file per target plus an index.json if this names a directory")
	flags.BoolVarP(&f.bare, "bare", "b", false, "print just the extracted value, no envelope -- requires at most one field from --extract/--css (falls back to the raw fetched body if neither is set)")
	flags.BoolVar(&f.bare, "bear", false, "alias for --bare (it wouldn't be pobear without one)")
	_ = flags.MarkHidden("bear")
	flags.BoolVar(&f.keepBody, "keep-body", false, "keep the raw response body in output records when --extract/--css is set (it's always kept without them)")
	flags.Var(&f.ladder, "ladder", "on a block, rate limit or timeout, move on to the next configured tier (local, then proxy, then provider), or through your own steps, e.g. --ladder=local,local+chrome,provider+decodo+render")
	flags.Lookup("ladder").NoOptDefVal = "true"
	flags.StringVar(&f.expect, "expect", "", "succeed only if this CSS selector matches the page; otherwise it counts as blocked (and escalates with --ladder)")
	flags.BoolVar(&f.printSpec, "print-spec", false, "print the job spec, don't run it")
	flags.BoolVar(&f.printSpecVerbose, "print-spec-verbose", false, "like --print-spec, but every field is shown fully resolved")
	flags.BoolVar(&f.failOnEmpty, "fail-on-empty", false, "exit non-zero when every fetched item extracted nothing")
	flags.IntVarP(&f.concurrency, "concurrency", "c", defaults.Concurrency, "maximum concurrent fetches")
	flags.IntVarP(&f.retries, "retries", "r", defaults.Retries, "retries per fetch before giving up")
	flags.IntVar(&f.rps, "rps", defaults.RPS, "requests/sec across every host combined (0 = unlimited)")
	flags.IntVar(&f.maxProviderRequests, "max-provider-requests", defaults.MaxProviderRequests, "stop sending requests to the provider after N, retries included (0 = no cap)")
}

func (f *commonFlags) jobParams() JobParams {
	wasSet := func(name string) bool { return f.wasSet != nil && f.wasSet(name) }
	return JobParams{
		Proxy: f.proxy, Provider: f.provider, Template: f.template,
		Browser: f.browser, BrowserSet: wasSet("browser"),
		Profile: f.profile, ProfileSet: wasSet("profile"),
		Render: f.render, Geo: f.geo, Opts: f.opts,
		Timeout: f.timeout, Extract: f.extract, CSS: f.css, Headers: f.headers,
		IncludeTags: f.includeTags, ExcludeTags: f.excludeTags,
		Ladder: f.ladder.climb, Steps: f.ladder.steps, Expect: f.expect, ExpectSet: wasSet("expect"),
		Concurrency: f.concurrency, Retries: f.retries, RPS: f.rps, MaxProviderRequests: f.maxProviderRequests,
		KeepBody: f.keepBody,
	}
}

func resolveFetchUse(p JobParams) (string, *cliError) {
	if p.Proxy != "" && p.Provider != "" && !p.Ladder {
		return "", newCLIError(exitcode.UsageError, "both --proxy and --provider are set -- add --ladder to escalate between them, or remove one")
	}
	if p.Ladder {
		return "local", nil
	}

	fetchUse := "local"
	switch {
	case p.Proxy != "":
		fetchUse = "proxy"
	case p.Provider != "":
		fetchUse = "provider"
	}
	return fetchUse, nil
}

func requireProvider(p JobParams) *cliError {
	if p.Provider != "" {
		return nil
	}
	if flag := providerOnlyFlag(p); flag != "" {
		return newCLIError(exitcode.UsageError, "%s needs --provider to be set", flag)
	}
	return nil
}

func providerOnlyFlag(p JobParams) string {
	switch {
	case p.Template != "":
		return "--template"
	case p.Geo != "":
		return "--geo"
	case len(p.Opts) > 0:
		return "--opt"
	default:
		return ""
	}
}

func validateExpect(p JobParams) *cliError {
	if p.Expect == "" && p.ExpectSet {
		return newCLIError(exitcode.UsageError, "--expect needs a CSS selector")
	}
	return nil
}

func resolveBrowser(p JobParams) (string, *cliError) {
	if p.Browser == "" && p.BrowserSet {
		return "", newCLIError(exitcode.UsageError, "--browser needs a browser name, e.g. chrome")
	}
	name := p.Browser
	if name == "" {
		if !p.Render || p.Provider != "" {
			return "", nil
		}
		name = renderBrowser
	}
	switch {
	case p.Provider != "":
		return "", newCLIError(exitcode.UsageError, "%s can't be combined with --provider; to use both, list the steps, e.g. --ladder=local+%s,provider+%s", browserSubject(p), name, p.Provider)
	case p.Ladder:
		return "", newCLIError(exitcode.UsageError, "%s can't be combined with --ladder on its own; list the steps, e.g. --ladder=local,local+%s", browserSubject(p), name)
	case p.ProfileSet:
		return "", newCLIError(exitcode.UsageError, "%s can't be combined with --profile: the browser uses its own TLS and headers", browserSubject(p))
	}
	return name, nil
}

func browserSubject(p JobParams) string {
	if p.Browser == "" {
		return "--render without --provider opens a browser, which"
	}
	return "--browser"
}

func resolveProfile(p JobParams, fetchUse, browser string) (string, *cliError) {
	if browser != "" {
		return "", nil
	}
	if fetchUse != "provider" {
		return p.Profile, nil
	}
	if p.ProfileSet {
		return "", newCLIError(exitcode.UsageError, "--profile requires --proxy or the local tier, not --provider")
	}
	return "", nil
}
