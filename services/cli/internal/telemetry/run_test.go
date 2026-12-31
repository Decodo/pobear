package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
)

func finishRun(t *testing.T, c *Consent, code int, job func(ctx context.Context)) map[string]any {
	t.Helper()
	var out bytes.Buffer
	ctx, run := NewRecorder(c, Destination{}).WithOut(&out).Begin(t.Context())
	if job != nil {
		job(ctx)
	}
	run.End(code)
	_, event, found := strings.Cut(out.String(), "): ")
	if !found {
		return nil
	}
	var got struct{ Properties map[string]any }
	if err := json.Unmarshal([]byte(event), &got); err != nil {
		t.Fatalf("%v in %q", err, out.String())
	}
	maps.DeleteFunc(got.Properties, func(name string, _ any) bool { return strings.HasPrefix(name, "$") })
	return got.Properties
}

func failedItems(kinds ...fault.Kind) jobresult.Result {
	r := jobresult.Result{Failed: len(kinds)}
	for _, k := range kinds {
		r.Items = append(r.Items, jobresult.Item{Outcome: jobresult.Failed, Kind: k, Tier: "local"})
	}
	return r
}

func TestRunOutcomeAndFailure(t *testing.T) {
	mixed := failedItems(fault.Timeout)
	mixed.Succeeded = 1
	fromProvider := failedItems(fault.Auth)
	fromProvider.Items[0].Tier = "provider"
	noBrowser := failedItems(fault.Network, fault.HTTP)
	noBrowser.Usage.BrowserFailed = true

	tests := []struct {
		name        string
		code        int
		result      jobresult.Result
		kind        fault.Kind
		err         error
		notStarted  bool
		wantOutcome string
		wantFailure string
	}{
		{name: "success", result: jobresult.Result{Succeeded: 2}, wantOutcome: "success", wantFailure: "none"},
		{name: "nothing to fetch", wantOutcome: "success", wantFailure: "none"},
		{name: "partial", code: 4, result: mixed, wantOutcome: "partial", wantFailure: "timeout"},
		{name: "partial, exit code of the request cap", code: 3, result: mixed, wantOutcome: "partial", wantFailure: "timeout"},
		{name: "failed pages without an exit code", result: failedItems(fault.Blocked), wantOutcome: "failed", wantFailure: "blocked"},
		{name: "most common reason wins", code: 5, result: failedItems(fault.Network, fault.RateLimit, fault.RateLimit), wantOutcome: "failed", wantFailure: "rate_limit"},
		{name: "other wins when most common", code: 5, result: failedItems(fault.Network, fault.HTTP, fault.HTTP), wantOutcome: "failed", wantFailure: "other"},
		{name: "a named reason wins a tie", code: 5, result: failedItems(fault.HTTP, fault.Network), wantOutcome: "failed", wantFailure: "network"},
		{name: "the site's own login", code: 1, result: failedItems(fault.Auth), wantOutcome: "failed", wantFailure: "other"},
		{name: "rejected provider credential", code: 1, result: fromProvider, wantOutcome: "failed", wantFailure: "auth"},
		{name: "browser step didn't start", code: 5, result: noBrowser, wantOutcome: "failed", wantFailure: "no_browser"},
		{name: "every page came back empty", code: 5, result: jobresult.Result{Succeeded: 1}, wantOutcome: "failed", wantFailure: "other"},
		{name: "bad flag", code: 3, notStarted: true, wantOutcome: "failed", wantFailure: "config"},
		{name: "job file missing", code: 5, notStarted: true, wantOutcome: "failed", wantFailure: "config"},
		{name: "missing credential", code: 1, notStarted: true, wantOutcome: "failed", wantFailure: "auth"},
		{name: "missing credential in a step", code: 1, kind: fault.Auth, err: errors.New("x"), wantOutcome: "failed", wantFailure: "auth"},
		{name: "bad spec", code: 3, kind: fault.Spec, err: errors.New("x"), wantOutcome: "failed", wantFailure: "config"},
		{name: "output can't be written", code: 5, err: errors.New("x"), wantOutcome: "failed", wantFailure: "other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestConsent(t, `{"enabled":true,"noticeVersion":1,"installId":"x"}`, map[string]string{DebugEnvVar: "1"})
			job := func(ctx context.Context) { JobFinished(ctx, tt.result, tt.kind, tt.err) }
			if tt.notStarted {
				job = nil
			}
			got := finishRun(t, c, tt.code, job)
			if got["outcome"] != tt.wantOutcome || got["failure"] != tt.wantFailure {
				t.Errorf("outcome %v, failure %v; want %s, %s", got["outcome"], got["failure"], tt.wantOutcome, tt.wantFailure)
			}
		})
	}
}

