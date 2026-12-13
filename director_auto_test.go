package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestDirectorAutoStages(t *testing.T) {
	state := map[string]json.RawMessage{}
	directorSet(state, "round", 1)
	directorSet(state, "max_rounds", 2)
	directorSet(state, "status", "auto_research_pending")
	got, err := directorAutoStages(state)
	want := []string{"auto-research-1", "auto-compose-1", "auto-render-1", "auto-assess-1", "auto-gaps-1", "auto-experiment-1", "auto-repair-1", "auto-render-2", "auto-assess-2", "auto-gaps-2", "auto-experiment-2"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	directorSet(state, "round", 2)
	directorSet(state, "status", "auto_assess_pending")
	got, err = directorAutoStages(state)
	if err != nil || !reflect.DeepEqual(got, []string{"auto-assess-2", "auto-gaps-2", "auto-experiment-2"}) {
		t.Fatal(got, err)
	}
	directorSet(state, "max_rounds", 4)
	if _, err = directorAutoStages(state); err == nil {
		t.Fatal("unbounded rounds admitted")
	}
}

func TestDirectorAutoRealStepHarborDAG(t *testing.T) {
	state := map[string]json.RawMessage{}
	directorSet(state, "round", 1)
	directorSet(state, "max_rounds", 2)
	directorSet(state, "status", "auto_research_pending")
	stages, err := directorAutoStages(state)
	if err != nil {
		t.Fatal(err)
	}
	initial, _ := json.Marshal(state)
	var calls []string
	p, handlers := directorCycleGraph(stages, func(_ context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
		calls = append(calls, stage)
		return raw, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, _, err := executeBoundProductionTimed(ctx, p, "director", productionValues{"state": initial}, handlers, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, stages) {
		t.Fatal(calls)
	}
}
