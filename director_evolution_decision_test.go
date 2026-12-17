package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEvolutionProviderRejectsInvalidProposal(t *testing.T) {
	s := evolutionState{Trials: []evolutionObservation{{Scale: 1000}}}
	for _, p := range []evolutionProposal{{"experiment", "shell", []int{1250}, "bad"}, {"experiment", "camera-sweep/v1", []int{1000}, "repeat"}, {"experiment", "camera-sweep/v1", []int{1250, 1250}, "duplicate"}, {"experiment", "camera-sweep/v1", []int{1801}, "range"}, {"experiment", "camera-sweep/v1", []int{1100, 1200, 1300}, "budget"}, {"stop", "camera-sweep/v1", []int{1200}, "bad stop"}} {
		if validateEvolutionProposal(s, p) == nil {
			t.Fatalf("accepted %#v", p)
		}
	}
	if e := validateEvolutionProposal(s, evolutionProposal{"experiment", "camera-sweep/v1", []int{1250, 1500}, "test slope"}); e != nil {
		t.Fatal(e)
	}
}
func TestEvolutionProviderDurablePendingReplay(t *testing.T) {
	root := t.TempDir()
	s := evolutionState{SpecSHA: "source", Output: root, Budget: 3, Best: evolutionObservation{Scale: 1000, Error: 149, Passed: true}, Trials: []evolutionObservation{{Role: "fit", Scale: 1000, Error: 149, Passed: true}}, DecisionMode: "external"}
	provider := &decisionProvider{kind: "external", wait: 30 * time.Millisecond}
	if _, e := evolutionDecision(context.Background(), root, s, provider, false); e == nil {
		t.Fatal("missing response accepted")
	}
	dir := filepath.Join(root, "decisions", "round-01-evolution")
	requestPath := filepath.Join(dir, "request.json")
	responsePath := filepath.Join(dir, "response.json")
	raw, e := os.ReadFile(requestPath)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(raw), "holdout_shot") || strings.Contains(string(raw), root) {
		t.Fatal("private paths leaked")
	}
	result := evolutionProposal{"experiment", "camera-sweep/v1", []int{1300}, "test greater sweep"}
	envelope := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: "stale", Reviewer: "test-double", Result: evolutionJSON(result)}
	if e = os.WriteFile(responsePath, evolutionJSON(envelope), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = evolutionDecision(context.Background(), root, s, provider, false); e == nil {
		t.Fatal("stale response accepted")
	}
	envelope.RequestSHA256 = evolutionDigest(raw)
	if e = os.WriteFile(responsePath, evolutionJSON(envelope), 0600); e != nil {
		t.Fatal(e)
	}
	p, e := evolutionDecideGraph(context.Background(), root, s, &decisionProvider{kind: "external", wait: time.Second})
	if e != nil || p.Scales[0] != 1300 {
		t.Fatal(p, e)
	}
	p, e = evolutionDecision(context.Background(), root, s, nil, true)
	if e != nil || p.Scales[0] != 1300 {
		t.Fatal(p, e)
	}
	envelope.Reviewer = "tampered"
	if e = os.WriteFile(responsePath, evolutionJSON(envelope), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = evolutionDecision(context.Background(), root, s, nil, true); e == nil {
		t.Fatal("tampered response accepted")
	}
	// A changed state must produce a different bound request.
	s.Best.Error = 12
	if _, e = evolutionDecision(context.Background(), root, s, nil, true); e == nil {
		t.Fatal("changed checkpoint accepted")
	}
}
func TestEvolutionProviderStop(t *testing.T) {
	s := evolutionState{Budget: 3, Best: evolutionObservation{Scale: 1000}}
	p := evolutionProposal{"stop", "camera-sweep/v1", nil, "evidence insufficient"}
	if e := validateEvolutionProposal(s, p); e != nil {
		t.Fatal(e)
	}
	evolutionApplyProposal(&s, p, nil)
	if s.Round != 1 || s.Reason != "decision_provider_stopped" {
		t.Fatal(s)
	}
	var x evolutionProposal
	if e := decodeDecision([]byte(`{"action":"stop","primitive":"camera-sweep/v1","scales":[],"hypothesis":"no further evidence","approve":true}`), &x); e == nil {
		t.Fatal("unknown field accepted")
	}
	_ = json.Valid(evolutionJSON(s))
}

// This is an HTTP transport fixture, not a real local LLM inference test.
func TestEvolutionProviderLocalTransport(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var payload struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Model != "fixture" || len(payload.Messages) != 1 || !strings.Contains(payload.Messages[0].Content, "Fit-only observations") {
			http.Error(w, "bad request", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": `{"action":"experiment","primitive":"camera-sweep/v1","scales":[1250],"hypothesis":"test larger sweep"}`}, "finish_reason": "stop"}}})
	}))
	defer srv.Close()
	t.Setenv("AF_ENDPOINT", srv.URL)
	t.Setenv("AF_MODEL", "fixture")
	t.Setenv("AF_API_KEY", "")
	p, e := newDecisionProvider("local", 5*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	s := evolutionState{Output: root, Budget: 2, Best: evolutionObservation{Scale: 1000, Error: 149, Passed: true}, Trials: []evolutionObservation{{Role: "fit", Scale: 1000, Error: 149, Passed: true}}, DecisionMode: "local"}
	x, e := evolutionDecideGraph(context.Background(), root, s, p)
	if e != nil || len(x.Scales) != 1 || x.Scales[0] != 1250 {
		t.Fatal(x, e)
	}
	x, e = evolutionDecision(context.Background(), root, s, p, true)
	if e != nil || len(x.Scales) != 1 || calls.Load() != 1 {
		t.Fatal(x, e, calls.Load())
	}
}
