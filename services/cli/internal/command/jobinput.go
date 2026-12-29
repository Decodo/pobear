package command

import (
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type JobParams struct {
	Proxy               string
	Provider            string
	Template            string
	Browser             string
	BrowserSet          bool
	Profile             string
	ProfileSet          bool
	Render              bool
	Geo                 string
	Opts                []string
	Timeout             string
	Extract             string
	CSS                 []string
	IncludeTags         []string
	ExcludeTags         []string
	Headers             []string
	Ladder              bool
	Steps               []jobspec.Step
	Expect              string
	ExpectSet           bool
	Concurrency         int
	Retries             int
	RPS                 int
	MaxProviderRequests int
	KeepBody            bool
}

func buildJobInput(p JobParams, providers *providerator.Providerator, credentialsPath string, source itemSource, requireCredential bool) (jobgen.Input, []string, *cliError) {
	stages, cerr := buildStages(p)
	if cerr != nil {
		return jobgen.Input{}, nil, cerr
	}

	in, warnings, cerr := buildFetchInput(p, providers, credentialsPath, source, requireCredential)
	if cerr != nil {
		return jobgen.Input{}, nil, cerr
	}
	if cerr := validateExpect(p); cerr != nil {
		return jobgen.Input{}, nil, cerr
	}

	headers, cerr := buildHeaders(p.Headers)
	if cerr != nil {
		return jobgen.Input{}, nil, cerr
	}

	in.Timeout, in.Headers, in.Expect, in.Stages = p.Timeout, headers, p.Expect, stages
	in.Concurrency, in.RPS, in.Retries, in.MaxProviderRequests = &p.Concurrency, &p.RPS, &p.Retries, &p.MaxProviderRequests
	in.SinkBody = p.KeepBody
	return in, warnings, nil
}

func buildFetchInput(p JobParams, providers *providerator.Providerator, credentialsPath string, source itemSource, requireCredential bool) (jobgen.Input, []string, *cliError) {
	if len(p.Steps) > 0 {
		in, cerr := resolveSteps(p, providers, credentialsPath, source, requireCredential)
		if cerr != nil {
			return jobgen.Input{}, nil, cerr
		}
		profile := ""
		if p.ProfileSet {
			profile = p.Profile
		}
		return jobgen.Input{Steps: in.steps, Providers: in.providers, Proxy: p.Proxy, Profile: profile}, in.warnings, nil
	}

	fetchUse, cerr := resolveFetchUse(p)
	if cerr != nil {
		return jobgen.Input{}, nil, cerr
	}
	if cerr := requireProvider(p); cerr != nil {
		return jobgen.Input{}, nil, cerr
	}

	browser, cerr := resolveBrowser(p)
	if cerr != nil {
		return jobgen.Input{}, nil, cerr
	}

	opts := mergeOptions(p.Render && p.Provider != "", p.Geo, p.Opts)
	var fetchOptions map[string]any
	var warnings []string
	if p.Provider != "" {
		fetchOptions, warnings, cerr = resolveProviderOptions(providers, credentialsPath, p.Provider, p.Template, source, opts, requireCredential, optFlagHint)
		if cerr != nil {
			return jobgen.Input{}, nil, cerr
		}
	} else {
		fetchOptions = stringMapToAny(opts)
	}

	profile, cerr := resolveProfile(p, fetchUse, browser)
	if cerr != nil {
		return jobgen.Input{}, nil, cerr
	}

	return jobgen.Input{
		FetchUse: fetchUse, Ladder: p.Ladder, Proxy: p.Proxy, Provider: p.Provider, Template: p.Template,
		Browser: browser, Profile: profile, Options: fetchOptions,
	}, warnings, nil
}
