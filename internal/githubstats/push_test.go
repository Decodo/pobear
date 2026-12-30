package main

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const runsPath = "/repos/Decodo/pobear/actions/workflows/metrics.yml/runs"

type fakeMetrics struct {
	status   int
	location string
	bodies   []string
	username string
	password string
}

func (f *fakeMetrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.bodies = append(f.bodies, r.Method+" "+string(body))
	f.username, f.password, _ = r.BasicAuth()
	if f.location != "" {
		w.Header().Set("Location", f.location)
	}
	w.WriteHeader(f.status)
}

func fullTraffic(kind string, now time.Time, skip ...string) string {
	var days []string
	for ago := trafficHistoryDays; ago >= 0; ago-- {
		at := now.UTC().Truncate(day).Add(-time.Duration(ago) * day)
		if slices.Contains(skip, at.Format(time.DateOnly)) {
			continue
		}
		days = append(days, fmt.Sprintf(`{"timestamp":%q,"count":%d,"uniques":1}`, at.Format(time.RFC3339), 100+ago))
	}
	return fmt.Sprintf(`{%q:[%s]}`, kind, strings.Join(days, ","))
}

func runsJSON(startedAt ...string) string {
	runs := make([]string, 0, len(startedAt))
	for _, at := range startedAt {
		event, started, ok := strings.Cut(at, " ")
		if !ok {
			event, started = "schedule", at
		}
		runs = append(runs, fmt.Sprintf(`{"event":%q,"run_started_at":%q}`, event, started))
	}
	return `{"workflow_runs":[` + strings.Join(runs, ",") + `]}`
}

func pushAgainst(t *testing.T, github *fakeGitHub, metrics *fakeMetrics, env map[string]string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	server := httptest.NewServer(metrics)
	defer server.Close()
	all := map[string]string{"METRICS_IMPORT_URL": server.URL + "/api/v1/import/prometheus"}
	maps.Copy(all, env)
	return runAgainst(t, github, all, append([]string{"-push"}, args...)...)
}

func sentDays(body, metric string) []string {
	var days []string
	for line := range strings.Lines(body) {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == metricPrefix+metric {
			var ms int64
			_, _ = fmt.Sscan(fields[2], &ms)
			days = append(days, time.UnixMilli(ms).UTC().Format(time.DateOnly))
		}
	}
	return days
}

