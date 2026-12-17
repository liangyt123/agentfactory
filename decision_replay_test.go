package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func replayFixture(t *testing.T, root, id, prompt, mode string, media []decisionMedia) string {
	t.Helper()
	dir := filepath.Join(root, "decisions", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	attachments, err := stageDecisionMedia(dir, media)
	if err != nil {
		t.Fatal(err)
	}
	request := decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: id, Purpose: "review", Prompt: prompt, Attachments: attachments}
	if err := writeDecision(filepath.Join(dir, "request.json"), request); err != nil {
		t.Fatal(err)
	}
	raw, err := readDecision(filepath.Join(dir, "request.json"))
	if err != nil {
		t.Fatal(err)
	}
	hash := digest(raw)
	if mode == "missing" || mode == "identity-rejected" {
		if err := writeDecision(filepath.Join(dir, "dispatch.json"), map[string]string{"request_sha256": hash}); err != nil {
			t.Fatal(err)
		}
		if mode == "identity-rejected" {
			if err := writeDecision(filepath.Join(dir, "acp-envelope-rejected.json"), map[string]any{
				"request_sha256": hash, "raw": `{"request_sha256":"different"}`,
				"error": "ACP decision response identity mismatch",
			}); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	response := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: "fixture", Result: json.RawMessage(`{"ok":true}`)}
	if mode == "wrong-hash" {
		response.RequestSHA256 = "wrong"
	}
	if err := writeDecision(filepath.Join(dir, "response.json"), response); err != nil {
		t.Fatal(err)
	}
	if mode == "unaccepted" || mode == "wrong-hash" {
		return dir
	}
	raw, err = readDecision(filepath.Join(dir, "response.json"))
	if err != nil {
		t.Fatal(err)
	}
	responseHash := digest(raw)
	if mode == "wrong-receipt" {
		responseHash = "wrong"
	}
	if err := writeDecision(filepath.Join(dir, "accepted.json"), map[string]string{"request_sha256": hash, "response_sha256": responseHash, "reviewer": "fixture", "scope": "validated response contract"}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDecisionReplayProvider(t *testing.T) {
	for _, mode := range []string{"accepted", "unaccepted", "missing", "identity-rejected", "wrong-hash", "wrong-receipt", "duplicate", "changed-media", "changed-request", "new-prompt", "invalid-result"} {
		t.Run(mode, func(t *testing.T) {
			prior := t.TempDir()
			media := []decisionMedia{{Type: "image/jpeg", Role: "source", Bytes: []byte("original")}}
			old := replayFixture(t, prior, "000001-review", "prompt", mode, media)
			if mode == "duplicate" {
				replayFixture(t, prior, "000002-review", "prompt", "accepted", media)
			}
			var calls atomic.Int32
			p, err := newDecisionProvider("external", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			p.bridge = &decisionBridge{slots: make(chan struct{}, 1), supportsImage: true, review: func(_ context.Context, _ string, hash string) (json.RawMessage, error) {
				calls.Add(1)
				return json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: "live-fixture", Result: json.RawMessage(`{"ok":true}`)})
			}}
			t.Setenv("AF_DECISION_REPLAY_ROOT", prior)
			if err := p.bind(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if mode == "changed-media" {
				if err := os.WriteFile(filepath.Join(old, "evidence-01.jpg"), []byte("modified"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "changed-request" {
				if err := os.WriteFile(filepath.Join(old, "request.json"), []byte(`{}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			prompt := "prompt"
			if mode == "new-prompt" {
				prompt = "different"
			}
			got, err := externalMediaDecision(context.Background(), p, "review", prompt, media, func(v map[string]bool) error {
				if !v["ok"] || mode == "invalid-result" {
					return errors.New("invalid typed response")
				}
				return nil
			})
			wantOK := mode == "accepted" || mode == "unaccepted" || mode == "new-prompt"
			if (err == nil) != wantOK || (wantOK && !got["ok"]) {
				t.Fatalf("unexpected result %v: %v", got, err)
			}
			wantCalls := int32(0)
			if mode == "new-prompt" {
				wantCalls = 1
			}
			if calls.Load() != wantCalls {
				t.Fatalf("unexpected live calls %d", calls.Load())
			}
			if wantOK {
				dir := filepath.Join(p.root, "000001-review")
				raw, err := readDecision(filepath.Join(dir, "accepted.json"))
				if err != nil {
					t.Fatal(err)
				}
				if mode != "new-prompt" {
					if !strings.Contains(string(raw), "replayed") {
						t.Fatal("receipt does not distinguish replay")
					}
					if _, err := readDecision(filepath.Join(dir, "replay.json")); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestDecisionReplaySingleUse(t *testing.T) {
	prior := t.TempDir()
	replayFixture(t, prior, "000001-review", "prompt", "accepted", nil)
	r, err := openDecisionReplay(prior)
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		dir := t.TempDir()
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := decisionRequest{Schema: "agentfactory.external-decision-request/v1", Purpose: "review", Prompt: "prompt"}
			ok, err := r.restore(context.Background(), dir, "new-hash", req)
			if ok && err == nil {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("expected one replay, got %d", accepted.Load())
	}
}

func TestDecisionReplayRequiresAutomaticBridge(t *testing.T) {
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AF_DECISION_REPLAY_ROOT", t.TempDir())
	if err := p.bind(t.TempDir()); err == nil {
		t.Fatal("replay enabled without automatic provider")
	}
}
