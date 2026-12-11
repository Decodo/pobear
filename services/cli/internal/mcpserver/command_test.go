package mcpserver_test

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
)

func TestCommandServesOverStdinStdoutAndExitsOnEOF(t *testing.T) {
	serverIn, clientOut := io.Pipe()
	clientIn, serverOut := io.Pipe()
	cmd := &mcpserver.Command{Jobs: &command.Jobs{}, Version: "1.2.3"}

	var stderr bytes.Buffer
	code := make(chan int, 1)
	go func() {
		code <- cmd.Run(t.Context(), nil, serverIn, serverOut, &stderr)
		_ = serverOut.Close()
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.IOTransport{Reader: clientIn, Writer: clientOut}, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	if info := session.InitializeResult().ServerInfo; info.Name != "pobear" || info.Version != "1.2.3" {
		t.Errorf("ServerInfo = %+v, want pobear 1.2.3", info)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("client close: %v", err)
	}

	select {
	case got := <-code:
		if got != exitcode.Success {
			t.Errorf("exit code = %d, want %d (stderr: %q)", got, exitcode.Success, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pobear mcp still running 5s after the client closed stdin")
	}
}

func TestCommandArgs(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"help", []string{"--help"}, exitcode.Success, "pobear mcp", ""},
		{"short help", []string{"-h"}, exitcode.Success, "pobear mcp", ""},
		{"unexpected argument", []string{"scrape"}, exitcode.UsageError, "", `mcp takes no arguments, got "scrape"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &mcpserver.Command{Jobs: &command.Jobs{}}
			var stdout, stderr bytes.Buffer
			got := cmd.Run(t.Context(), tt.args, strings.NewReader(""), &stdout, &stderr)
			if got != tt.wantCode {
				t.Errorf("exit code = %d, want %d", got, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}
