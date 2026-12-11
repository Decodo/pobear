package mcpserver

import (
	"context"
	"fmt"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/services/cli/internal/command"
)

const help = `Run an MCP server on stdin/stdout, so an AI agent can call pobear as a tool.

Usage:
  pobear mcp

An MCP client starts this command itself; it isn't run by hand. For example:
  claude mcp add pobear -- pobear mcp
`

type Command struct {
	Jobs    *command.Jobs
	Version string
}

func (c *Command) Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, help)
		return exitcode.Success
	}
	if len(args) > 0 {
		fmt.Fprintf(stderr, "pobear: mcp takes no arguments, got %q\n", args[0])
		return exitcode.UsageError
	}

	transport := &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}}
	if err := NewServer(c.Jobs, c.Version).Run(ctx, transport); err != nil {
		fmt.Fprintf(stderr, "pobear: %v\n", err)
		return exitcode.Fatal
	}
	return exitcode.Success
}

func (*Command) Summary() string { return "Run an MCP server on stdio, for AI agents" }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
