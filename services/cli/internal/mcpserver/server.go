package mcpserver

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/services/cli/internal/command"
)

func NewServer(jobs *command.Jobs, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "pobear", Version: version}, nil)
	mcp.AddTool(server, scrapeTool, scrapeHandler(jobs))
	mcp.AddTool(server, crawlTool, crawlHandler(jobs))
	return server
}
