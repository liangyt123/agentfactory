package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestACPBridgeConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		ok     bool
	}{
		{"acp", map[string]any{"Transport": "acp", "Parallel": 2, "ACP": map[string]any{"Command": os.Args[0], "Revision": "fixture"}}, true},
		{"missing ACP", map[string]any{"Transport": "acp", "Parallel": 1}, false},
		{"relative command", map[string]any{"Transport": "acp", "Parallel": 1, "ACP": map[string]any{"Command": "agent", "Revision": "fixture"}}, false},
		{"mixed fields", map[string]any{"Transport": "acp", "Parallel": 1, "Tool": "review", "ACP": map[string]any{"Command": os.Args[0], "Revision": "fixture"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := newDecisionProvider("external", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "config.json")
			if err := writeDecision(path, tc.config); err != nil {
				t.Fatal(err)
			}
			closeBridge, err := connectDecisionBridge(context.Background(), path, p)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected config result: %v", err)
			}
			if tc.ok {
				defer closeBridge()
				if p.bridge == nil || p.bridge.review == nil || p.bridge.audio == nil || cap(p.bridge.slots) != 2 {
					t.Fatal("ACP routes not registered")
				}
			} else if p.bridge != nil {
				t.Fatal("invalid config installed a bridge")
			}
		})
	}
}

func TestACPDecisionMedia(t *testing.T) {
	dir := t.TempDir()
	media, err := stageDecisionMedia(dir, []decisionMedia{{Type: "image/jpeg", Role: "source", Bytes: []byte("evidence")}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadACPDecisionMedia(dir, media)
	if err != nil || len(got) != 1 || string(got[0].Bytes) != "evidence" {
		t.Fatalf("unexpected media: %+v %v", got, err)
	}
	bad := media[0]
	bad.Name = "../private.jpg"
	if _, err := loadACPDecisionMedia(dir, []decisionAttachment{bad}); err == nil {
		t.Fatal("accepted path traversal")
	}
	bad = media[0]
	bad.Type = "video/mp4"
	if _, err := loadACPDecisionMedia(dir, []decisionAttachment{bad}); err == nil {
		t.Fatal("accepted unsupported video")
	}
	if err := os.WriteFile(filepath.Join(dir, media[0].Name), []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadACPDecisionMedia(dir, media); err == nil {
		t.Fatal("accepted changed attachment")
	}
}

func TestHybridDecisionRouting(t *testing.T) {
	var selected string
	call := func(name string) func(context.Context, string, string) (json.RawMessage, error) {
		return func(context.Context, string, string) (json.RawMessage, error) {
			selected = name
			return json.RawMessage(`{"ok":true}`), nil
		}
	}
	b := &decisionBridge{slots: make(chan struct{}, 1), text: call("acp"), review: call("mcp"), audio: call("audio")}
	for _, tc := range []struct{ media, want string }{{"", "acp"}, {"image/jpeg", "mcp"}, {"audio/wav", "audio"}, {"video/mp4", "mcp"}} {
		dir := t.TempDir()
		path := filepath.Join(dir, "request.json")
		var attachments []decisionAttachment
		if tc.media != "" {
			var err error
			attachments, err = stageDecisionMedia(dir, []decisionMedia{{Type: tc.media, Role: "source", Bytes: []byte{1}}})
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := writeDecision(path, "request"); err != nil {
			t.Fatal(err)
		}
		raw, err := readDecision(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.dispatch(context.Background(), path, digest(raw), attachments); err != nil || selected != tc.want {
			t.Fatalf("route %q: got %q, want %q: %v", tc.media, selected, tc.want, err)
		}
	}
}

// A fake ACP peer verifies the actual provider handoff, not media quality.
func TestACPDecisionFixture(t *testing.T) {
	if os.Args[len(os.Args)-1] != "acp-decision-fixture" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Prompt []struct {
					Type string `json:"type"`
					Text string `json:"text"`
					Data string `json:"data"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			os.Exit(2)
		}
		var result any
		switch m.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": 1, "authMethods": []any{}, "agentCapabilities": map[string]any{"promptCapabilities": map[string]bool{"audio": true}}}
		case "session/new":
			result = map[string]any{"sessionId": "review"}
		case "session/prompt":
			if len(m.Params.Prompt) != 3 || m.Params.Prompt[2].Type != "audio" || m.Params.Prompt[2].Data != base64.StdEncoding.EncodeToString([]byte("evidence")) {
				os.Exit(2)
			}
			_, request, ok := strings.Cut(m.Params.Prompt[0].Text, "\nRequest:\n")
			if !ok {
				os.Exit(2)
			}
			response, err := json.Marshal(decisionResponse{"agentfactory.external-decision-response/v1", digest([]byte(request)), "fixture", json.RawMessage(`{"ok":true}`)})
			if err != nil {
				os.Exit(2)
			}
			if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "review", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": string(response)}}}}); err != nil {
				os.Exit(2)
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

func TestACPExternalDecision(t *testing.T) {
	root := t.TempDir()
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "config.json")
	if err := writeDecision(config, map[string]any{"Transport": "acp", "Parallel": 1, "ACP": map[string]any{"Command": os.Args[0], "Revision": "fixture", "Args": []string{"-test.run=^TestACPDecisionFixture$", "acp-decision-fixture"}}}); err != nil {
		t.Fatal(err)
	}
	closeBridge, err := connectDecisionBridge(context.Background(), config, p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBridge()
	got, err := externalMediaDecision(context.Background(), p, "test", "review audio", []decisionMedia{{Type: "audio/wav", Role: "source", Bytes: []byte("evidence")}}, func(result map[string]bool) error {
		if !result["ok"] {
			return errors.New("fixture decision rejected")
		}
		return nil
	})
	if err != nil || !got["ok"] || p.pending.Load() != 0 {
		t.Fatalf("unexpected handoff: %v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(p.root, "000001-test", "accepted.json")); err != nil {
		t.Fatal(err)
	}
}
