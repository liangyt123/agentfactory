package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/service/wire"
)

func TestConfigValidationRequiresLoopbackAndPinnedAllowlist(t *testing.T) {
	cfg := config{
		Listen: "0.0.0.0:8787", ServiceTokenEnv: "AF_SERVICE_TOKEN",
		Storage: storageConfig{Kind: "memory"},
		Servers: []serverConfig{{Name: "fixture", Revision: "v1", Transport: "http", Endpoint: "http://127.0.0.1:8790/mcp"}},
		Tools:   []toolConfig{{Server: "fixture", Name: "lookup", Capability: "external.lookup"}},
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("public listen address accepted")
	}
	cfg.Listen = "127.0.0.1:8787"
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	cfg.Tools[0].Capability = "External.Lookup"
	if err := cfg.validate(); err == nil {
		t.Fatal("invalid capability name accepted")
	}
}

func TestAgentFactoryStepHarborMCPServiceEndToEnd(t *testing.T) {
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	var active, maximum atomic.Int64
	schema := map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"query": map[string]any{"type": "string"}},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
	mcpServer.AddTool(&mcp.Tool{
		Name: "lookup", Description: "Look up a test value", InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPointer(false)},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		current := active.Add(1)
		for {
			previous := maximum.Load()
			if current <= previous || maximum.CompareAndSwap(previous, current) {
				break
			}
		}
		defer active.Add(-1)
		select {
		case <-time.After(150 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		var args map[string]string
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return &mcp.CallToolResult{IsError: true}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found " + args["query"]}}}, nil
	})
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return mcpServer },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	external := httptest.NewServer(mcpHandler)
	defer external.Close()

	cfg := config{
		Listen: "127.0.0.1:8787", ServiceTokenEnv: "AF_SERVICE_TOKEN",
		Storage: storageConfig{Kind: "memory"}, MaxNodes: 10, MaxParallel: 2,
		Servers: []serverConfig{{
			Name: "fixture", Revision: "fixture-commit-1", Transport: "http", Endpoint: external.URL,
		}},
		Tools: []toolConfig{{
			Server: "fixture", Name: "lookup", Capability: "external.lookup",
		}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const token = "0123456789abcdef0123456789abcdef"
	rt, err := buildRuntime(ctx, cfg, token, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	unauthorized := httptest.NewRecorder()
	rt.handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, "/v1/call", strings.NewReader(`{"operation":"list"}`)))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized request status = %d", unauthorized.Code)
	}

	response := rt.registry.Call(ctx, wire.Request{Operation: "describe", Capability: "agentfactory-workflow"})
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	descriptor, ok := response.Data.(wire.Descriptor)
	if !ok {
		t.Fatalf("unexpected descriptor type %T", response.Data)
	}
	var extension struct {
		Capabilities []workflow.CapabilityDescriptor `json:"x-step-harbor-capabilities"`
	}
	if err := json.Unmarshal(descriptor.InputSchema, &extension); err != nil || len(extension.Capabilities) != 1 {
		t.Fatalf("capability schema missing: %s %v", descriptor.InputSchema, err)
	}
	capability := extension.Capabilities[0]
	if capability.Name != "external.lookup" || capability.Version == "" {
		t.Fatalf("unexpected capability descriptor: %+v", capability)
	}

	invocation, err := json.Marshal(workflow.Invocation{
		WorkflowID: "test-workflow", WorkflowVersion: "1",
		WorkflowDigest: strings.Repeat("a", 64),
		Capability:     capability.Name, CapabilityVersion: capability.Version,
		Input: json.RawMessage(`{"query":"agentfactory"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	secondInvocation, err := json.Marshal(workflow.Invocation{
		WorkflowID: "test-workflow", WorkflowVersion: "1", WorkflowDigest: strings.Repeat("a", 64),
		Capability: capability.Name, CapabilityVersion: capability.Version,
		Input: json.RawMessage(`{"query":"agentfactory-2"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	submitted := rt.registry.Call(ctx, wire.Request{
		Operation: "submit", Capability: "agentfactory-workflow", RunID: "mcp-run-1",
		Nodes: []wire.Node{{ID: "lookup-1", Input: invocation}, {ID: "lookup-2", Input: secondInvocation}},
	})
	if submitted.Error != nil {
		t.Fatal(submitted.Error)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		status := rt.registry.Call(ctx, wire.Request{
			Operation: "status", Capability: "agentfactory-workflow", RunID: "mcp-run-1",
		})
		if status.Error != nil {
			t.Fatal(status.Error)
		}
		data, ok := status.Data.(map[string]any)
		if !ok {
			t.Fatalf("unexpected status data %T", status.Data)
		}
		if done, _ := data["done"].(bool); done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("StepHarbor DAG did not complete")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if maximum.Load() < 2 {
		t.Fatalf("configured max_parallel=2 did not run two MCP nodes concurrently: max=%d", maximum.Load())
	}
	result := rt.registry.Call(ctx, wire.Request{
		Operation: "result", Capability: "agentfactory-workflow", RunID: "mcp-run-1",
	})
	if result.Error != nil {
		t.Fatal(result.Error)
	}
	raw, err := json.Marshal(result.Data)
	if err != nil || !strings.Contains(string(raw), "found agentfactory") {
		t.Fatalf("MCP result did not reach StepHarbor DAG output: %s %v", raw, err)
	}
}

func boolPointer(value bool) *bool { return &value }
