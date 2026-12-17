package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMechanismFirstRoutes(t *testing.T) {
	gap := []map[string]any{{"shot": "shot-a", "category": "spatial_composition", "verdict": "repair"}}
	routes := mechanismFirstRoutes(artisticResearchStrategy(gap))
	if len(routes) != 3 {
		t.Fatal(routes)
	}
	seen := map[string]bool{}
	for _, r := range routes {
		if seen[r.ID] || r.Test == "" || r.Falsifier == "" || r.Dependencies == "" {
			t.Fatal(r)
		}
		seen[r.ID] = true
	}
	gap[0]["verdict"] = "uncertain"
	if len(mechanismFirstRoutes(artisticResearchStrategy(gap))) != 0 {
		t.Fatal("uncertainty incorrectly rejects mechanism")
	}
}
func TestMechanismProgress(t *testing.T) {
	p := mechanismProgress{}
	if p.Observe(100, 97) || !p.Observe(97, 95) {
		t.Fatal("two stalled rounds must stop")
	}
	if p.Observe(95, 85) || p.Stalled != 0 {
		t.Fatal("meaningful gain resets diagnostic counter")
	}
	if p.Observe(85, 85) || !p.Observe(85, 85) {
		t.Fatal("stagnation")
	}
}
func TestMechanismLedgerStateMismatch(t *testing.T) {
	root := t.TempDir()
	video := strings.Repeat("a", 64)
	state := filepath.Join(root, "state.json")
	if err := os.WriteFile(state, []byte(`{"video_sha256":"`+video+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if b, e := priorMechanismBlock(context.Background(), nil, root, state); b != nil || e != nil {
		t.Fatal(b, e)
	}
	p, e := mechanismLedger(root, video, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p, evolutionJSON(mechanismBlock{video, strings.Repeat("b", 64), root + "/review"}), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = priorMechanismBlock(context.Background(), map[string]json.RawMessage{}, root, state); e == nil || !strings.Contains(e.Error(), "binding changed") {
		t.Fatal(e)
	}
}
