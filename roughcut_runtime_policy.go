package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type cutRuntimePolicy struct {
	SchemaVersion string         `json:"schema_version"`
	Version       int            `json:"version"`
	Parent        *artifact.Ref  `json:"parent,omitempty"`
	Training      []artifact.Ref `json:"training"`
	Kinds         []string       `json:"delete_candidate_kinds"`
}

type cutRuntimeCatalog struct {
	SchemaVersion string         `json:"schema_version"`
	Active        artifact.Ref   `json:"active"`
	History       []artifact.Ref `json:"history"`
	UsedSources   []string       `json:"evaluated_sources"`
	Previous      *artifact.Ref  `json:"previous,omitempty"`
	Evaluation    *artifact.Ref  `json:"evaluation,omitempty"`
	Action        string         `json:"action"`
}

func fitRuntimeKinds(samples []cutPreferenceSample) ([]string, error) {
	if len(samples) < 2 || len(samples) > 32 {
		return nil, errors.New("require 2..32 training videos")
	}
	seen, pos, neg, coverage := map[string]bool{}, map[string]int{}, map[string]int{}, map[string]int{}
	for _, sample := range samples {
		if sample.source == "" || seen[sample.source] {
			return nil, errors.New("duplicate training source")
		}
		seen[sample.source] = true
		for kind, labels := range sample.labels {
			if len(labels) > 0 {
				coverage[kind]++
			}
			for _, label := range labels {
				if label {
					pos[kind]++
				} else {
					neg[kind]++
				}
			}
		}
	}
	kinds := []string{}
	for _, kind := range []string{"filler", "fragment", "pause", "retake"} {
		if pos[kind] >= 5 && neg[kind] == 0 && coverage[kind] >= 2 {
			kinds = append(kinds, kind)
		}
	}
	return kinds, nil
}

func loadRuntimeTraining(ctx context.Context, store artifact.Store, refs []artifact.Ref) ([]cutPreferenceSample, error) {
	if len(refs) < 2 || len(refs) > 32 {
		return nil, errors.New("invalid runtime training bounds")
	}
	var samples []cutPreferenceSample
	for _, ref := range refs {
		sample, err := loadCutPreferenceSample(ctx, store, ref)
		if err != nil {
			return nil, err
		}
		samples = append(samples, sample)
	}
	return samples, nil
}

func loadCutRuntimePolicy(ctx context.Context, store artifact.Store, ref artifact.Ref) (cutRuntimePolicy, error) {
	p, err := artifact.ReadJSON[cutRuntimePolicy](ctx, store, ref, maxArtifact)
	if err != nil {
		return p, err
	}
	if p.SchemaVersion != "agentfactory.roughcut-runtime-policy/v1" || p.Version < 1 || p.Version > 256 || p.Kinds == nil {
		return p, errors.New("invalid runtime policy")
	}
	if p.Version == 1 {
		if p.Parent != nil || len(p.Training) != 0 || len(p.Kinds) != 0 {
			return p, errors.New("invalid keep-all seed policy")
		}
		return p, nil
	}
	if p.Parent == nil || p.Parent.Validate() != nil || *p.Parent == ref {
		return p, errors.New("invalid runtime parent")
	}
	parent, err := artifact.ReadJSON[cutRuntimePolicy](ctx, store, *p.Parent, maxArtifact)
	if err != nil || parent.Version+1 != p.Version || parent.SchemaVersion != p.SchemaVersion {
		return p, errors.New("runtime policy parent mismatch")
	}
	samples, err := loadRuntimeTraining(ctx, store, p.Training)
	if err != nil {
		return p, err
	}
	kinds, err := fitRuntimeKinds(samples)
	if err != nil || !sameRecipeJSON(kinds, p.Kinds) || sameRecipeJSON(parent.Kinds, p.Kinds) {
		return p, errors.New("runtime policy differs from training or parent unchanged")
	}
	return p, nil
}

func selectRuntimeCuts(plan videoingest.RoughCutPlan, p cutRuntimePolicy) []string {
	kinds := map[string]bool{}
	for _, kind := range p.Kinds {
		kinds[kind] = true
	}
	ids := []string{}
	for _, c := range plan.Candidates {
		if c.Kind != "semantic_retake" && kinds[c.Kind] {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func loadCutRuntimeCatalog(ctx context.Context, store artifact.Store, path string) (cutRuntimeCatalog, *artifact.Ref, error) {
	var out cutRuntimeCatalog
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil, nil
	}
	if err != nil {
		return out, nil, err
	}
	var ref artifact.Ref
	if len(raw) > 4096 || json.Unmarshal(raw, &ref) != nil || ref.Validate() != nil {
		return out, nil, errors.New("invalid runtime catalog head")
	}
	out, err = artifact.ReadJSON[cutRuntimeCatalog](ctx, store, ref, maxArtifact)
	if err != nil {
		return out, nil, err
	}
	if out.SchemaVersion != "agentfactory.roughcut-runtime-catalog/v1" || len(out.History) < 1 || len(out.History) > 256 || len(out.UsedSources) > 4096 {
		return out, nil, errors.New("invalid runtime catalog")
	}
	seen := map[artifact.Ref]bool{}
	for _, item := range out.History {
		if item.Validate() != nil || seen[item] {
			return out, nil, errors.New("invalid runtime catalog history")
		}
		seen[item] = true
	}
	if !seen[out.Active] {
		return out, nil, errors.New("active runtime policy absent from history")
	}
	if _, err := loadCutRuntimePolicy(ctx, store, out.Active); err != nil {
		return out, nil, err
	}
	return out, &ref, nil
}

// Compare-and-swap local catalog publication; expensive evaluation happens
// outside the lock. Immutable snapshots preserve all previous decisions.
func publishCutRuntimeCatalog(ctx context.Context, store artifact.Store, path string, expected *artifact.Ref, next cutRuntimeCatalog) (artifact.Ref, error) {
	var zero artifact.Ref
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return zero, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return zero, fmt.Errorf("runtime catalog lock: %w", err)
	}
	defer os.Remove(path + ".lock")
	defer lock.Close()
	_, actual, err := loadCutRuntimeCatalog(ctx, store, path)
	if err != nil || !sameRecipeJSON(expected, actual) {
		return zero, errors.New("runtime catalog changed; discard stale decision")
	}
	next.Previous = expected
	sort.Strings(next.UsedSources)
	ref, err := saveJSON(ctx, store, next)
	if err != nil {
		return zero, err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		return zero, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".roughcut-runtime-*")
	if err != nil {
		return zero, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return zero, err
	}
	return ref, os.Rename(f.Name(), path)
}
