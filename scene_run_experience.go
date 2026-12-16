package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type sceneExperienceIndex struct {
	Schema    string       `json:"schema"`
	Reference string       `json:"reference_sha256"`
	Cycle     artifact.Ref `json:"cycle"`
}

type sceneFailureHint struct {
	Case       string   `json:"case"`
	Mechanisms []string `json:"mechanisms"`
	Dimensions []string `json:"failed_dimensions"`
}

// Append content-addressed pointers; never overwrite earlier runs or copy
// private speech, screenshots, or holdout labels into planning prompts.
func recordSceneExperience(ctx context.Context, store artifact.Store, root, reference string, report productioncycle.Report) error {
	if root == "" || len(report.Attempts) == 0 {
		return nil
	}
	if _, err := productioncycle.DevelopmentFailures(report); err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, reference)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, ref.SHA256+".json")
	index := sceneExperienceIndex{Schema: "agentfactory.scene-experience-index/v1", Reference: reference, Cycle: ref}
	if _, err := os.Lstat(path); err == nil {
		var old sceneExperienceIndex
		if decodeCutFile(path, &old) != nil || old != index {
			return errors.New("existing experience pointer differs")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// writeDecision uses a private temporary file and atomic rename.
	return writeDecision(path, index)
}

func loadSceneExperience(ctx context.Context, store artifact.Store, root, reference string) ([]sceneFailureHint, error) {
	if root == "" {
		return nil, nil
	}
	dir := filepath.Join(root, reference)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || len(entries) > 4096 {
		return nil, errors.New("invalid private experience index")
	}
	type entry struct {
		name string
		mod  int64
	}
	var candidates []entry
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(e.Name(), ".json") || len(e.Name()) != 69 {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			return nil, errors.New("invalid experience pointer")
		}
		candidates = append(candidates, entry{e.Name(), info.ModTime().UnixNano()})
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].mod > candidates[j].mod })
	refs := []artifact.Ref{}
	for _, item := range candidates[:min(16, len(candidates))] {
		var e sceneExperienceIndex
		if err := decodeCutFile(filepath.Join(dir, item.name), &e); err != nil || e.Schema != "agentfactory.scene-experience-index/v1" ||
			e.Reference != reference || e.Cycle.Validate() != nil || item.name != e.Cycle.SHA256+".json" {
			return nil, errors.New("experience pointer identity mismatch")
		}
		refs = append(refs, e.Cycle)
	}
	failures, err := productioncycle.RecallDevelopmentFailures(ctx, store, refs, maxArtifact)
	if err != nil {
		return nil, err
	}
	hints := []sceneFailureHint{}
	seen := map[string]bool{}
	for _, f := range failures {
		a, err := artifact.ReadJSON[templateFineAttempt](ctx, store, f.Receipt, maxArtifact)
		if err != nil {
			return nil, err
		}
		if f.Case == "editorial_av" && a.EditorialStatus == editorialNotRunObjectiveFailure {
			continue
		}
		p, err := artifact.ReadJSON[hfPlanRecord](ctx, store, a.Plan, maxArtifact)
		if err != nil || p.SceneEvidence == nil || p.Plan.SceneProgram == nil || p.Plan.Validate() != nil {
			return nil, errors.New("prior experience is not an executable scene plan")
		}
		e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *p.SceneEvidence, maxArtifact)
		if err != nil || !sameRecipeJSON(e.Program, *p.Plan.SceneProgram) {
			return nil, errors.New("prior experience program evidence mismatch")
		}
		profile, err := artifact.ReadJSON[templateReference](ctx, store, e.Reference, maxArtifact)
		if err != nil || profile.Rhythm.SourceSHA != reference {
			return nil, errors.New("prior experience belongs to a different template")
		}
		render, err := artifact.ReadJSON[hfRenderRecord](ctx, store, a.Render, maxArtifact)
		if err != nil || render.Plan != a.Plan || render.Receipt.VideoSHA256 != a.Rhythm.SourceSHA ||
			render.Receipt.VideoSHA256 != a.Visual.VideoSHA {
			return nil, errors.New("prior experience render evidence mismatch")
		}
		dim := map[string]bool{}
		for _, v := range a.Editorial {
			for k, value := range map[string]string{"composition": v.Composition, "relevance": v.Relevance, "legibility": v.Legibility,
				"style": v.Style, "motion": v.Motion, "sound": v.Sound, "continuity": v.Continuity} {
				if value != "pass" {
					dim[k] = true
				}
			}
		}
		dimensions := []string{}
		for k := range dim {
			dimensions = append(dimensions, k)
		}
		sort.Strings(dimensions)
		mechanisms := usedSceneMechanisms(*p.Plan.SceneProgram)
		key := fmt.Sprint(f.Case, mechanisms, dimensions)
		if !seen[key] {
			seen[key] = true
			hints = append(hints, sceneFailureHint{Case: f.Case, Mechanisms: mechanisms, Dimensions: dimensions})
		}
		if len(hints) >= 16 {
			break
		}
	}
	return hints, nil
}
