package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestOpeningFusionBindsRoleAndPictureWithoutPrivateDirectorData(t *testing.T) {
	target := testAutoNarrativeTarget()
	sem := testAutoNarrativeResult(target)
	req, _, e := classifyNarrative(target)
	if e != nil {
		t.Fatal(e)
	}
	role := narrativeClassifierReceipt{Schema: autoNarrativeSchema, RequestSHA256: req.RequestSHA256, Result: sem}
	hash, _ := narrativeTargetDigest(target)
	source := strings.Repeat("b", 64)
	clock := approvedOpeningClock{Schema: openingClockSchema, ReferenceSHA: source, TargetSHA: hash, Approval: "editor_approved", Target: target}
	v := openingRequest{SourceSHA: source, Frames: 120, Candidates: []openingCandidate{
		{ID: "o01", Kind: "anchor", Samples: []openingSample{{Frame: 0}}},
		{ID: "o02", Kind: "layout_candidate", Samples: []openingSample{{Frame: 22}, {Frame: 28}, {Frame: 29}, {Frame: 42}}},
		{ID: "o03", Kind: "motion_candidate", Samples: []openingSample{{Frame: 46}, {Frame: 58}, {Frame: 59}, {Frame: 71}}},
		{ID: "o04", Kind: "cut_candidate", Samples: []openingSample{{Frame: 76}, {Frame: 87}, {Frame: 88}, {Frame: 100}}},
	}}
	r := openingReceipt{}
	r.Result.Observations = []openingObservation{
		{ID: "o01", Transition: "unknown", Before: "presenter_full", After: "presenter_full", SubjectContinuity: "unknown"},
		{ID: "o02", Transition: "sampled_change", Before: "presenter_full", After: "subject_full", SubjectContinuity: "changed_visible_subject"},
		{ID: "o03", Transition: "sampled_change", Before: "subject_full", After: "subject_with_presenter", SubjectContinuity: "same_visible_subject"},
		{ID: "o04", Transition: "cut", Before: "subject_with_presenter", After: "presenter_full", SubjectContinuity: "same_visible_subject"},
	}
	steps, unknown, e := bindOpeningFusion(v, r, clock, role)
	if e != nil || len(steps) != 4 || len(unknown) != 2 {
		t.Fatalf("valid fusion: %v %v %v", steps, unknown, e)
	}
	if steps[2].Composition != "same_subject_with_presenter" || !steps[2].PreserveSubject {
		t.Fatal("unverified masking or dimming entered the fused rule", steps[2])
	}
	n := &templaterules.NarrativeGroup{Policy: templaterules.NarrativeFusedOpening, Steps: steps, Unrecorded: unknown, Evidence: templaterules.Ref{SHA256: strings.Repeat("c", 64), Size: 128, MediaType: "application/json"}}
	evidence := ruleEvidence{Selection: templaterules.Resolved{Version: templaterules.Version{Name: "example", Version: "fused", Rule: templaterules.Rule{Narrative: n}}}}
	c := audienceContext(evidence, videoingest.EditingPlan{}, []sceneSlot{{StartFrame: 0, EndFrame: 60}})
	b, _ := json.Marshal(c)
	if !strings.Contains(string(b), "verified_opening_transfer") || strings.Contains(string(b), "private_evidence") || strings.Contains(string(b), source) || strings.Contains(string(b), target.Cues[0].Text) {
		t.Fatal("opening rules did not reach director safely")
	}
	after := audienceContext(evidence, videoingest.EditingPlan{}, []sceneSlot{{StartFrame: 760, EndFrame: 840}})
	if _, found := after["verified_opening_transfer"]; found {
		t.Fatal("opening rule leaked to later segment")
	}
	n.Policy = templaterules.NarrativeOpening
	if _, found := audienceContext(evidence, videoingest.EditingPlan{}, []sceneSlot{{StartFrame: 0, EndFrame: 60}})["verified_opening_transfer"]; found {
		t.Fatal("legacy rule changed production")
	}
	r.Result.Observations[1].Transition = "unknown"
	steps, unknown, e = bindOpeningFusion(v, r, clock, role)
	if e != nil || len(steps) != 2 || steps[1].Role != "viewer_stakes" || len(unknown) != 4 || unknown[2] != "reported_claim" || unknown[3] != "reframe" {
		t.Fatalf("unknown report/reframe must not be filled: %v %v %v", steps, unknown, e)
	}
	bad := clock
	bad.ReferenceSHA = strings.Repeat("a", 64)
	if _, _, e = bindOpeningFusion(v, r, bad, role); e == nil {
		t.Fatal("wrong reference clock accepted")
	}
	bad = clock
	bad.TargetSHA = strings.Repeat("a", 64)
	if _, _, e = bindOpeningFusion(v, r, bad, role); e == nil {
		t.Fatal("changed approved clock accepted")
	}
	fake := role
	fake.Result.Roles = append([]narrativeClassifierRole(nil), role.Result.Roles...)
	fake.Result.Roles[2].RelatedReport = "c01"
	if _, _, e = bindOpeningFusion(v, r, clock, fake); e == nil {
		t.Fatal("invented discourse relation accepted")
	}
}
