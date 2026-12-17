package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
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
		{"acp", map[string]any{"Transport": "acp", "Parallel": 2, "ACP": map[string]any{"Command": os.Args[0], "Args": []string{"-test.run=^TestACPDecisionFixture$", "acp-decision-fixture"}, "Revision": "fixture"}}, true},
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
			preamble, request, ok := strings.Cut(m.Params.Prompt[0].Text, "\nTASK AND ATTACHMENT MANIFEST:\n")
			if !ok || !json.Valid([]byte(request)) || !strings.Contains(preamble, digest([]byte(request))) {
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

func TestACPBatchBudget(t *testing.T) {
	p := &decisionProvider{bridge: &decisionBridge{text: func(context.Context, string, string) (json.RawMessage, error) {
		t.Fatal("unexpected dispatch")
		return nil, nil
	}}}
	for _, tc := range []struct{ first, total, bytes, want int }{{0, 52, 100, 12}, {48, 52, 100, 52}, {12, 52, 49 << 10, 18}} {
		end, _, err := captionBatch(p, tc.first, tc.total, 6, func(end int) ([]byte, error) {
			if end-tc.first > 6 {
				return make([]byte, tc.bytes), nil
			}
			return []byte("[]"), nil
		})
		if err != nil || end != tc.want {
			t.Fatalf("case %+v: end=%d err=%v", tc, end, err)
		}
	}
	p.bridge = nil
	end, _, err := captionBatch(p, 0, 52, 6, func(int) ([]byte, error) { return []byte("[]"), nil })
	if err != nil || end != 6 {
		t.Fatal("file mode batch changed")
	}
}

func TestACPLengthLimitDetection(t *testing.T) {
	for _, tc := range []struct {
		name, reason, payload string
		want                  bool
	}{
		{name: "ACP stop reason", reason: "max_tokens", want: true},
		{name: "embedded provider marker", payload: `{"$finish_reason":"length"}`, want: true},
		{name: "ordinary completion", reason: "end_turn", payload: `{"status":"ok"}`, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := acpOutputWasLengthLimited(tc.reason) || acpPayloadWasLengthLimited(tc.payload); got != tc.want {
				t.Fatalf("length detection = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestExtractACPEnvelopeWithTransportSuffix(t *testing.T) {
	hash := strings.Repeat("a", 64)
	valid := `{"schema":"agentfactory.external-decision-response/v1","request_sha256":"` + hash + `","reviewer":"ACP","result":{"value":"brace } and escaped quote \\\" ok"}}`
	got := extractACPEnvelope([]byte(valid+"</textarea>"), hash)
	if string(got) != valid {
		t.Fatalf("complete envelope with transport suffix was not isolated: %s", got)
	}
	if got := extractACPEnvelope([]byte(valid+"</textarea>"), strings.Repeat("b", 64)); got != nil {
		t.Fatal("accepted envelope for a different request")
	}
	if got := extractACPEnvelope([]byte(strings.TrimSuffix(valid, "}")+"</textarea>"), hash); got != nil {
		t.Fatal("accepted incomplete envelope")
	}
}

// Fixture returns malformed JSON first and a valid response on a later turn.
// The rejected bytes must remain available for diagnosing the repair.
func TestACPJSONRepairFixture(t *testing.T) {
	mode := os.Args[len(os.Args)-1]
	if mode != "acp-json-repair-fixture" && mode != "acp-wrong-hash-fixture" && mode != "acp-wrong-hash-flat-fixture" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	var hash string
	turns := 0
	for scanner.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			os.Exit(2)
		}
		var out any
		switch m.Method {
		case "initialize":
			out = map[string]any{"protocolVersion": 1, "authMethods": []any{}, "agentCapabilities": map[string]any{}}
		case "session/new":
			out = map[string]any{"sessionId": "json-repair"}
		case "session/prompt":
			turns++
			if turns == 1 {
				if !strings.Contains(m.Params.Prompt[0].Text, "agentfactory.go-output-shape/v1") {
					os.Exit(6)
				}
				re := regexp.MustCompile(`request_sha256":"([0-9a-f]{64})"`)
				match := re.FindStringSubmatch(m.Params.Prompt[0].Text)
				if len(match) != 2 {
					os.Exit(3)
				}
				hash = match[1]
			}
			text := `{"schema":"agentfactory.external-decision-response/v1","request_sha256":"` + hash + `","reviewer":"fixture","result":{"ok":true}}`
			if turns == 1 {
				switch mode {
				case "acp-json-repair-fixture":
					text = text[:len(text)-1]
				case "acp-wrong-hash-fixture":
					text = strings.Replace(text, hash, strings.Repeat("f", 64), 1)
				case "acp-wrong-hash-flat-fixture":
					text = strings.Replace(text, hash, strings.Repeat("f", 64), 1)
					text = strings.Replace(text, `"result":{"ok":true}}`, `"ok":true}`, 1)
				}
			}
			if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "json-repair", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}}}); err != nil {
				os.Exit(4)
			}
			out = map[string]any{"stopReason": "end_turn"}
		default:
			continue
		}
		if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": out}); err != nil {
			os.Exit(5)
		}
	}
	os.Exit(0)
}