func TestPushSendsTheDaysSinceTheLastSuccessfulRun(t *testing.T) {
	tests := map[string]struct {
		runs      string
		args      []string
		wantFirst string
		wantCount int
		wantLog   string
	}{
		"first run backfills":           {runs: runsJSON(), wantFirst: "2026-12-16", wantCount: 14, wantLog: "2026-12-16 to 2026-12-29"},
		"ran yesterday":                 {runs: runsJSON("2026-12-29T06:17:00Z"), wantFirst: "2026-12-29", wantCount: 1, wantLog: "traffic days: 2026-12-29\n"},
		"ran just before midnight":      {runs: runsJSON("2026-12-29T23:59:59Z"), wantFirst: "2026-12-29", wantCount: 1, wantLog: "traffic days: 2026-12-29\n"},
		"three failed days":             {runs: runsJSON("2026-12-26T06:17:00Z"), wantFirst: "2026-12-26", wantCount: 4, wantLog: "2026-12-26 to 2026-12-29"},
		"already ran today":             {runs: runsJSON("2026-12-30T01:00:00Z"), wantCount: 0, wantLog: "traffic days: none, already sent"},
		"old run rerun today":           {runs: runsJSON("2026-12-28T06:17:00Z", "2026-12-30T01:00:00Z"), wantCount: 0, wantLog: "already sent"},
		"broken for a month":            {runs: runsJSON("2026-11-20T06:17:00Z"), wantFirst: "2026-12-16", wantCount: 14, wantLog: "2026-12-16 to 2026-12-29"},
		"days widens":                   {runs: runsJSON("2026-12-30T01:00:00Z"), args: []string{"-days", "14"}, wantFirst: "2026-12-16", wantCount: 14, wantLog: "2026-12-16 to 2026-12-29"},
		"days never skips a missed day": {runs: runsJSON("2026-12-26T06:17:00Z"), args: []string{"-days", "1"}, wantFirst: "2026-12-26", wantCount: 4, wantLog: "2026-12-26 to 2026-12-29"},
		"days never cuts the backfill":  {runs: runsJSON(), args: []string{"-days", "1"}, wantFirst: "2026-12-16", wantCount: 14, wantLog: "2026-12-16 to 2026-12-29"},
		"manual run counts":             {runs: runsJSON("workflow_dispatch 2026-12-29T06:17:00Z"), wantFirst: "2026-12-29", wantCount: 1, wantLog: "traffic days: 2026-12-29\n"},
		"pull request run is ignored":   {runs: runsJSON("pull_request 2026-12-30T05:00:00Z", "2026-12-29T06:17:00Z"), wantFirst: "2026-12-29", wantCount: 1, wantLog: "traffic days: 2026-12-29\n"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			github := newFakeGitHub()
			github.replies[runsPath] = test.runs
			github.replies["/repos/Decodo/pobear/traffic/views"] = fullTraffic("views", testNow)
			github.replies["/repos/Decodo/pobear/traffic/clones"] = fullTraffic("clones", testNow)
			metrics := &fakeMetrics{status: http.StatusNoContent}

			stdout, stderr, err := pushAgainst(t, github, metrics, nil, append([]string{"-workflow", "metrics.yml"}, test.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if len(metrics.bodies) != 1 {
				t.Fatalf("got %d requests, want one", len(metrics.bodies))
			}
			for _, metric := range []string{"views", "views_unique", "clones", "clones_unique"} {
				days := sentDays(metrics.bodies[0], metric)
				if len(days) != test.wantCount || (test.wantCount > 0 && (days[0] != test.wantFirst || days[len(days)-1] != "2026-12-29")) {
					t.Errorf("%s days = %v, want %d from %s to 2026-12-29", metric, days, test.wantCount, test.wantFirst)
				}
			}
			if !strings.Contains(metrics.bodies[0], "pobear_github_stars 118 ") {
				t.Error("the stars were not sent")
			}
			if !strings.Contains(stdout, test.wantLog) || strings.Contains(stdout, metricPrefix) {
				t.Errorf("stdout = %q, want a summary with %q and no metric values", stdout, test.wantLog)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want it empty", stderr)
			}
		})
	}
}

func TestPushLogsIn(t *testing.T) {
	metrics := &fakeMetrics{status: http.StatusNoContent}
	env := map[string]string{"METRICS_USERNAME": "writer\n", "METRICS_PASSWORD": " s3cret\n"}
	if _, _, err := pushAgainst(t, newFakeGitHub(), metrics, env, "-days", "2"); err != nil {
		t.Fatal(err)
	}
	if metrics.username != "writer" || metrics.password != "s3cret" {
		t.Errorf("login = %q / %q", metrics.username, metrics.password)
	}
}

func TestPushSendsNothingWhenGitHubIsIncomplete(t *testing.T) {
	tests := map[string]struct {
		breakIt func(*fakeGitHub)
		wantErr string
	}{
		"last call down": {
			breakIt: func(f *fakeGitHub) { f.status["/repos/Decodo/pobear/traffic/clones"] = 503 },
			wantErr: "reading clones: GitHub answered 503",
		},
		"yesterday not ready": {
			breakIt: func(f *fakeGitHub) {
				f.replies["/repos/Decodo/pobear/traffic/clones"] = fullTraffic("clones", testNow, "2026-12-29")
			},
			wantErr: "GitHub has no clones for 2026-12-29 yet",
		},
		"run history down": {
			breakIt: func(f *fakeGitHub) { f.status[runsPath] = 404 },
			wantErr: "reading the last successful run: GitHub answered 404",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			github := newFakeGitHub()
			github.replies[runsPath] = runsJSON("2026-12-28T06:17:00Z")
			test.breakIt(github)
			metrics := &fakeMetrics{status: http.StatusNoContent}
			_, _, err := pushAgainst(t, github, metrics, nil, "-workflow", "metrics.yml")
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, test.wantErr)
			}
			if len(metrics.bodies) != 0 {
				t.Errorf("sent %d requests, want none", len(metrics.bodies))
			}
		})
	}
}

