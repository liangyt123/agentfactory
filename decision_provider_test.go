package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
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
	if err == nil || p.pending.Load() == 0 {
		t.Fatal("missing host response must not pass", err)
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
