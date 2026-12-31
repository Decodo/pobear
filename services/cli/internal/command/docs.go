package command

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"syscall"

	"github.com/Decodo/pobear/pkg/exitcode"
)

type Docs struct {
	Version  string
	Commands map[string]string
}

func (*Docs) Summary() string { return "Print the contract for driving pobear from a script or agent" }

type docCommand struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

type docExitCode struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

type docOutput struct {
	Stdout string   `json:"stdout"`
	Stderr string   `json:"stderr"`
	Item   []string `json:"itemFields"`
}

type docContract struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
}

type docRecipe struct {
	ID      string   `json:"id"`
	Summary string   `json:"summary"`
	Steps   []string `json:"steps"`
}

type docPayload struct {
	Version   string        `json:"version"`
	Commands  []docCommand  `json:"commands"`
	ExitCodes []docExitCode `json:"exitCodes"`
	Output    docOutput     `json:"output"`
	Contracts []docContract `json:"contracts"`
	Recipes   []docRecipe   `json:"recipes"`
}

func (d *Docs) Run(_ context.Context, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	asJSON := false
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		default:
			fmt.Fprintf(stderr, "pobear: unknown flag: %s\n", a)
			return exitcode.UsageError
		}
	}

	payload := d.payload()
	if asJSON {
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "pobear: %v\n", err)
			return exitcode.Fatal
		}
		fmt.Fprintln(stdout, string(encoded))
		return exitcode.Success
	}

	printDocs(stdout, payload)
	return exitcode.Success
}

func (d *Docs) payload() docPayload {
	names := make([]string, 0, len(d.Commands))
	for name := range d.Commands {
		names = append(names, name)
	}
	sort.Strings(names)

	commands := make([]docCommand, 0, len(names))
	for _, name := range names {
		commands = append(commands, docCommand{Name: name, Summary: d.Commands[name]})
	}

	version := d.Version
	if version == "" {
		version = "dev"
	}

	return docPayload{
		Version:  version,
		Commands: commands,
		ExitCodes: []docExitCode{
			{Code: exitcode.Success, Meaning: "everything succeeded"},
			{Code: exitcode.AuthFailure, Meaning: "auth failure: a credential is missing or was rejected"},
			{Code: exitcode.UsageError, Meaning: "usage error, invalid job spec, or provider request cap reached"},
			{Code: exitcode.PartialFailure, Meaning: "some items failed; the ones that succeeded are on stdout"},
			{Code: exitcode.Fatal, Meaning: "every item failed, or the failure is unclassified"},
			{Code: exitcode.FromSignal(int(syscall.SIGINT)), Meaning: "stopped by Ctrl-C (129 for SIGHUP, 143 for SIGTERM); items finished before that are kept"},
		},
		Output: docOutput{
			Stdout: "one NDJSON object per fetched item",
			Stderr: "any `pobear: warning:` lines (provider options left unset, before the run), the `fetched N, errors N, skipped N` summary, and one detail line per failed URL or query (a query in double quotes)",
			Item:   []string{"url", "query", "finalUrl", "parentUrl", "status", "body", "depth", "data", "tier", "step", "blockReason", "attempts"},
		},
		Contracts: []docContract{
			{
				ID:      "provider-schema",
				Summary: "`pobear providers <name> --json` is the stable way to discover a provider's fields; --help is free text and must not be parsed",
			},
			{
				ID:      "spec-round-trip",
				Summary: "`--print-spec` output is valid, equivalent input to `pobear run -`, and printing it needs no credential",
			},
			{
				ID:      "bare-output",
				Summary: "`--bare` prints only the extracted value with no envelope, and requires at most one extracted field",
			},
			{
				ID:      "item-subject",
				Summary: "an item carries `url` and `finalUrl` when the job fetched URLs (`source.urls`, a crawl), or `query` when it sent queries to a provider template (`source.queries`, `scrape --query`), never both; a failed query's stderr line starts with the query in double quotes",
			},
			{
				ID:      "item-body",
				Summary: "an item's `body` (the raw response) is present only when no --extract/--css stage ran, or with --keep-body / `sink.body: true`",
			},
			{
				ID:      "empty-extraction",
				Summary: "`empty N` in the summary counts fetched items whose stages produced nothing; --fail-on-empty exits 5 when every item was empty",
			},
			{
				ID:      "soft-block",
				Summary: "a known vendor's challenge page and an empty or near-empty 200 page are reported as [blocked]; any other challenge page answers with HTTP 200 and real text, so `empty N` equal to the fetched count is the signal, unless --expect / fetch.expect names an element every good page has: a page without it is reported as [blocked: expect]",
			},
			{
				ID:      "block-reason",
				Summary: "`blockReason` and `attempts` (tier, step, status, reason, ms) appear on an item only when its page needed more than one attempt; `blockReason` is the reason of the last blocked or rate-limited attempt, and a failed URL's stderr line shows it as `[kind: reason]`. With a list of steps (`--ladder=local,local+chrome`), records and attempts also have `step`, and the stderr line adds `after <steps tried>`. Reasons: `status-<code>`, `block-page:<vendor>`, `challenge-header:<vendor>`, `vendor-cookie:<vendor>`, `empty-page`, `expect`, or the fault kind",
			},
			{
				ID:      "telemetry",
				Summary: "pobear never sends usage stats unless the user turned them on. In a terminal (a pseudo-terminal included), the first run stops to ask; set POBEAR_TELEMETRY=off to skip the question. Without a terminal it never asks. Turning them on is the user's decision, not the agent's",
			},
		},
		Recipes: []docRecipe{
			{
				ID:      "find-by-name",
				Summary: "find a site or page by name: search Google through the decodo provider with parsed results, take the first organic result's URL, then scrape it. Run the steps in order and stop at the first that exits non-zero: step 1 exits with pobear's exit code, step 2 when the search has no organic result. Needs a decodo credential (`pobear auth decodo`); the search is one provider request",
				Steps: []string{
					`json=$(pobear scrape --provider decodo --template google_search --query '<name>' --opt parse=true --bare)`,
					`url=$(printf '%s\n' "$json" | jq -er '.results.results.organic[0].url // empty')`,
					`pobear scrape "$url" -e markdown-only-main --ladder --provider decodo`,
				},
			},
		},
	}
}