func TestInterruptedRun(t *testing.T) {
	c := newTestConsent(t, `{"enabled":true,"noticeVersion":1,"installId":"x"}`, map[string]string{DebugEnvVar: "1"})
	got := finishRun(t, c, 130, func(ctx context.Context) {
		ctx, cancel := context.WithCancel(ctx)
		cancel()
		JobFinished(ctx, jobresult.Result{Succeeded: 1, Failed: 1}, "", ctx.Err())
	})
	if got["outcome"] != "interrupted" || got["failure"] != "none" || got["items_success"] != 1.0 {
		t.Errorf("event = %v, want an interrupted run with its finished items", got)
	}
}

func TestEventFields(t *testing.T) {
	c := newTestConsent(t, `{"enabled":true,"noticeVersion":1,"installId":"x"}`, map[string]string{DebugEnvVar: "1"})
	if err := os.WriteFile(c.runsPath(), []byte("5"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := finishRun(t, c, 0, func(ctx context.Context) {
		JobFinished(ctx, jobresult.Result{Succeeded: 1, Usage: jobresult.Usage{
			Requests: map[jobresult.Request]int{{Step: "local", Result: "blocked"}: 2, {Step: "provider", Result: "success"}: 1},
			Features: []jobresult.Feature{jobresult.FeatureLadder},
		}}, "", nil)
	})
	want := map[string]any{
		"outcome": "success", "items_success": 1.0, "items_failed": 0.0,
		"requests_total": 3.0, "requests_local_blocked": 2.0, "requests_provider_success": 1.0, "feature_ladder": true,
	}
	if !maps.Equal(got, want) {
		t.Errorf("event = %v, want %v", got, want)
	}
}

func TestOnlyTheFirstFiveRunsAreNumbered(t *testing.T) {
	c := newTestConsent(t, `{"enabled":true,"noticeVersion":1,"installId":"x"}`, map[string]string{DebugEnvVar: "1"})
	for i := 1; i <= 5; i++ {
		if got := finishRun(t, c, 3, nil); got["first_run"] != float64(i) {
			t.Errorf("run %d: event = %v", i, got)
		}
		if err := c.Save(true); err != nil {
			t.Fatal(err)
		}
	}
	got := finishRun(t, c, 3, nil)
	if _, ok := got["first_run"]; ok || got["failure"] != nil {
		t.Errorf("run 6: event = %v, want no first_run or failure", got)
	}

	if err := errors.Join(c.Save(false), c.Save(true)); err != nil {
		t.Fatal(err)
	}
	if got := finishRun(t, c, 3, nil); got["first_run"] != 1.0 {
		t.Errorf("after off and on: event = %v, want first_run 1", got)
	}
}

func TestRunsAreNotNumberedWithoutASavedYes(t *testing.T) {
	tests := []struct {
		name  string
		saved string
		env   map[string]string
		note  string
	}{
		{name: "turned on by the environment only", env: map[string]string{EnvVar: "on"}, note: "not sent: this build has no PostHog key"},
		{name: "off", saved: `{"enabled":false,"noticeVersion":1}`, note: "not sent: telemetry is off"},
		{name: "do not track", saved: `{"enabled":true,"noticeVersion":1}`, env: map[string]string{DoNotTrack: "1"}, note: "not sent: telemetry is off"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{DebugEnvVar: "1"}
			maps.Copy(env, tt.env)
			c := newTestConsent(t, tt.saved, env)
			before, _ := c.load()

			var out bytes.Buffer
			_, run := NewRecorder(c, Destination{}).WithOut(&out).Begin(t.Context())
			run.End(0)

			if !strings.Contains(out.String(), "("+tt.note+")") || strings.Contains(out.String(), "first_run") {
				t.Errorf("printed %q, want the note %q and no first_run", out.String(), tt.note)
			}
			if after, _ := c.load(); after != before {
				t.Errorf("saved setting changed from %+v to %+v", before, after)
			}
		})
	}
}

func TestBuildsWithoutAKeyPrintAndCountNothing(t *testing.T) {
	c := newTestConsent(t, `{"enabled":true,"noticeVersion":1,"installId":"x"}`, nil)
	if got := finishRun(t, c, 0, nil); got != nil {
		t.Errorf("printed %v, want nothing", got)
	}
	if _, err := os.Stat(c.runsPath()); !os.IsNotExist(err) {
		t.Errorf("run counter exists (%v), want none counted", err)
	}
}

func TestTurningOffIsNotUndoneByFinishingRuns(t *testing.T) {
	d, _ := fakePostHog(t, http.StatusOK)
	for range 50 {
		c := newTestConsent(t, "", nil)
		if err := c.Save(true); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				_, run := NewRecorder(c, d).Begin(t.Context())
				run.End(0)
			})
		}
		if err := c.Save(false); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if c.State().Enabled {
			t.Fatal("telemetry is on again after turning it off")
		}
	}
}
