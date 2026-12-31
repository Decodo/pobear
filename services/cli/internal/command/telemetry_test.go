package command_test

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
)

func TestTelemetryOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.json")
	tests := []struct {
		name string
		args string
		key  string
		env  map[string]string
		want string
	}{
		{
			name: "status before any answer", args: "telemetry status", key: "k",
			want: "telemetry: off (never turned on)\n",
		},
		{
			name: "another setting wins", args: "telemetry on", key: "k", env: map[string]string{telemetry.DoNotTrack: "1"},
			want: "saved as on, but another setting wins\ntelemetry: off (DO_NOT_TRACK is set)\n",
		},
		{
			name: "saved", args: "telemetry on", key: "k",
			want: "telemetry: on (saved in " + path + ")\n",
		},
		{
			name: "build without a key", args: "telemetry on",
			want: "saved as on\ntelemetry: off (this build has no PostHog key)\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			consent := &telemetry.Consent{Path: path, Getenv: func(name string) string { return tt.env[name] }}
			cmd := &command.Telemetry{Recorder: telemetry.NewRecorder(consent, telemetry.Destination{Key: tt.key})}

			var stdout, stderr bytes.Buffer
			if got := cmd.Run(context.Background(), cliArgs(tt.args), bytes.NewReader(nil), &stdout, &stderr); got != 0 {
				t.Fatalf("Run() = %d, want 0 (stderr %q)", got, stderr.String())
			}
			if stdout.String() != tt.want {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tt.want)
			}
		})
	}
}
