package mcpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
)

type fakeRunner struct {
	lines  []string
	result jobresult.Result
	kind   fault.Kind
	err    error
	calls  int
	spec   jobspec.Spec
}

func (r *fakeRunner) Run(_ context.Context, data []byte, _ jobspec.Mode) (jobresult.Result, fault.Kind, error) {
	r.calls++
	if err := yaml.Unmarshal(data, &r.spec); err != nil {
		return jobresult.Result{}, "", err
	}
	if r.err != nil {
		return jobresult.Result{}, r.kind, r.err
	}
	if len(r.lines) > 0 {
		out := strings.Join(r.lines, "\n") + "\n"
		if err := os.WriteFile(r.spec.Sink.Path, []byte(out), 0o600); err != nil {
			return jobresult.Result{}, "", err
		}
	}
	return r.result, "", nil
}

func connect(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(t.Context(), serverTransport, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestServerIdentifiesAsPobear(t *testing.T) {
	session := connect(t, mcpserver.NewServer(&command.Jobs{}, "1.2.3", nil))

	info := session.InitializeResult().ServerInfo
	if info.Name != "pobear" || info.Version != "1.2.3" {
		t.Errorf("ServerInfo = %+v, want pobear 1.2.3", info)
	}
}

func TestToolsAreListed(t *testing.T) {
	session := connect(t, mcpserver.NewServer(&command.Jobs{}, "dev", nil))

	res, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, name := range []string{"scrape", "crawl"} {
		i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == name })
		if i < 0 {
			t.Errorf("tools = %v, want %s", res.Tools, name)
			continue
		}
		schema, err := json.Marshal(res.Tools[i].InputSchema)
		if err != nil {
			t.Fatalf("marshal input schema: %v", err)
		}
		if !strings.Contains(string(schema), `"required":["url"]`) {
			t.Errorf("%s input schema = %s, want url required", name, schema)
		}
	}
}

func callTool(t *testing.T, runner *fakeRunner, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	session := connect(t, mcpserver.NewServer(&command.Jobs{Runner: runner}, "dev", nil))
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	return res
}

func structured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	var out T
	if res.IsError {
		t.Fatalf("tool error: %s", resultText(res))
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal structured content: %v", err)
	}
	return out
}

func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func jsonEqual[T any](a, b T) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func TestEachToolCallIsOneTelemetryRun(t *testing.T) {
	env := map[string]string{telemetry.EnvVar: "on", telemetry.DebugEnvVar: "1"}
	recorder := telemetry.NewRecorder(&telemetry.Consent{
		Path:   filepath.Join(t.TempDir(), "telemetry.json"),
		Getenv: func(name string) string { return env[name] },
	}, telemetry.Destination{})
	var out bytes.Buffer
	jobs := &command.Jobs{Runner: &fakeRunner{}}
	session := connect(t, mcpserver.NewServer(jobs, "dev", recorder.WithOut(&out)))

	for _, args := range []map[string]any{{"url": "https://a.test"}, {"url": "not-a-url"}, {"url": 5}, {}} {
		if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "scrape", Arguments: args}); err != nil {
			t.Fatalf("CallTool: %v", err)
		}
	}

	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "nope"}); err == nil {
		t.Error("an unknown tool was accepted")
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], `"outcome":"success"`) {
		t.Fatalf("printed %q, want one event per scrape call and the first one successful", lines)
	}
	for _, line := range lines[1:] {
		if !strings.Contains(line, `"outcome":"failed"`) {
			t.Errorf("printed %q, want a failed run", line)
		}
	}
}
