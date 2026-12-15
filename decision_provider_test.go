package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/llm"
)

func TestExternalDecisionProviderNeedsNoModel(t *testing.T) {
	t.Setenv("AF_ENDPOINT", "")
	t.Setenv("AF_MODEL", "")
	p, err := newDecisionProvider("external", time.Second)
	if err != nil || p.local != nil {
		t.Fatal(p, err)
	}
	if err := p.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err = decideJSON[struct{}](ctx, p, "test", "private decision", func(struct{}) error { return nil })
	if err == nil || p.pending.Load() != 0 {
		t.Fatal("missing host response must not pass or leak a pending count", err, p.pending.Load())
	}
	path := filepath.Join(p.root, "000001-test", "request.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestExternalDecisionResponseBindingAndValidation(t *testing.T) {
	for _, mode := range []string{"valid", "wrong_hash", "invalid_result", "unknown_field"} {
		t.Run(mode, func(t *testing.T) {
			p, err := newDecisionProvider("external", 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.bind(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			type result struct {
				Status string `json:"status"`
			}
			dir := filepath.Join(p.root, "000001-review")
			host := make(chan error, 1)
			go func() {
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					raw, err := os.ReadFile(filepath.Join(dir, "request.json"))
					if errors.Is(err, os.ErrNotExist) {
						time.Sleep(10 * time.Millisecond)
						continue
					}
					if err != nil {
						host <- err
						return
					}
					response := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: digest(raw), Reviewer: "test-host", Result: json.RawMessage(`{"status":"clean"}`)}
					switch mode {
					case "wrong_hash":
						response.RequestSHA256 = "invalid"
					case "invalid_result":
						response.Result = json.RawMessage(`{"status":"invented"}`)
					case "unknown_field":
						response.Result = json.RawMessage(`{"status":"clean","execute":"shell"}`)
					}
					host <- writeDecision(filepath.Join(dir, "response.json"), response)
					return
				}
				host <- errors.New("request was not published")
			}()
			out, err := decideJSON[result](context.Background(), p, "review", "test prompt", func(r result) error {
				if r.Status != "clean" {
					return errors.New("invalid result")
				}
				return nil
			})
			if hostErr := <-host; hostErr != nil {
				t.Fatal(hostErr)
			}
			if mode == "valid" {
				if err != nil || out.Status != "clean" || p.pending.Load() != 0 {
					t.Fatal(out, err)
				}
				if _, err := os.Stat(filepath.Join(dir, "accepted.json")); err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("invalid external response accepted")
			}
		})
	}
}

func TestExternalDecisionWithReceiptReturnsBoundHostIdentity(t *testing.T) {
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	type result struct {
		Status string `json:"status"`
	}
	dir := filepath.Join(p.root, "000001-template-review")
	host := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			raw, err := os.ReadFile(filepath.Join(dir, "request.json"))
			if errors.Is(err, os.ErrNotExist) {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if err != nil {
				host <- err
				return
			}
			response := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: digest(raw), Reviewer: "reported-reviewer", Result: json.RawMessage(`{"status":"accepted"}`)}
			host <- writeDecision(filepath.Join(dir, "response.json"), response)
			return
		}
		host <- errors.New("request was not published")
	}()
	receipt := externalDecisionReceipt{}
	out, err := externalMediaDecisionWithReceipt(context.Background(), p, "template-review", "review this", nil,
		func(got result) error {
			if got.Status != "accepted" {
				return errors.New("unexpected review result")
			}
			return nil
		}, &receipt)
	if hostErr := <-host; hostErr != nil {
		t.Fatal(hostErr)
	}
	if err != nil || out.Status != "accepted" || receipt.ID != "000001-template-review" ||
		!validDecisionSHA256(receipt.RequestSHA256) || !validDecisionSHA256(receipt.ResponseSHA256) || receipt.Reviewer != "reported-reviewer" || receipt.Replayed {
		t.Fatalf("missing hash-bound response receipt: result=%+v receipt=%+v err=%v", out, receipt, err)
	}
}

