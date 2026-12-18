package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalPullAdvancesLiveDecisionConsumer(t *testing.T) {
	run := t.TempDir()
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.agentPull = true
	if err := p.bind(run); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type answer struct {
		Observed string `json:"observed"`
	}
	done := make(chan error, 1)
	go func() {
		for _, step := range []string{"caption", "storyboard"} {
			_, err := externalDecision(ctx, p, step, "Return exactly "+step, func(a answer) error {
				if a.Observed != step {
					return fmt.Errorf("expected %s", step)
				}
				return nil
			})
			if err != nil {
				done <- err
				return
			}
		}
		done <- writeDecision(filepath.Join(run, "run.json"), map[string]string{"status": "test_completed", "stage": "complete"})
	}()
	fetch := func(expected string) nextDecision {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			var out bytes.Buffer
			if err := runDecisionNext([]string{"-run", run}, &out); err != nil {
				t.Fatal(err)
			}
			var n nextDecision
			if err := json.Unmarshal(out.Bytes(), &n); err != nil {
				t.Fatal(err)
			}
			if n.Status == "ended" && expected == "" || n.Request != nil && n.Request.Purpose == expected {
				return n
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("no decision %q", expected)
		return nextDecision{}
	}
	for _, step := range []string{"caption", "storyboard"} {
		n := fetch(step)
		again := fetch(step) // New CLI invocation with no in-memory cursor.
		if n.RequestSHA == "" || n.RequestSHA != again.RequestSHA {
			t.Fatal("ready action did not survive caller reconnection")
		}
		args := []string{"-request", n.Path, "-request-sha256", n.RequestSHA, "-reviewer", "test-agent"}
		payload := fmt.Sprintf(`{"observed":%q}`, step)
		if err := runDecisionSubmit(args, strings.NewReader(`["wrong shape"]`)); err == nil {
			t.Fatal("invalid shape was published")
		}
		if err := runDecisionSubmit(args, strings.NewReader(payload)); err != nil {
			t.Fatal(err)
		}
		if err := runDecisionSubmit(args, strings.NewReader(payload)); err != nil {
			t.Fatalf("exact retry did not reconcile: %v", err)
		}
		if err := runDecisionSubmit(args, strings.NewReader(`{"observed":"other"}`)); err == nil {
			t.Fatal("conflicting response was accepted")
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := fetch(""); n.RunStatus != "test_completed" {
		t.Fatalf("unexpected final state: %+v", n)
	}
}

func TestLocalPullRejectsExpiredRequest(t *testing.T) {
	root := t.TempDir()
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.agentPull = true
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Minute)
	id := "000001-caption"
	dir := filepath.Join(p.root, id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	req := withOutputSpecification[struct {
		Observed string `json:"observed"`
	}](decisionRequest{
		Schema: "agentfactory.external-decision-request/v1", Purpose: "caption", ID: id, PullDeadline: &due,
	})
	path := filepath.Join(dir, "request.json")
	if err := writeDecision(path, req); err != nil {
		t.Fatal(err)
	}
	if n, err := nextAgentPullDecision(root, time.Now()); err != nil || n.Status != "waiting" {
		t.Fatalf("expired action was listed: %+v %v", n, err)
	}
	raw, err := readDecision(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := runDecisionSubmit([]string{"-request", path, "-request-sha256", digest(raw), "-reviewer", "test-agent"}, strings.NewReader(`{"observed":"caption"}`)); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired action was not rejected: %v", err)
	}
}