func printDocs(stdout io.Writer, p docPayload) {
	fmt.Fprintf(stdout, "pobear %s — driving it from a script or agent\n\n", p.Version)

	fmt.Fprintln(stdout, "Commands:")
	width := 0
	for _, c := range p.Commands {
		if len(c.Name) > width {
			width = len(c.Name)
		}
	}
	for _, c := range p.Commands {
		fmt.Fprintf(stdout, "  %-*s  %s\n", width, c.Name, c.Summary)
	}

	fmt.Fprintln(stdout, "\nOutput:")
	fmt.Fprintf(stdout, "  stdout  %s\n", p.Output.Stdout)
	fmt.Fprintf(stdout, "  stderr  %s\n", p.Output.Stderr)
	fmt.Fprintf(stdout, "  fields  %v\n", p.Output.Item)

	fmt.Fprintln(stdout, "\nExit codes:")
	for _, e := range p.ExitCodes {
		fmt.Fprintf(stdout, "  %d  %s\n", e.Code, e.Meaning)
	}

	fmt.Fprintln(stdout, "\nContracts:")
	for _, c := range p.Contracts {
		fmt.Fprintf(stdout, "  %s\n    %s\n", c.ID, c.Summary)
	}

	fmt.Fprintln(stdout, "\nRecipes:")
	for _, r := range p.Recipes {
		fmt.Fprintf(stdout, "  %s\n    %s\n", r.ID, r.Summary)
		for _, step := range r.Steps {
			fmt.Fprintf(stdout, "    $ %s\n", step)
		}
	}

	fmt.Fprintln(stdout, "\nRun `pobear docs --json` for the same content as a parseable document.")
}

type Summarizer interface {
	Summary() string
}
