package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestKnownDocumentaryNeedsArePendingAtReadiness(t *testing.T) {
	p := &paragraphVisualPlan{Beats: []paragraphVisualBeat{{ImageSlots: []paragraphImageSlot{{Cue: 7, Use: "document_compare"}}}}}
	var pending *missingEditorialAssets
	if err := verifyReadyAssetInputs(t.Context(), nil, p, nil, assetRevealApproval{}); !errors.As(err, &pending) || !slices.Equal(pending.cues, []int{7}) {
		t.Fatalf("missing known material was not caught during readiness: %v", err)
	}
	if err := verifyReadyAssetInputs(t.Context(), nil, nil, nil, assetRevealApproval{}); err != nil {
		t.Fatalf("a new plan must remain pending rather than inventing its needs: %v", err)
	}
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &fineAssetConfig{Library: artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 12, MediaType: "application/json"}}
	if err := verifyReadyAssetInputs(t.Context(), store, nil, cfg, assetRevealApproval{}); err == nil || errors.As(err, &pending) {
		t.Fatal("configured but missing asset library passed readiness")
	}
}
