package browser_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Decodo/pobear/pkg/browser"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		want      *browser.Manifest
		wantField string
	}{
		{
			name: "chromium browser",
			yaml: `
name: chrome
executable: /opt/chrome/chrome
args: [--disable-blink-features=AutomationControlled]
env: {TZ: UTC}
cdp: {userAgent: {replace: {"HeadlessChrome/": "Chrome/"}}}
`,
			want: &browser.Manifest{
				Name:             "chrome",
				Executable:       "/opt/chrome/chrome",
				Args:             []string{"--disable-blink-features=AutomationControlled"},
				Env:              map[string]string{"TZ": "UTC"},
				UserAgentReplace: map[string]string{"HeadlessChrome/": "Chrome/"},
			},
		},
		{
			name: "scripted browser",
			yaml: `
name: scripted
command: [python3, adapter.py]
settings: {headless: true, delay: 1.5}
`,
			want: &browser.Manifest{
				Name:     "scripted",
				Command:  []string{"python3", "adapter.py"},
				Settings: map[string]any{"headless": true, "delay": 1.5},

				Concurrency: 1,
			},
		},
		{
			name: "adapter that handles several pages",
			yaml: "name: scripted\ncommand: [adapter]\nconcurrency: 4\n",
			want: &browser.Manifest{Name: "scripted", Command: []string{"adapter"}, Concurrency: 4},
		},
		{name: "concurrency of zero", yaml: "name: x\ncommand: [adapter]\nconcurrency: 0\n", wantField: "concurrency"},
		{name: "concurrency not a number", yaml: "name: x\ncommand: [adapter]\nconcurrency: many\n", wantField: "concurrency"},
		{name: "concurrency without command", yaml: "name: x\nconcurrency: 2\n", wantField: "concurrency"},
		{name: "settings with numeric keys", yaml: "name: x\ncommand: [adapter]\nsettings: {sizes: {1: a}}\n", wantField: "settings"},
		{name: "settings with numeric keys inside a list", yaml: "name: x\ncommand: [adapter]\nsettings: {sizes: [{1: a}]}\n", wantField: "settings"},
		{name: "settings with an infinite number", yaml: "name: x\ncommand: [adapter]\nsettings: {delay: .inf}\n", wantField: "settings"},
		{name: "missing name", yaml: "args: [--mute-audio]\n", wantField: "name"},
		{name: "name with capitals", yaml: "name: Chrome\n", wantField: "name"},
		{name: "name off", yaml: "name: off\n", wantField: "name"},
		{name: "empty executable", yaml: "name: x\nexecutable: \"\"\n", wantField: "executable"},
		{name: "replacing an empty text", yaml: "name: x\ncdp: {userAgent: {replace: {\"\": a}}}\n", wantField: "cdp.userAgent.replace"},
		{name: "unknown key", yaml: "name: chrome\nprotocol: cdp\n", wantField: "protocol"},
		{name: "headless is not configurable", yaml: "name: chrome\nheadless: false\n", wantField: "headless"},
		{name: "arg without dashes", yaml: "name: chrome\nargs: [headless]\n", wantField: "args"},
		{name: "arg with only dashes", yaml: "name: chrome\nargs: [--]\n", wantField: "args"},
		{name: "arg without a flag name", yaml: "name: chrome\nargs: [--=1]\n", wantField: "args"},
		{name: "command with chromium args", yaml: "name: x\ncommand: [adapter]\nargs: [--foo]\n", wantField: "args"},
		{name: "command with executable", yaml: "name: x\ncommand: [adapter]\nexecutable: /bin/x\n", wantField: "executable"},
		{name: "empty command", yaml: "name: x\ncommand: []\n", wantField: "command"},
		{name: "blank command", yaml: "name: x\ncommand: [\"\"]\n", wantField: "command"},
		{name: "settings without command", yaml: "name: x\nsettings: {a: 1}\n", wantField: "settings"},
		{name: "env value not a string", yaml: "name: x\nenv: {PORT: 9222}\n", wantField: "env.PORT"},
		{name: "unknown key under cdp", yaml: "name: x\ncdp: {stealth: true}\n", wantField: "cdp.stealth"},
		{name: "not a mapping", yaml: "- chrome\n", wantField: "$document"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := browser.Parse([]byte(tt.yaml))

			if tt.wantField != "" {
				var verr *browser.ValidationError
				if !errors.As(err, &verr) || verr.Field != tt.wantField {
					t.Fatalf("err %v, want a validation error on %q", err, tt.wantField)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
