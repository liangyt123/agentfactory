package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Stage only an independently revalidated actual attempt into a new run.
// No old run report is trusted as acceptance, and no renderer is invoked.
func reuseRoughcutAttempt(ctx context.Context, store artifact.Store, priorRoot, root, source string, ref artifact.Ref) (autoCutAttempt, roughCutExport, artifact.Ref, error) {
	var export roughCutExport
	var receipt artifact.Ref
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, ref, maxArtifact)
	if err != nil || a.Audit.Status != "clean" {
		return a, export, receipt, errors.New("reuse requires clean actual-output retake evidence")
	}
	m, err := capabilityRef(a.Results["roughcut"], "media")
	if err != nil {
		return a, export, receipt, err
	}
	s, err := capabilityRef(a.Results["reasr"], "transcript")
	if err != nil {
		return a, export, receipt, err
	}
	export, video, subtitles, err := loadCompositionMedia(ctx, store, priorRoot, m)
	if err != nil || export.Approval != a.Approval {
		return a, export, receipt, errors.New("reuse media differs from reviewed approval")
	}
	decision, err := capabilityRef(a.Results["decision"], "decision")
	if err != nil {
		return a, export, receipt, err
	}
	d, plan, approval, err := loadCutDecision(ctx, store, decision)
	if err != nil || d.Plan != export.Plan || d.Approval != export.Approval || approval.RuntimeCatalog != nil || approval.RuntimePolicy != nil || plan.SourceReview == nil {
		return a, export, receipt, errors.New("reuse decision differs from reviewed source plan")
	}
	original, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return a, export, receipt, err
	}
	rebuilt, err := rebuildRoughCutPlan(ctx, store, source, videoingest.FFmpegToolchain{}, original, plan)
	if err != nil || !sameRecipeJSON(plan, rebuilt) {
		return a, export, receipt, errors.New("reuse plan differs from current source-bound reconstruction")
	}
	media, err := artifact.ReadJSON[compositionMedia](ctx, store, m, maxArtifact)
	if err != nil {
		return a, export, receipt, err
	}
	exportRef, err := capabilityRef(a.Results["roughcut"], "export")
	if err != nil || exportRef != media.Export {
		return a, export, receipt, errors.New("reuse export identity mismatch")
	}
	// Directory has already passed loadCompositionMedia's containment checks.
	dir := filepath.Join(root, filepath.FromSlash(media.Directory))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return a, export, receipt, err
	}
	for _, file := range []struct{ path, name string }{{video, "roughcut.mp4"}, {subtitles, "roughcut.srt"}} {
		if err := copyAcceptedVideo(file.path, filepath.Join(dir, file.name)); err != nil {
			return a, export, receipt, err
		}
	}
	out, err := verifyCompositionMedia(ctx, store, root, source, m, s, &ref)
	if err != nil {
		return a, export, receipt, err
	}
	receipt, err = capabilityRef(out, "receipt")
	if err != nil {
		return a, export, receipt, err
	}
	if err := writeLocalVideoJSON(filepath.Join(dir, "receipt.json"), export.Receipt); err != nil {
		return a, export, receipt, err
	}
	return a, export, receipt, nil
}
