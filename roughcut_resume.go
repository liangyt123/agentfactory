package main

import (
	"bytes"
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

type roughcutToolVersionDrift struct {
	Schema      string                   `json:"schema"`
	Plan        artifact.Ref             `json:"plan"`
	SourceSHA   string                   `json:"source_sha256"`
	Recorded    videoingest.ToolVersions `json:"recorded_tool_versions"`
	Current     videoingest.ToolVersions `json:"current_tool_versions"`
	ReusedScope string                   `json:"reuse_scope"`
}

// Stage only an independently revalidated actual attempt into a new run.
// No old run report is trusted as acceptance, and no renderer is invoked.
func reuseRoughcutAttempt(ctx context.Context, store artifact.Store, priorRoot, root, source string, ref artifact.Ref) (autoCutAttempt, roughCutExport, artifact.Ref, error) {
	var export roughCutExport
	var receipt artifact.Ref
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, ref, maxArtifact)
	if err != nil {
		return a, export, receipt, fmt.Errorf("read accepted roughcut attempt %s from configured artifact store: %w", ref.SHA256, err)
	}
	if a.Audit.Status != "clean" {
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
	if err != nil {
		return a, export, receipt, fmt.Errorf("rebuild source-bound roughcut plan: %w", err)
	}
	if !sameRecipeJSON(plan, rebuilt) {
		changed := jsonTopLevelDifferences(plan, rebuilt)
		if len(changed) != 1 || changed[0] != "tool_versions" {
			return a, export, receipt, fmt.Errorf("reuse plan differs from current source-bound reconstruction; changed fields: %v", changed)
		}
		storedComparable, currentComparable := plan, rebuilt
		storedComparable.ToolVersions, currentComparable.ToolVersions = videoingest.ToolVersions{}, videoingest.ToolVersions{}
		if !sameRecipeJSON(storedComparable, currentComparable) {
			return a, export, receipt, errors.New("roughcut tool version drift also changed source-bound plan data")
		}
		if err := writeLocalVideoJSON(filepath.Join(root, "roughcut-tool-version-drift.json"), roughcutToolVersionDrift{
			Schema: "agentfactory.roughcut-tool-version-drift/v1", Plan: export.Plan, SourceSHA: plan.Source.SHA256,
			Recorded: plan.ToolVersions, Current: rebuilt.ToolVersions,
			ReusedScope: "Only tool_versions differ; transcript, source measurements, policy and selected cut ranges are identical. The prior source-bound review remains attached to its recorded toolchain."}); err != nil {
			return a, export, receipt, err
		}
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

func jsonTopLevelDifferences(a, b any) []string {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	var aFields, bFields map[string]json.RawMessage
	_ = json.Unmarshal(left, &aFields)
	_ = json.Unmarshal(right, &bFields)
	changed := make([]string, 0)
	for key, value := range aFields {
		if other, ok := bFields[key]; !ok || !bytes.Equal(value, other) {
			changed = append(changed, key)
		}
	}
	for key := range bFields {
		if _, ok := aFields[key]; !ok {
			changed = append(changed, key)
		}
	}
	sort.Strings(changed)
	return changed
}

func sameRoughcutPlanExceptToolVersions(a, b videoingest.RoughCutPlan) bool {
	if sameRecipeJSON(a, b) {
		return true
	}
	changed := jsonTopLevelDifferences(a, b)
	if len(changed) != 1 || changed[0] != "tool_versions" {
		return false
	}
	a.ToolVersions, b.ToolVersions = videoingest.ToolVersions{}, videoingest.ToolVersions{}
	return sameRecipeJSON(a, b)
}
