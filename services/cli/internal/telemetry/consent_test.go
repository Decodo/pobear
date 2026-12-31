package telemetry

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestConsent(t *testing.T, saved string, env map[string]string) *Consent {
	t.Helper()
	path := filepath.Join(t.TempDir(), "home", "telemetry.json")
	if saved != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &Consent{Path: path, Getenv: func(name string) string { return env[name] }}
}

func TestState(t *testing.T) {
	const yes, no = `{"enabled":true,"noticeVersion":1}`, `{"enabled":false,"noticeVersion":1}`
	cases := []struct {
		name        string
		saved       string
		env         map[string]string
		wantEnabled bool
		wantAsk     bool
	}{
		{name: "never asked", wantAsk: true},
		{name: "saved yes", saved: yes, wantEnabled: true},
		{name: "saved no", saved: no},
		{name: "yes to an older notice", saved: `{"enabled":true,"noticeVersion":0}`, wantAsk: true},
		{name: "no to an older notice", saved: `{"enabled":false,"noticeVersion":0}`},
		{name: "yes to a newer notice", saved: `{"enabled":true,"noticeVersion":2}`, wantEnabled: true},
		{name: "corrupt file", saved: `{"enabled":tru`},
		{name: "env on, never asked", env: map[string]string{EnvVar: "on"}, wantEnabled: true},
		{name: "env 1 beats saved no", saved: no, env: map[string]string{EnvVar: "1"}, wantEnabled: true},
		{name: "env off beats saved yes", saved: yes, env: map[string]string{EnvVar: "off"}},
		{name: "env in capitals", saved: yes, env: map[string]string{EnvVar: "FALSE"}},
		{name: "env typo is off", saved: yes, env: map[string]string{EnvVar: "onn"}},
		{name: "do not track beats saved yes", saved: yes, env: map[string]string{DoNotTrack: "1"}},
		{name: "do not track beats env on", env: map[string]string{DoNotTrack: "1", EnvVar: "on"}},
		{name: "do not track with any other value", saved: yes, env: map[string]string{DoNotTrack: "please"}},
		{name: "do not track 0 has no effect", saved: yes, env: map[string]string{DoNotTrack: "0"}, wantEnabled: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := newTestConsent(t, c.saved, c.env).State()
			if got.Enabled != c.wantEnabled || got.ask != c.wantAsk {
				t.Errorf("State() = %+v, want enabled %v, ask %v", got, c.wantEnabled, c.wantAsk)
			}
			if got.Reason == "" {
				t.Error("State() has no reason")
			}
		})
	}
}

func TestAskSavesTheAnswer(t *testing.T) {
	cases := []struct {
		answer string
		want   bool
	}{
		{answer: "y\n", want: true},
		{answer: " YES \r\n", want: true},
		{answer: "\n"},
		{answer: "n\n"},
		{answer: "yeah no\n"},
	}
	for _, c := range cases {
		t.Run(c.answer, func(t *testing.T) {
			consent := newTestConsent(t, "", nil)
			var stderr bytes.Buffer
			consent.ask(strings.NewReader(c.answer), &stderr)

			got := consent.State()
			if got.Enabled != c.want || got.ask {
				t.Errorf("State() = %+v, want enabled %v and not asked again", got, c.want)
			}
			if !strings.Contains(stderr.String(), Notice) {
				t.Errorf("the question doesn't show the notice: %q", stderr.String())
			}
		})
	}
}

func TestAskWithoutAnAnswerAsksAgainNextTime(t *testing.T) {
	for _, input := range []string{"", "y"} {
		t.Run(input, func(t *testing.T) {
			consent := newTestConsent(t, "", nil)
			consent.ask(strings.NewReader(input), &bytes.Buffer{})

			if got := consent.State(); got.Enabled || !got.ask {
				t.Errorf("State() = %+v, want off and asked again", got)
			}
		})
	}
}

func TestAskKeepsTelemetryOffWhenTheAnswerCannotBeSaved(t *testing.T) {
	consent := newTestConsent(t, "", nil)
	if err := os.WriteFile(filepath.Dir(consent.Path), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	consent.ask(strings.NewReader("y\n"), &stderr)

	if consent.State().Enabled {
		t.Error("telemetry is on")
	}
	if !strings.Contains(stderr.String(), "telemetry stays off") {
		t.Errorf("stderr = %q, want a warning", stderr.String())
	}
}

func TestAskOnceWithoutATerminalDoesNothing(t *testing.T) {
	consent := newTestConsent(t, "", nil)
	var stdout, stderr bytes.Buffer
	consent.askOnce(strings.NewReader("y\n"), &stdout, &stderr)

	if stdout.Len()+stderr.Len() > 0 {
		t.Errorf("printed %q %q, want nothing", stdout.String(), stderr.String())
	}
	if _, err := os.Stat(consent.Path); !os.IsNotExist(err) {
		t.Errorf("a setting was saved (stat error %v)", err)
	}
}

func TestInstallIDLastsUntilTelemetryIsTurnedOff(t *testing.T) {
	c := newTestConsent(t, "", nil)
	save := func(enabled bool) string {
		t.Helper()
		if err := c.Save(enabled); err != nil {
			t.Fatal(err)
		}
		id, ok := c.InstallID()
		if ok != enabled {
			t.Fatalf("InstallID() ok = %v after saving %v", ok, enabled)
		}
		return id
	}

	first := save(true)
	if again := save(true); again != first {
		t.Errorf("turning on twice changed the ID from %s to %s", first, again)
	}
	save(false)
	if data, err := os.ReadFile(c.Path); err != nil || strings.Contains(string(data), first) {
		t.Errorf("file after turning off = %s (%v), want no ID", data, err)
	}
	if next := save(true); next == first {
		t.Error("the old ID came back after off and on")
	}
}
