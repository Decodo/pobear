package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

type sentEvent struct {
	Event      string         `json:"event"`
	DistinctID string         `json:"distinct_id"`
	Properties map[string]any `json:"properties"`
}

func fakePostHog(t *testing.T, status int) (d Destination, received func() []sentEvent) {
	t.Helper()
	requests := make(chan []sentEvent, 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			APIKey string      `json:"api_key"`
			Batch  []sentEvent `json:"batch"`
		}
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil || body.APIKey != "test-key" {
			t.Errorf("request %s (%v), want test-key", data, err)
		}
		requests <- body.Batch
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return Destination{Key: "test-key", Endpoint: srv.URL}, func() []sentEvent {
		var events []sentEvent
		for len(requests) > 0 {
			events = append(events, <-requests...)
		}
		return events
	}
}

func sendRun(t *testing.T, r *Recorder) (took time.Duration, printed string) {
	t.Helper()
	var out bytes.Buffer
	start := time.Now()
	_, run := r.WithOut(&out).Begin(t.Context())
	run.End(0)
	r.Flush(t.Context())
	return time.Since(start), out.String()
}

func TestEachRunIsSentOnceWithTheInstallID(t *testing.T) {
	d, received := fakePostHog(t, http.StatusOK)
	c := newTestConsent(t, "", nil)
	if err := c.Save(true); err != nil {
		t.Fatal(err)
	}
	r := NewRecorder(c, d)
	_, printed := sendRun(t, r)
	sendRun(t, r)

	events := received()
	if len(events) != 2 || printed != "" {
		t.Fatalf("sent %v and printed %q, want two events and no output", events, printed)
	}
	id, _ := c.InstallID()
	for _, e := range events {
		if e.Event != "pobear_run" || e.DistinctID != id || e.Properties["temporary_id"] != nil {
			t.Errorf("event = %+v, want pobear_run from %s", e, id)
		}
	}
	want := []string{
		"$geoip_disable", "$go_version", "$lib", "$lib_version", "$os", "$os_distro", "$os_version", "$process_person_profile",
		"failure", "first_run", "items_failed", "items_success", "outcome", "requests_total",
	}
	for _, name := range slices.Sorted(maps.Keys(events[0].Properties)) {
		if !slices.Contains(want, name) {
			t.Errorf("unexpected property %s = %v", name, events[0].Properties[name])
		}
	}
	if events[0].Properties["$geoip_disable"] != true || events[0].Properties["$process_person_profile"] != false {
		t.Errorf("properties = %v, want no location lookup and no person profile", events[0].Properties)
	}
}

func TestNothingIsSentUnlessTelemetryIsOn(t *testing.T) {
	const yes = `{"enabled":true,"noticeVersion":1,"installId":"x"}`
	tests := []struct {
		name  string
		saved string
		env   map[string]string
	}{
		{name: "never asked"},
		{name: "said no", saved: `{"enabled":false,"noticeVersion":1}`},
		{name: "older notice", saved: `{"enabled":true,"noticeVersion":0,"installId":"x"}`},
		{name: "do not track", saved: yes, env: map[string]string{DoNotTrack: "1", EnvVar: "on"}},
		{name: "off in the environment", saved: yes, env: map[string]string{EnvVar: "off"}},
		{name: "debug mode", saved: yes, env: map[string]string{DebugEnvVar: "1"}},
		{name: "debug mode, another value", saved: yes, env: map[string]string{DebugEnvVar: "2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, received := fakePostHog(t, http.StatusOK)
			sendRun(t, NewRecorder(newTestConsent(t, tt.saved, tt.env), d))
			time.Sleep(50 * time.Millisecond)
			if events := received(); len(events) != 0 {
				t.Errorf("sent %v, want nothing", events)
			}
		})
	}
}

func TestEnvironmentOnlyRunsUseATemporaryID(t *testing.T) {
	d, received := fakePostHog(t, http.StatusOK)
	c := newTestConsent(t, "", map[string]string{EnvVar: "on"})
	r := NewRecorder(c, d)
	sendRun(t, r)
	sendRun(t, r)

	events := received()
	if len(events) != 2 || events[0].DistinctID == events[1].DistinctID {
		t.Fatalf("events = %v, want two with different IDs", events)
	}
	for _, e := range events {
		if e.Properties["temporary_id"] != true || e.Properties["first_run"] != nil {
			t.Errorf("properties = %v, want temporary_id and no first_run", e.Properties)
		}
	}
}

func TestSendingFailuresAreQuietAndShort(t *testing.T) {
	release := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(release) })
	rejecting, received := fakePostHog(t, http.StatusInternalServerError)

	tests := []struct {
		name string
		d    Destination
		max  time.Duration
	}{
		{name: "refused connection", d: Destination{Key: "test-key", Endpoint: "http://127.0.0.1:1"}, max: 500 * time.Millisecond},
		{name: "server error", d: rejecting, max: 500 * time.Millisecond},
		{name: "server never answers", d: Destination{Key: "test-key", Endpoint: hanging.URL}, max: flushTimeout + 500*time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestConsent(t, `{"enabled":true,"noticeVersion":1,"installId":"x"}`, nil)
			took, printed := sendRun(t, NewRecorder(c, tt.d))
			if took > tt.max || printed != "" {
				t.Errorf("took %v and printed %q, want at most %v and no output", took, printed, tt.max)
			}
		})
	}
	if events := received(); len(events) != 1 {
		t.Errorf("server error got %d requests, want no retries", len(events))
	}
}

func TestBuildsWithoutAKeyNeverAsk(t *testing.T) {
	c := newTestConsent(t, "", nil)
	NewRecorder(c, Destination{}).AskOnce(nil, nil, nil)
	if !c.State().ask {
		t.Error("an answer was saved")
	}
}

func TestFlushStopsWhenInterrupted(t *testing.T) {
	release := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(release) })

	r := NewRecorder(newTestConsent(t, "", map[string]string{EnvVar: "on"}), Destination{Key: "test-key", Endpoint: hanging.URL})
	_, run := r.Begin(t.Context())
	run.End(0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start := time.Now()
	r.Flush(ctx)
	if took := time.Since(start); took > flushTimeout/2 {
		t.Errorf("waited %v after the interruption", took)
	}
}

func TestSendingLeavesNoOpenConnections(t *testing.T) {
	var open atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed:
			open.Add(-1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)

	r := NewRecorder(newTestConsent(t, "", map[string]string{EnvVar: "on"}), Destination{Key: "test-key", Endpoint: srv.URL})
	for range 5 {
		sendRun(t, r)
	}
	for deadline := time.Now().Add(2 * time.Second); open.Load() > 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if n := open.Load(); n != 0 {
		t.Errorf("%d connections still open", n)
	}
}
