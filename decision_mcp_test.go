package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDecisionStdioFixture(t *testing.T) {
	if os.Args[len(os.Args)-1] != "fixture" {
		t.Skip()
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	no := false
	s.AddTool(&mcp.Tool{Name: "review", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &no, DestructiveHint: &no}, InputSchema: json.RawMessage(`{"type":"object","properties":{"request_path":{"type":"string"},"request_sha256":{"type":"string"}},"required":["request_path","request_sha256"]}`)}, func(_ context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]string
		if err := json.Unmarshal(r.Params.Arguments, &args); err != nil {
			return nil, err
		}
		raw, err := readDecision(args["request_path"])
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{StructuredContent: decisionResponse{"agentfactory.external-decision-response/v1", digest(raw), "fixture", json.RawMessage(`{"ok":true}`)}}, nil
	})
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}
func TestDecisionStdio(t *testing.T) {
	root := t.TempDir()
	p, _ := newDecisionProvider("external", 5*time.Second)
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config")
	if err := writeDecision(path, map[string]any{"Command": os.Args[0], "Args": []string{"-test.run=^TestDecisionStdioFixture$", "fixture"}, "Revision": "1", "Parallel": 1, "Tool": "review"}); err != nil {
		t.Fatal(err)
	}
	closeClient, err := connectDecisionBridge(context.Background(), path, p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	got, err := externalDecision(context.Background(), p, "test", "prompt", func(map[string]bool) error { return nil })
	if err != nil || !got["ok"] {
		t.Fatal(got, err)
	}
}
func TestDecisionAmbiguousDispatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	if err := writeDecision(path, "input"); err != nil {
		t.Fatal(err)
	}
	raw, _ := readDecision(path)
	calls := 0
	b := decisionBridge{slots: make(chan struct{}, 1), review: func(ctx context.Context, _, _ string) (json.RawMessage, error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	if b.dispatch(context.Background(), path, digest(raw), []decisionAttachment{{Type: "audio/wav"}}) == nil {
		t.Fatal("audio accepted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if !errors.Is(b.dispatch(ctx, path, digest(raw), nil), context.DeadlineExceeded) {
		t.Fatal("deadline")
	}
	if b.dispatch(context.Background(), path, digest(raw), nil) == nil || calls != 1 {
		t.Fatal("ambiguous call replayed")
	}
	b.slots <- struct{}{}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if !errors.Is(b.dispatch(ctx, path, digest(raw), nil), context.Canceled) {
		t.Fatal("queue cancellation")
	}
}
