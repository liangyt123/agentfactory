package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPResearchConfiguration(t *testing.T) {
	for _, endpoint := range []string{"http://example.org/mcp", "http://localhost/mcp", "https://user:pass@example.org/mcp", "https://example.org/mcp?token=x", "https://example.org/mcp#x"} {
		cfg := mcpResearchConfig{endpoint, "token", "search", "query"}
		if _, err := cfg.validate(); err == nil {
			t.Fatalf("accepted endpoint %s", endpoint)
		}
	}
	cfg := mcpResearchConfig{"http://127.0.0.1:8790/mcp", "", "search", "query"}
	if _, err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestMCPResearchActualTransport(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	var calls atomic.Int64
	closedWorld := false
	schema := map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}, "required": []string{"query"}}
	for _, name := range []string{"search", "write"} {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: name == "search", OpenWorldHint: &closedWorld}}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			calls.Add(1)
			var args map[string]string
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil || len(args) != 1 || args["query"] != "fixture question" {
				return &mcp.CallToolResult{IsError: true}, nil
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "external candidate evidence"}}}, nil
		})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cfg := mcpResearchConfig{httpServer.URL, "test-token", "write", "query"}
	if _, _, err := connectResearch(ctx, cfg); err == nil || calls.Load() != 0 {
		t.Fatal("write tool was not rejected")
	}
	cfg.Tool = "search"
	query, closeSession, err := connectResearch(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSession()
	raw, err := query(ctx, "fixture question")
	if err != nil || !json.Valid(raw) || calls.Load() != 1 {
		t.Fatalf("MCP call failed: %s %v", raw, err)
	}
}
