package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestLocalEmbeddingContract(t *testing.T) {
	const model = "fixture:latest"
	digest := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": model, "digest": digest}}})
		case "/api/embed":
			var request struct {
				Model    string   `json:"model"`
				Input    []string `json:"input"`
				Truncate bool     `json:"truncate"`
			}
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&request) != nil ||
				request.Model != model || request.Truncate || len(request.Input) != 2 {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": model, "embeddings": [][]float32{{1, 0}, {0.9, 0.1}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, err := newLocalCutEmbedder(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.identity(context.Background(), model)
	if err != nil || got != digest {
		t.Fatal(got, err)
	}
	v, err := p.embed(context.Background(), model, []string{"资金成本下降", "借钱更便宜"})
	if err != nil || len(v) != 2 {
		t.Fatal(v, err)
	}
	if _, err := p.identity(context.Background(), "missing:latest"); err == nil {
		t.Fatal("missing model accepted")
	}
	for _, endpoint := range []string{"https://127.0.0.1:11434", "http://example.com", "http://127.0.0.1:11434/other"} {
		if _, err := newLocalCutEmbedder(endpoint); err == nil {
			t.Fatal("unsupported endpoint accepted", endpoint)
		}
	}
}

func TestSemanticCandidatesNeverInheritRuntimeRetakeApproval(t *testing.T) {
	plan := videoingest.RoughCutPlan{Candidates: []videoingest.CutCandidate{
		{ID: "lexical", Kind: "retake"}, {ID: "semantic", Kind: "semantic_retake"},
	}}
	ids := selectRuntimeCuts(plan, cutRuntimePolicy{Kinds: []string{"retake", "semantic_retake"}})
	if len(ids) != 1 || ids[0] != "lexical" {
		t.Fatal("semantic candidate automatically approved", ids)
	}
}
