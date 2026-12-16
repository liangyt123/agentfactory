package main

import (
	"context"
	"errors"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Recompute a completed review from immutable measured hypotheses and choices.
// This is an explicit operator-authorized reuse of prior evidence, not proof
// of reviewer identity, and does not replay the old cuts or render approval.
func replayASRWindowReview(ctx context.Context, store artifact.Store, source videoingest.Source, baseRef, reviewRef artifact.Ref) (artifact.Ref, error) {
	var empty artifact.Ref
	e, err := artifact.ReadJSON[asrWindowEvidence](ctx, store, reviewRef, maxArtifact)
	if err != nil || e.Base != baseRef {
		return empty, errors.New("ASR checkpoint belongs to a different base transcript")
	}
	base, err := artifact.ReadJSON[videoingest.Speech](ctx, store, baseRef, maxArtifact)
	if err != nil {
		return empty, err
	}
	windows, err := suspiciousASRWindows(base, source)
	if err != nil {
		return empty, err
	}
	measured, err := artifact.ReadJSON[[]asrHypothesis](ctx, store, e.Hypotheses, maxArtifact)
	if err != nil || len(measured) != len(windows) || len(e.Decisions) != len(windows) {
		return empty, errors.New("ASR checkpoint coverage mismatch; remeasure the original ASR review with the current window policy")
	}
	choices := append([]asrWindowVerdict{}, e.Decisions...)
	seen := map[int]bool{}
	for _, f := range e.Focus {
		i := f.Window
		if i < 0 || i >= len(windows) || seen[i] || choices[i].Choice != "uncertain" || measured[i].Window != windows[i] || !sameRecipeJSON(choices[i].FocusWords, f.Targets) {
			return empty, errors.New("unbound focus checkpoint")
		}
		probes, err := artifact.ReadJSON[[]asrHypothesis](ctx, store, f.Probes, maxArtifact)
		if err != nil {
			return empty, err
		}
		fused, err := fuseASRFocusForReplay(base, source, windows[i], probes, f.Decision, f.ContextVersion, f.Targets...)
		if err != nil {
			return empty, err
		}
		measured[i].Alternative = fused
		choices[i].Choice = "replace"
		choices[i].FocusWords = nil
		seen[i] = true
	}
	revised, err := applyASRWindowReview(base, source, windows, measured, choices)
	if err != nil {
		return empty, err
	}
	stored, err := artifact.ReadJSON[videoingest.Speech](ctx, store, e.Result, maxArtifact)
	if err != nil || !sameRecipeJSON(stored, revised) {
		return empty, errors.New("ASR checkpoint result differs from replay")
	}
	return saveJSON(ctx, store, revised)
}