func TestACPJSONRepairIsBoundAndRecorded(t *testing.T) {
	root := t.TempDir()
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.bind(root); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "config.json")
	if err = writeDecision(config, map[string]any{"Transport": "acp", "Parallel": 1, "ACP": map[string]any{"Command": os.Args[0], "Revision": "fixture", "Args": []string{"-test.run=^TestACPJSONRepairFixture$", "acp-json-repair-fixture"}}}); err != nil {
		t.Fatal(err)
	}
	closeBridge, err := connectDecisionBridge(context.Background(), config, p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBridge()
	ctx, closeStage := p.textStage(context.Background())
	defer closeStage()
	result, err := externalDecision(ctx, p, "test", "return JSON", func(x map[string]bool) error {
		if !x["ok"] {
			return errors.New("not ok")
		}
		return nil
	})
	if err != nil || !result["ok"] {
		t.Fatal(result, err)
	}
	if _, err = os.Stat(filepath.Join(p.root, "000001-test", "acp-invalid-json.json")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(p.root, "000001-test", "accepted.json")); err != nil {
		t.Fatal(err)
	}
}

func TestACPTaskResultNormalizerWrapsOnlyDeclaredFields(t *testing.T) {
	request := decisionRequest{OutputSpecification: &decisionOutputSpecification{Shape: json.RawMessage(`{"type":"object","properties":{"items":{"type":"array"}}}`)}}
	hash := strings.Repeat("a", 64)
	raw := []byte(`{"schema":"agentfactory.external-decision-response/v1","request_sha256":"` + hash + `","reviewer":"ACP","items":[]}`)
	wrapped := normalizeACPTaskResult(raw, request, hash)
	if len(wrapped) == 0 {
		t.Fatal("expected task result to be wrapped")
	}
	var got decisionResponse
	if err := decodeDecision(wrapped, &got); err != nil || got.RequestSHA256 != hash || string(got.Result) != `{"items":[]}` {
		t.Fatalf("unexpected normalized envelope: %+v err=%v", got, err)
	}
	unknown := []byte(strings.Replace(string(raw), `"items":[]`, `"other":[]`, 1))
	if normalizeACPTaskResult(unknown, request, hash) != nil {
		t.Fatal("wrapped undeclared root result field")
	}
}

func TestACPWrongRequestHashDoesNotRetry(t *testing.T) {
	for _, mode := range []string{"acp-wrong-hash-fixture", "acp-wrong-hash-flat-fixture"} {
		t.Run(mode, func(t *testing.T) {
			p, err := newDecisionProvider("external", 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.bind(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(t.TempDir(), "config.json")
			if err := writeDecision(cfg, map[string]any{"Transport": "acp", "Parallel": 1, "ACP": map[string]any{
				"Command": os.Args[0], "Revision": "fixture", "Args": []string{"-test.run=^TestACPJSONRepairFixture$", mode},
			}}); err != nil {
				t.Fatal(err)
			}
			closeBridge, err := connectDecisionBridge(context.Background(), cfg, p)
			if err != nil {
				t.Fatal(err)
			}
			defer closeBridge()
			ctx, closeStage := p.textStage(context.Background())
			defer closeStage()
			type result struct {
				OK bool `json:"ok"`
			}
			_, err = externalDecision(ctx, p, "test", "return JSON", func(result) error {
				t.Error("unbound result reached domain validation")
				return nil
			})
			if err == nil {
				t.Fatal("wrong-hash result was retried instead of rejected")
			}
			dir := filepath.Join(p.root, "000001-test")
			if _, err := os.Stat(filepath.Join(dir, "acp-envelope-rejected.json")); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"acp-identity-correction.json", "acp-json-correction.json", "response.json", "accepted.json"} {
				if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("%s unexpectedly exists: %v", name, err)
				}
			}
		})
	}
}
