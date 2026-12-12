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

func TestDirectorCycleBoundDAG(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stages := []string{"apply", "render", "request"}
	p, handlers := directorCycleGraph(stages, func(_ context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
		var state struct {
			Done []string
		}
		if err := json.Unmarshal(raw, &state); err != nil {
			return nil, err
		}
		i := len(state.Done)
		if i >= len(stages) || stages[i] != stage {
			return nil, errors.New("unexpected stage or missing parent output")
		}
		state.Done = append(state.Done, stage)
		return json.Marshal(state)
	})
	results, _, err := executeBoundProduction(ctx, p, "director", productionValues{"state": json.RawMessage("{}")}, handlers)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Done []string
	}
	if err := json.Unmarshal(results["request"]["state"], &state); err != nil || len(state.Done) != 3 {
		t.Fatal(state, err)
	}
	for i, name := range stages {
		if state.Done[i] != name {
			t.Fatal(state)
		}
	}
}

func TestDirectorCheckpointCannotOverwrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "state.json")
	if err := writeDirectorCheckpoint(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := writeDirectorCheckpoint(path, []byte("null")); err == nil {
		t.Fatal("checkpoint overwritten")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "{}" {
		t.Fatal(string(raw), err)
	}
	if directorContained(root, filepath.Dir(root)) || directorContained(root, root) || !directorContained(root, path) {
		t.Fatal("incorrect path containment")
	}
}
