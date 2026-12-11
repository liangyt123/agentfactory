package mcpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liangyt123/stepharbor/plugins/workflow"
)

func testSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{"type": "string"},
		},
		"required": []string{"query"},
		"additionalProperties": false,
	}
}

func TestMCPClientHTTPAndWorkflowRegistration(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	var calls atomic.Int64
	handler := func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		var args map[string]string
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil || args["query"] == "" {
			return &mcp.CallToolResult{IsError: true}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "answer: " + args["query"]}}}, nil
	}
	server.AddTool(&mcp.Tool{
		Name: "lookup", Description: "Read-only lookup", InputSchema: testSchema(),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, handler)
	server.AddTool(&mcp.Tool{
		Name: "mutate", Description: "Mutating tool", InputSchema: testSchema(),
	}, handler)

	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := Connect(ctx, Config{
		Name: "fixture", Revision: "fixture-v1", Transport: TransportHTTP,
		Endpoint: httpServer.URL, Token: "fixture-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	tools := client.Tools()
	if len(tools) != 2 || tools[0].Name != "lookup" || !tools[0].ReadOnly {
		t.Fatalf("unexpected discovered tools: %+v", tools)
	}
	result, err := client.Call(ctx, "lookup", json.RawMessage(`{"query":"step harbor"}`))
	if err != nil || !json.Valid(result) || calls.Load() != 1 {
		t.Fatalf("tool call failed: %s %v calls=%d", result, err, calls.Load())
	}

	registry := workflow.NewRegistry()
	if err := client.RegisterWorkflowCapability(registry, WorkflowBinding{
		Capability: "external.lookup", Tool: "lookup",
	}); err != nil {
		t.Fatal(err)
	}
	if got := registry.Descriptors(); len(got) != 1 || got[0].Name != "external.lookup" || got[0].Version == "" {
		t.Fatalf("workflow capability was not registered: %+v", got)
	}
	if err := client.RegisterWorkflowCapability(registry, WorkflowBinding{
		Capability: "external.mutate", Tool: "mutate",
	}); err == nil {
		t.Fatal("mutating tool was registered as a retryable workflow capability")
	}
}

func TestMCPClientRejectsUnsafeConfigurationAndArguments(t *testing.T) {
	for _, cfg := range []Config{
		{Name: "bad", Transport: TransportHTTP, Endpoint: "http://example.org/mcp", Token: "token"},
		{Name: "bad", Transport: TransportHTTP, Endpoint: "http://localhost:8790/mcp"},
		{Name: "bad", Transport: TransportHTTP, Endpoint: "https://user:pass@example.org/mcp", Token: "token"},
		{Name: "bad", Transport: TransportHTTP, Endpoint: "https://example.org/mcp?token=x", Token: "token"},
		{Name: "bad", Transport: TransportStdio, Command: "python"},
	} {
		if _, err := normalizeConfig(cfg); err == nil {
			t.Fatalf("unsafe configuration accepted: %+v", cfg)
		}
	}

	schema, _ := json.Marshal(testSchema())
	for _, raw := range []string{
		`null`,
		`{"query":3}`,
		`{"query":"ok","extra":true}`,
		`{"query":"ok"} {"query":"again"}`,
		`{}`,
	} {
		if err := ValidateArguments(schema, json.RawMessage(raw)); err == nil {
			t.Fatalf("invalid arguments accepted: %s", raw)
		}
	}
	if err := ValidateArguments(schema, json.RawMessage(`{"query":"ok"}`)); err != nil {
		t.Fatal(err)
	}
}

func init() {
	if os.Getenv("MCPCLIENT_STDIO_HELPER") != "1" {
		return
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "stdio-fixture", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{
		Name: "lookup", InputSchema: testSchema(),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]string
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return &mcp.CallToolResult{IsError: true}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: args["query"]}}}, nil
	})
	_ = server.Run(context.Background(), &mcp.StdioTransport{MaxLineLength: 1 << 20})
	os.Exit(0)
}

func TestMCPClientStdioTransport(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := Connect(ctx, Config{
		Name: "stdio-fixture", Revision: "fixture-v1", Transport: TransportStdio,
		Command: executable, Env: map[string]string{"MCPCLIENT_STDIO_HELPER": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.Call(ctx, "lookup", json.RawMessage(`{"query":"stdio works"}`))
	if err != nil || !json.Valid(result) {
		t.Fatalf("stdio tool call failed: %s %v", result, err)
	}
}
