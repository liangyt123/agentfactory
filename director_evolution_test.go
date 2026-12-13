package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestEvolutionPolicy(t *testing.T) {
	s := evolutionState{Best: evolutionObservation{Scale: 1000, Error: 180, Passed: true}, Budget: 3, Step: 250, Trials: []evolutionObservation{{Scale: 1000, Error: 180, Passed: true}}}
	got := evolutionCandidates(s)
	if len(got) != 2 || got[0] != 750 || got[1] != 1250 {
		t.Fatal(got)
	}
	evolutionAdvance(&s, []evolutionObservation{{Scale: 750, Error: 1, Passed: false}, {Scale: 1250, Error: 80, Passed: true}})
	if s.Round != 1 || s.Best.Scale != 1250 || s.Reason != "" {
		t.Fatal(s)
	}
	got = evolutionCandidates(s)
	if len(got) != 2 || got[0] != 1125 || got[1] != 1375 {
		t.Fatal(got)
	}
	evolutionAdvance(&s, []evolutionObservation{{Scale: 1125, Error: 2, Passed: false}, {Scale: 1375, Error: 24, Passed: true}})
	if s.Reason != "diagnostic_target_met" || s.Best.Scale != 1375 {
		t.Fatal(s)
	}
}
func TestEvolutionStagnation(t *testing.T) {
	s := evolutionState{Best: evolutionObservation{Scale: 1000, Error: 180, Passed: true}, Budget: 8, Step: 250, Trials: []evolutionObservation{{Scale: 1000}}}
	evolutionAdvance(&s, []evolutionObservation{{Scale: 750, Error: 200, Passed: true}, {Scale: 1250, Error: 220, Passed: true}})
	evolutionAdvance(&s, []evolutionObservation{{Scale: 875, Error: 181, Passed: true}, {Scale: 1125, Error: 220, Passed: true}})
	if s.Reason != "no_measured_improvement" || s.Best.Scale != 1000 {
		t.Fatal(s)
	}
}
func TestEvolutionParallelGraph(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		for i := 0; i < 2; i++ {
			select {
			case <-entered:
			case <-ctx.Done():
				return
			}
		}
		close(release)
	}()
	p, h := evolutionGraph([]string{"probe-one", "probe-two"}, func(ctx context.Context, i int) (json.RawMessage, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return evolutionJSON(map[string]int{"branch": i}), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	r, _, e := executeBoundProductionParallel(ctx, p, "director", productionValues{}, h, 4*time.Second, 2)
	if e != nil {
		t.Fatal(e)
	}
	var j struct {
		Rows []map[string]int `json:"rows"`
	}
	if json.Unmarshal(r["evolution-join"]["report"], &j) != nil || len(j.Rows) != 2 || j.Rows[0]["branch"] != 0 || j.Rows[1]["branch"] != 1 {
		t.Fatal(j)
	}
}
