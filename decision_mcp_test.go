package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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

func TestMCPMixedMediaRequiresExplicitCapability(t *testing.T) {
	media := []decisionMedia{
		{Type: "image/jpeg", Role: "ordered frame sheet", Bytes: []byte("frame")},
		{Type: "audio/wav", Role: "synchronized audio", Bytes: []byte("audio")},
	}
	for _, tc := range []struct {
		name  string
		mixed bool
	}{{"audio tool only", false}, {"authorized mixed reviewer", true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			p, err := newDecisionProvider("external", 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.bind(root); err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(root, "config.json")
			if err := writeDecision(cfg, map[string]any{
				"Command": os.Args[0], "Revision": "fixture", "Parallel": 1,
				"Args": []string{"-test.run=^TestDecisionStdioFixture$", "fixture"},
				"Tool": "review", "AudioTool": "review", "SupportsMixedMedia": tc.mixed,
			}); err != nil {
				t.Fatal(err)
			}
			closeClient, err := connectDecisionBridge(context.Background(), cfg, p)
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			if !p.bridge.supportsAttachment("image/jpeg") || !p.bridge.supportsAttachment("audio/wav") {
				t.Fatal("configured reviewers do not expose their individual modalities")
			}
			got, err := externalMediaDecision(context.Background(), p, "motion-review", "inspect the supplied evidence", media, func(result map[string]bool) error {
				if !result["ok"] {
					return errors.New("missing reviewer result")
				}
				return nil
			})
			accepted := filepath.Join(p.root, "000001-motion-review", "accepted.json")
			if tc.mixed {
				if err != nil || !got["ok"] {
					t.Fatalf("mixed review did not pass: %v %v", got, err)
				}
				if _, err := os.Stat(accepted); err != nil {
					t.Fatal(err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "no authorized mixed-media reviewer") {
					t.Fatalf("unexpected mixed review result: %v %v", got, err)
				}
				if _, err := os.Lstat(filepath.Dir(accepted)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unsupported request was staged: %v", err)
				}
			}
		})
	}
}
