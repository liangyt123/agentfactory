package acpreview

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Independent JSON-RPC fixture rather than a second SDK implementation.
func TestAgentFixture(t *testing.T) {
	mode := os.Args[len(os.Args)-1]
	if mode != "acp-fixture" && mode != "acp-hang" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			os.Exit(2)
		}
		var result any
		switch m.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": 1, "authMethods": []any{}, "agentCapabilities": map[string]any{}}
		case "session/new":
			result = map[string]any{"sessionId": "review"}
		case "session/prompt":
			if mode == "acp-hang" {
				time.Sleep(time.Hour)
			}
			for _, chunk := range []struct{ session, text string }{{"other", "ignored"}, {"review", "hel"}, {"review", "lo"}} {
				if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": chunk.session, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": chunk.text}},
				}}); err != nil {
					os.Exit(2)
				}
			}
			result = map[string]any{"stopReason": "end_turn"}
		default:
			continue
		}
		if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result}); err != nil {
			os.Exit(2)
		}
	}
	os.Exit(0)
}

func TestSDKReview(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg := Config{Command: os.Args[0], Args: []string{"-test.run=^TestAgentFixture$", "acp-fixture"}}
	got, err := RunMedia(ctx, cfg, "review", nil)
	if err != nil || got.Text != "hello" || got.SessionID != "review" || got.StopReason != "end_turn" {
		t.Fatalf("unexpected result: %+v %v", got, err)
	}
	cfg.OutputLimit = 4
	if _, err := RunMedia(ctx, cfg, "review", nil); err == nil || !strings.Contains(err.Error(), "output exceeds limit") {
		t.Fatalf("expected bounded output failure, got %v", err)
	}
	if _, err := RunMedia(ctx, cfg, "review", []Attachment{{Role: "audio", Type: "audio/wav", Bytes: []byte{1}}}); err == nil || !strings.Contains(err.Error(), "advertise audio") {
		t.Fatalf("expected modality failure, got %v", err)
	}
}

func TestSDKReviewCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	cfg := Config{Command: os.Args[0], Args: []string{"-test.run=^TestAgentFixture$", "acp-hang"}}
	start := time.Now()
	if _, err := RunMedia(ctx, cfg, "review", nil); err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("cancel did not stop ACP promptly: %v", err)
	}
}

func TestStageReuseAndRotation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg := Config{Command: os.Args[0], Args: []string{"-test.run=^TestAgentFixture$", "acp-fixture"}}
	stage := NewStage(ctx, 2)
	defer stage.Close()
	var first *sessionRunner
	for i, turn := range []int{1, 2, 1} {
		call, stop := context.WithCancel(ctx)
		result, err := stage.Text(call, cfg, "review")
		stop()
		if err != nil || result.Text != "hello" || result.Turn != turn {
			t.Fatalf("call %d: %+v %v", i, result, err)
		}
		switch i {
		case 0:
			first = stage.runner
		case 1:
			if stage.runner != nil || first == nil || first.client.output.String() != "hello" {
				t.Fatal("rotation failed")
			}
		case 2:
			if stage.runner == first {
				t.Fatal("session leaked across rotation")
			}
		}
	}
}