func TestOlderGapIsAWarning(t *testing.T) {
	github := newFakeGitHub()
	github.replies["/repos/Decodo/pobear/traffic/views"] = fullTraffic("views", testNow, "2026-12-20")
	github.replies["/repos/Decodo/pobear/traffic/clones"] = fullTraffic("clones", testNow)
	metrics := &fakeMetrics{status: http.StatusNoContent}
	_, stderr, err := pushAgainst(t, github, metrics, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "GitHub has no traffic for views on 2026-12-20\n") {
		t.Errorf("stderr = %q, want a warning about 2026-12-20", stderr)
	}
	if len(metrics.bodies) != 1 {
		t.Errorf("got %d requests, want one", len(metrics.bodies))
	}
}

func TestPushFailures(t *testing.T) {
	tests := map[string]struct {
		metrics fakeMetrics
		env     map[string]string
		wantErr string
	}{
		"login refused":      {metrics: fakeMetrics{status: 401}, wantErr: "the metrics server answered 401 Unauthorized, want 204"},
		"server error":       {metrics: fakeMetrics{status: 500}, wantErr: "answered 500"},
		"login page":         {metrics: fakeMetrics{status: 200}, wantErr: "answered 200 OK, want 204"},
		"redirect":           {metrics: fakeMetrics{status: 302, location: "/login"}, wantErr: "answered 302 Found"},
		"no URL":             {env: map[string]string{"METRICS_IMPORT_URL": ""}, wantErr: "METRICS_IMPORT_URL is not set"},
		"URL without scheme": {env: map[string]string{"METRICS_IMPORT_URL": "vm.internal.test/api/v1/import/prometheus"}, wantErr: "METRICS_IMPORT_URL is not an http(s) URL"},
		"JSON import path":   {env: map[string]string{"METRICS_IMPORT_URL": "https://vm.internal.test/api/v1/import"}, wantErr: "METRICS_IMPORT_URL must end in /api/v1/import/prometheus"},
		"login over http":    {env: map[string]string{"METRICS_IMPORT_URL": "http://vm.internal.test/api/v1/import/prometheus", "METRICS_USERNAME": "writer", "METRICS_PASSWORD": "s3cret"}, wantErr: "must use https when a login is set"},
		"username only":      {env: map[string]string{"METRICS_USERNAME": "writer"}, wantErr: "set both METRICS_USERNAME and METRICS_PASSWORD"},
		"unknown host":       {env: map[string]string{"METRICS_IMPORT_URL": "http://vm.internal.invalid/api/v1/import/prometheus"}, wantErr: "sending the metrics: the metrics server"},
		"nothing listening":  {env: map[string]string{"METRICS_IMPORT_URL": "http://127.0.0.1:1/api/v1/import/prometheus"}, wantErr: "refused the connection"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, err := pushAgainst(t, newFakeGitHub(), &test.metrics, test.env, "-days", "2")
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, test.wantErr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want it empty", stdout)
			}
			for _, secret := range []string{"vm.internal", "127.0.0.1"} {
				if strings.Contains(err.Error()+stderr, secret) {
					t.Errorf("the output names the server: %v %s", err, stderr)
				}
			}
			if len(test.metrics.bodies) > 1 {
				t.Errorf("got %d requests, want at most one", len(test.metrics.bodies))
			}
		})
	}
}

func TestBadFlags(t *testing.T) {
	for args, wantErr := range map[string]string{
		"-days 0":    "-days must be between 1 and 14, got 0",
		"-days 15":   "-days must be between 1 and 14, got 15",
		"-days -1":   "-days must be between 1 and 14, got -1",
		"-days many": "invalid value",
		"push":       `unexpected argument "push"`,
	} {
		t.Run(args, func(t *testing.T) {
			_, _, err := runAgainst(t, newFakeGitHub(), nil, strings.Fields(args)...)
			if err == nil || !strings.Contains(err.Error(), wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, wantErr)
			}
		})
	}
}
