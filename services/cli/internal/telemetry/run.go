package telemetry

import (
	"context"
	"io"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
)

const DebugEnvVar = "POBEAR_TELEMETRY_DEBUG"

type Recorder struct {
	Consent     *Consent
	Destination Destination
	Out         io.Writer
	mu          *sync.Mutex
	pending     *sync.WaitGroup
}

func NewRecorder(consent *Consent, destination Destination) *Recorder {
	return &Recorder{Consent: consent, Destination: destination, Out: os.Stderr, mu: &sync.Mutex{}, pending: &sync.WaitGroup{}}
}

func (r *Recorder) WithOut(out io.Writer) *Recorder {
	if r == nil {
		return nil
	}
	c := *r
	c.Out = out
	return &c
}

func (r *Recorder) Flush(ctx context.Context) {
	if r == nil {
		return
	}
	sent := make(chan struct{})
	go func() {
		r.pending.Wait()
		close(sent)
	}()
	select {
	case <-sent:
	case <-time.After(flushTimeout):
	case <-ctx.Done():
	}
}

type Run struct {
	recorder    *Recorder
	started     bool
	interrupted bool
	result      jobresult.Result
	kind        fault.Kind
	err         error
}

type runKey struct{}

func (r *Recorder) Begin(ctx context.Context) (context.Context, *Run) {
	if r == nil {
		return ctx, nil
	}
	run := &Run{recorder: r}
	return context.WithValue(ctx, runKey{}, run), run
}

func JobFinished(ctx context.Context, result jobresult.Result, kind fault.Kind, err error) {
	run, ok := ctx.Value(runKey{}).(*Run)
	if !ok {
		return
	}
	run.started, run.interrupted = true, ctx.Err() != nil
	run.result, run.kind, run.err = result, kind, err
}

func (run *Run) End(code int) {
	if run == nil {
		return
	}
	r := run.recorder
	state := r.Consent.State()
	debug := isSet(r.Consent.Getenv(DebugEnvVar))
	canSend := state.Enabled && r.Destination.Key != ""
	if !canSend && !debug {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	event := run.event(code)
	id, saved := r.Consent.InstallID()
	if state.Enabled && saved {
		if n, ok := r.Consent.countRun(); ok {
			event["first_run"], event["failure"] = n, run.failure(code)
		}
	}
	if !saved {
		id, event["temporary_id"] = uuid.NewString(), true
	}

	if debug {
		preview := Destination{Key: "debug", Endpoint: r.Destination.Endpoint}
		preview.deliver(printTransport{out: r.Out, note: r.debugNote(state)}, id, event, func() {})
		return
	}
	r.pending.Add(1)
	go r.Destination.deliver(nil, id, event, r.pending.Done)
}

func (r *Recorder) debugNote(state State) string {
	switch {
	case !state.Enabled:
		return "not sent: telemetry is off"
	case r.Destination.Key == "":
		return "not sent: this build has no PostHog key"
	default:
		return "not sent: debug mode"
	}
}

func (run *Run) event(code int) map[string]any {
	total := 0
	event := map[string]any{
		"outcome":       run.outcome(code),
		"items_success": run.result.Succeeded,
		"items_failed":  run.result.Failed,
	}
	for request, n := range run.result.Usage.Requests {
		event["requests_"+request.Step+"_"+request.Result] = n
		total += n
	}
	event["requests_total"] = total
	for _, feature := range run.result.Usage.Features {
		event["feature_"+string(feature)] = true
	}
	return event
}

func (run *Run) outcome(code int) string {
	switch {
	case run.interrupted || exitcode.Interrupted(code):
		return "interrupted"
	case run.result.Succeeded > 0 && run.result.Failed > 0:
		return "partial"
	case code == exitcode.Success && run.result.Failed == 0:
		return "success"
	default:
		return "failed"
	}
}

func (run *Run) failure(code int) string {
	outcome := run.outcome(code)
	switch {
	case outcome == "success" || outcome == "interrupted":
		return "none"
	case !run.started && code == exitcode.AuthFailure:
		return "auth"
	case !run.started:
		return "config"
	case run.result.Usage.BrowserFailed:
		return "no_browser"
	case run.kind == fault.Auth:
		return "auth"
	case run.kind == fault.Spec || run.kind == fault.Parse:
		return "config"
	case run.err != nil:
		return "other"
	default:
		return mostCommonFailure(run.result.Items)
	}
}

func mostCommonFailure(items []jobresult.Item) string {
	counts := map[string]int{}
	for _, item := range items {
		if item.Outcome == jobresult.Failed {
			counts[itemFailure(item)]++
		}
	}
	top, most := "other", 0
	for _, name := range []string{"auth", "blocked", "rate_limit", "timeout", "network", "other"} {
		if counts[name] > most {
			top, most = name, counts[name]
		}
	}
	return top
}

func itemFailure(item jobresult.Item) string {
	switch item.Kind {
	case fault.Auth:
		if item.Tier == "provider" {
			return "auth"
		}
		return "other"
	case fault.Blocked:
		return "blocked"
	case fault.RateLimit:
		return "rate_limit"
	case fault.Timeout:
		return "timeout"
	case fault.Network:
		return "network"
	default:
		return "other"
	}
}
