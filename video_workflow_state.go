package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const videoWorkflowStateFile = "step-harbor-state.json"
const videoWorkflowDatabaseFile = "step-harbor-video.sqlite"

type videoWorkflowState struct {
	Schema string `json:"schema"`
	Root   string `json:"root"`
}

// videoWorkflowDatabase keeps the durable StepHarbor ledger in the original
// run directory across fresh-output resume runs. The output run only records
// this explicit pointer; media access remains separately confined to the
// current run and its declared resume ancestors.
func videoWorkflowDatabase(outputRoot, resumeRoot string) (string, error) {
	stateRoot := outputRoot
	if resumeRoot != "" {
		stateRoot = filepath.Clean(resumeRoot)
		priorState := filepath.Join(stateRoot, videoWorkflowStateFile)
		raw, err := readVideoResumeFile(priorState)
		if err == nil {
			var state videoWorkflowState
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&state); err != nil || state.Schema != "agentfactory.video-step-harbor-state/v1" || !filepath.IsAbs(state.Root) || filepath.Clean(state.Root) != state.Root {
				return "", errors.New("invalid durable StepHarbor state pointer")
			}
			stateRoot = state.Root
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("read durable StepHarbor state pointer: %w", err)
		}
	}
	info, err := os.Lstat(stateRoot)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("durable StepHarbor state root must be an existing real directory")
	}
	resolved, err := filepath.EvalSymlinks(stateRoot)
	if err != nil || resolved != stateRoot {
		return "", errors.New("durable StepHarbor state root is not canonical")
	}
	state := videoWorkflowState{Schema: "agentfactory.video-step-harbor-state/v1", Root: stateRoot}
	if err := writeLocalVideoJSON(filepath.Join(outputRoot, videoWorkflowStateFile), state); err != nil {
		return "", err
	}
	return filepath.Join(stateRoot, videoWorkflowDatabaseFile), nil
}

func videoProductionRunID(name string, proposal recipeProposal, request productionValues, scope any) (string, error) {
	raw, err := json.Marshal(struct {
		Schema   string           `json:"schema"`
		Name     string           `json:"name"`
		Proposal recipeProposal   `json:"proposal"`
		Request  productionValues `json:"request"`
		Scope    any              `json:"scope"`
	}{Schema: "agentfactory.video-production-run/v1", Name: name, Proposal: proposal, Request: request, Scope: scope})
	if err != nil {
		return "", err
	}
	return name + "-" + digest(raw)[:32], nil
}

// Scope durable planning to the original database owner, not the current
// output directory. Preserve the original key so existing first runs can
// reuse their committed graph. A changed planning input still gets a new ID.
func videoTemplatePlanningRunID(database string, proposal recipeProposal, inputs productionValues, scope map[string]any) (string, error) {
	if !filepath.IsAbs(database) || filepath.Base(database) != videoWorkflowDatabaseFile {
		return "", errors.New("invalid video planning database path")
	}
	identity := make(map[string]any, len(scope)+1)
	for key, value := range scope {
		identity[key] = value
	}
	identity["output_root"] = filepath.Dir(database)
	return videoProductionRunID("video-template-plan", proposal, inputs, identity)
}