func TestExternalDecisionRepairsOneValidatedContractFailure(t *testing.T) {
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	var calls int
	p.bridge = &decisionBridge{slots: make(chan struct{}, 1)}
	p.bridge.review = func(ctx context.Context, path, hash string) (json.RawMessage, error) {
		calls++
		raw, err := readDecision(path)
		if err != nil || digest(raw) != hash {
			return nil, errors.New("test request hash mismatch")
		}
		var request decisionRequest
		if err := decodeDecision(raw, &request); err != nil {
			return nil, err
		}
		result := json.RawMessage(`{"status":"invalid"}`)
		if calls == 1 {
			if request.Context != nil && request.Context.Repair != nil {
				return nil, errors.New("first request unexpectedly marked as repair")
			}
		} else {
			if request.Context == nil {
				return nil, errors.New("repair context missing: request context is nil")
			}
			if request.Context.Repair == nil {
				return nil, fmt.Errorf("repair context missing: context=%+v", *request.Context)
			}
			if !strings.Contains(request.Context.Repair.ValidationFeedback, "status must be accepted") {
				return nil, fmt.Errorf("repair feedback mismatch: %q", request.Context.Repair.ValidationFeedback)
			}
			var previous struct {
				Status string `json:"status"`
			}
			if err := json.Unmarshal(request.Context.Repair.PreviousResult, &previous); err != nil {
				return nil, fmt.Errorf("decode previous result: %w", err)
			}
			if previous.Status != "invalid" {
				return nil, fmt.Errorf("repair previous result mismatch: %+v", previous)
			}
			result = json.RawMessage(`{"status":"accepted"}`)
		}
		return json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: "test-agent", Result: result})
	}
	type result struct {
		Status string `json:"status"`
	}
	out, err := externalDecision[result](context.Background(), p, "repair-test", "review this result", func(v result) error {
		if v.Status != "accepted" {
			return errors.New("status must be accepted")
		}
		return nil
	})
	if err != nil || out.Status != "accepted" || calls != 2 || p.pending.Load() != 0 {
		t.Fatalf("out=%+v err=%v calls=%d pending=%d", out, err, calls, p.pending.Load())
	}
	first := filepath.Join(p.root, "000001-repair-test")
	second := filepath.Join(p.root, "000002-repair-test")
	if _, err := os.Stat(filepath.Join(first, "rejected.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(second, "accepted.json")); err != nil {
		t.Fatal(err)
	}
}

func TestExternalDecisionRepairIsBounded(t *testing.T) {
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	calls := 0
	p.bridge = &decisionBridge{slots: make(chan struct{}, 1)}
	p.bridge.review = func(ctx context.Context, path, hash string) (json.RawMessage, error) {
		calls++
		return json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: "test-agent", Result: json.RawMessage(`{"status":"invalid"}`)})
	}
	type result struct {
		Status string `json:"status"`
	}
	_, err = externalDecision[result](context.Background(), p, "bounded-repair", "review", func(result) error { return errors.New("always invalid") })
	if err == nil || calls != 2 || p.pending.Load() != 0 {
		t.Fatalf("err=%v calls=%d pending=%d", err, calls, p.pending.Load())
	}
}

func TestLocalDecisionRepairsWithSpecificValidatorFeedback(t *testing.T) {
	var prompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if len(request.Messages) != 1 {
			t.Errorf("messages=%d", len(request.Messages))
			return
		}
		prompts = append(prompts, request.Messages[0].Content)
		status := "invalid"
		if len(prompts) == 2 {
			status = "accepted"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"status":"` + status + `"}`}, "finish_reason": "stop"}}})
	}))
	defer server.Close()
	p := &decisionProvider{kind: "local", local: &llm.ChatConfig{Endpoint: server.URL, Model: "test", OutputConfig: llm.OutputConfig{Timeout: 3 * time.Second}}}
	type result struct {
		Status string `json:"status"`
	}
	out, err := decideJSON[result](context.Background(), p, "local-repair", "review the supplied evidence", func(v result) error {
		if v.Status != "accepted" {
			return errors.New("status must be accepted")
		}
		return nil
	}, decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "status", Constraints: map[string]any{"allowed": []string{"accepted"}}})
	if err != nil || out.Status != "accepted" || len(prompts) != 2 {
		t.Fatalf("out=%+v err=%v prompts=%d", out, err, len(prompts))
	}
	if !strings.Contains(prompts[1], "status must be accepted") || !strings.Contains(prompts[1], "invalid") || !strings.Contains(prompts[1], "domain_contract") {
		t.Fatalf("repair prompt missing validator feedback, prior result or domain contract: %s", prompts[1])
	}
}
