package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The fail-closed pre-finecut and publication gate inspects the actual
// output's independently generated ASR. A recall hit requires further
// review, not automatic deletion or a claim that the repeat is unintended.
func gateResidualRetakes(ctx context.Context, store artifact.Store, root, source string, transcript artifact.Ref) error {
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, transcript, maxArtifact)
	if err != nil {
		return err
	}
	identity, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil {
		return err
	}
	tokens, err := videoingest.CutTokens(speech, identity)
	if err != nil {
		return err
	}
	policy := videoingest.DefaultRoughCutPolicy()
	policy.RecallRetakeSequences = true
	cs, err := videoingest.RoughCutCandidates(tokens, nil, policy, identity.DurationMS)
	if err != nil {
		return err
	}
	residual := []videoingest.CutCandidate{}
	for _, c := range cs {
		if c.Kind == "retake" || c.Kind == "semantic_retake" {
			residual = append(residual, c)
		}
	}
	status := "no_recalled_retakes"
	if len(residual) != 0 {
		status = "requires_semantic_review"
	}
	report := map[string]any{
		"schema": "agentfactory.residual-retake-gate/v1", "source_sha256": identity.SHA256,
		"transcript": transcript, "status": status, "candidates": residual,
		"limitations": []string{"Lexical and adjacent-sequence recall is not exhaustive or semantic verification.", "Intentional repetition may also be recalled; no automatic deletion."},
	}
	if root == "" {
		return errors.New("retake gate requires private output directory")
	}
	ref, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	report["artifact"] = ref
	if err := writeLocalVideoJSON(filepath.Join(root, "retake-gate-"+identity.SHA256+".json"), report); err != nil {
		return err
	}
	if len(residual) != 0 {
		return fmt.Errorf("residual retake gate requires review of %d candidate(s); see retake-gate-<source hash>.json", len(residual))
	}
	return nil
}
