package command

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
)

type Telemetry struct {
	Recorder *telemetry.Recorder
}

func (t *Telemetry) Run(_ context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	code := exitcode.Success

	cmd := &cobra.Command{
		Use:   "telemetry <status|on|off>",
		Short: t.Summary(),
		Long: "Usage stats are off until you turn them on.\n\n" + telemetry.Notice + "\n\n" +
			telemetry.EnvVar + "=on|off overrides the saved setting, and " + telemetry.DoNotTrack + "=1 always turns telemetry off.",
		Args: requireExactlyOne("telemetry requires status, on or off"),
		RunE: func(_ *cobra.Command, cmdArgs []string) error {
			if cmdArgs[0] == "ask" {
				t.Recorder.AskOnce(stdin, stdout, stderr)
				return nil
			}
			if cerr := t.run(cmdArgs[0], stdout); cerr != nil {
				return cerr
			}
			return nil
		},
	}

	return runCobraCommand(cmd, args, stdin, stdout, stderr, &code)
}

func (t *Telemetry) run(action string, stdout io.Writer) *cliError {
	switch action {
	case "status":
	case "on", "off":
		if err := t.Recorder.Consent.Save(action == "on"); err != nil {
			return newCLIError(exitcode.Fatal, "couldn't save the telemetry setting: %v; to turn telemetry off anyway, set %s=1", err, telemetry.DoNotTrack)
		}
	default:
		return newCLIError(exitcode.UsageError, "telemetry takes status, on or off, got %q", action)
	}

	state := t.Recorder.Consent.State()
	current := "off"
	if state.Enabled {
		current = "on"
	}
	canSend := t.Recorder.Destination.Key != ""
	switch {
	case action == "status":
	case !canSend:
		fmt.Fprintf(stdout, "saved as %s\n", action)
	case action != current:
		fmt.Fprintf(stdout, "saved as %s, but another setting wins\n", action)
	}
	if canSend {
		fmt.Fprintf(stdout, "telemetry: %s (%s)\n", current, state.Reason)
	} else {
		fmt.Fprintln(stdout, "telemetry: off (this build has no PostHog key)")
	}
	if id, ok := t.Recorder.Consent.InstallID(); ok && action == "status" {
		fmt.Fprintf(stdout, "install ID: %s\n", id)
	}
	return nil
}

func (*Telemetry) Summary() string { return "Show or change whether usage stats are sent" }
