package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
)

func NewServer(jobs *command.Jobs, version string, recorder *telemetry.Recorder) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "pobear", Version: version}, nil)
	mcp.AddTool(server, scrapeTool, scrapeHandler(jobs))
	mcp.AddTool(server, crawlTool, crawlHandler(jobs))
	server.AddReceivingMiddleware(countToolCalls(recorder))
	return server
}

func countToolCalls(recorder *telemetry.Recorder) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok || call.Params == nil || (call.Params.Name != scrapeTool.Name && call.Params.Name != crawlTool.Name) {
				return next(ctx, method, req)
			}
			ctx, run := recorder.Begin(ctx)
			res, err := next(ctx, method, req)
			failure := err
			if toolRes, ok := res.(*mcp.CallToolResult); ok && toolRes != nil && err == nil {
				failure = toolRes.GetError()
			}
			run.End(command.ExitCode(failure))
			return res, err
		}
	}
}
