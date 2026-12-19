package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestLocalDirectorBoundsKeepOriginalHoldPermissions(t *testing.T) {
	cues := []int{0, 1, 2, 3, 4}
	inv := filmCoverageInventory{CueIntents: []cueVisualIntent{
		{Cue: &cues[0], Kind: cueScene, Material: "evidence", Subject: "original question"},
		{Cue: &cues[1], Kind: cueScene, Subject: "next topic"},
		{Cue: &cues[2], Kind: cueScene, Material: "evidence", Subject: "reported earnings"},
		{Cue: &cues[3], Kind: cueContinue, Subject: "reported earnings"},
		{Cue: &cues[4], Kind: cueScene, Subject: "another new topic"},
	}}
	r := assetRevealApproval{Images: []assetRevealImage{
		{Cue: 0, HoldThrough: &cues[1], SourceEvidence: &sourceEvidenceApproval{}},
		{Cue: 2, HoldThrough: &cues[4], SourceEvidence: &sourceEvidenceApproval{}},
	}}
	_, holds, err := localDirectorBlocks(r, nil, inv)
	if err != nil || len(holds) != 1 || holds[2] != 3 {
		t.Fatalf("clipped approvals = %v, %v", holds, err)
	}
	p := paragraphVisualPlan{LocalDirector: localDirectorPolicy}
	for _, x := range inv.CueIntents {
		p.CueActions = append(p.CueActions, cueVisualAction{cueVisualIntent: x})
	}
	if localEvidenceHold(p, 0, &cues[1]) || localEvidenceHold(p, 2, &cues[4]) || !localEvidenceHold(p, 2, &cues[3]) {
		t.Fatal("local director moved a required exhibit across a locked topic")
	}
	p.LocalDirector = ""
	if localEvidenceHold(p, 2, &cues[3]) {
		t.Fatal("ordinary planner unexpectedly gained the private clipping override")
	}
}

func TestLocalDirectorCannotNarrowWordProofToHideClaim(t *testing.T) {
	cue := videoingest.EditingCaption{Text: "The target is about 80%, not achieved yet."}
	intent := cueVisualIntent{Anchor: "about 80%"}
	inv := filmCoverageInventory{Items: []filmCoverageItem{
		{Cue: 0, Anchor: "about 80%", Channel: "evidence"},
		{Cue: 0, Anchor: "not achieved yet", Channel: "caption"},
	}}
	im := assetRevealImage{Mode: "facts", Anchors: []assetRevealAnchor{{Words: "about 80%", Frame: 20}}}
	if _, err := localMoment(0, cue, intent, inv, &im); err == nil || !strings.Contains(err.Error(), "all its coverage anchors") {
		t.Fatalf("the amount cannot stand in for the full required claim: %v", err)
	}
	im.Anchors[0].Words = "80%, not achieved yet"
	if _, err := localMoment(0, cue, intent, inv, &im); err == nil {
		t.Fatal("protected about qualifier was removed")
	}
}

func TestLocalDirectorBindsEveryRequiredWordWithoutSubstitutingCopy(t *testing.T) {
	cue := videoingest.EditingCaption{Text: "Use a small clock for timing."}
	intent := cueVisualIntent{Anchor: "small clock"}
	inv := filmCoverageInventory{Items: []filmCoverageItem{
		{Cue: 0, Anchor: "small clock", Channel: licensedPhoto},
		{Cue: 0, Anchor: "for timing", Channel: "caption"},
	}}
	const exact = "small clock for timing"
	im := assetRevealImage{Mode: "illustrative_photo", Anchors: []assetRevealAnchor{{Words: exact, Frame: 12}}}
	m, err := localMoment(0, cue, intent, inv, &im)
	if err != nil || m.Anchor != exact || strings.Join(m.CoverageIDs, ",") != "cover-001,cover-002" {
		t.Fatalf("incorrect source coverage: %+v (%v)", m, err)
	}
}
