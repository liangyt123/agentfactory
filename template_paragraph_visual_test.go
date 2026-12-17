package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRequiredParagraphVisuals(t *testing.T) {
	p := videoingest.EditingPlan{
		SourceSHA256: strings.Repeat("a", 64),
		Captions: []videoingest.EditingCaption{
			{StartFrame: 0, EndFrame: 20, Text: "First, consider the question."},
			{StartFrame: 22, EndFrame: 59, Text: "The path begins at the upstream tank."},
			{StartFrame: 61, EndFrame: 99, Text: "The connected filter removes particles."},
			{StartFrame: 102, EndFrame: 150, Text: "The clean output goes to the reservoir."},
			{StartFrame: 153, EndFrame: 180, Text: "We can now discuss cost."},
		},
	}
	stamp, err := captionClockSHA(p.Captions)
	if err != nil {
		t.Fatal(err)
	}
	rule := strings.Repeat("b", 64)
	plan := paragraphVisualPlan{Schema: paragraphVisualSchema, SourceSHA: p.SourceSHA256, CaptionSHA: stamp, RuleSHA: rule, Beats: []paragraphVisualBeat{
		{FirstCue: 0, LastCue: 0, Goal: "Frame the question", Visual: "presenter_ok"},
		{FirstCue: 1, LastCue: 3, Goal: "Show the path on one diagram", Visual: "required_progression", Family: "filter-path", RevealCues: []int{1, 2, 3}, MinHold: 20},
		{FirstCue: 4, LastCue: 4, Goal: "Switch to cost", Visual: "optional_visual"},
	}}
	if err = validateParagraphVisualPlan(plan, p, rule); err != nil {
		t.Fatal(err)
	}
	ws := []privateCarryWindow{
		{Family: "filter-path", Cue: 1, Start: 28, End: 68},
		{Family: "filter-path", Cue: 2, Start: 68, End: 108},
		{Family: "filter-path", Cue: 3, Start: 108, End: 150},
	}
	if err = checkRequiredParagraphWindows(&plan, p.Captions, ws); err != nil {
		t.Fatal(err)
	}
	if got := plan.contextFor(p.Captions, []sceneSlot{{StartFrame: 60, EndFrame: 101}}); len(got) != 1 || got[0].Family != "filter-path" || got[0].FirstCue != 1 || got[0].LastCue != 3 {
		t.Fatalf("the middle storyboard batch lost the original complete paragraph handoff: %+v", got)
	}
	tests := []struct {
		name, needle string
		alter        func([]privateCarryWindow) []privateCarryWindow
	}{
		{"no staged exhibit", "approvals missing", func(_ []privateCarryWindow) []privateCarryWindow { return nil }},
		{"only two states", "approvals missing", func(a []privateCarryWindow) []privateCarryWindow { return a[:2] }},
		{"one frame hole", "continuous exhibit", func(a []privateCarryWindow) []privateCarryWindow { a[0].End--; return a }},
		{"unrelated exhibit", "approvals missing", func(a []privateCarryWindow) []privateCarryWindow { a[1].Family = "different"; return a }},
		{"premature release", "exact closing cue", func(a []privateCarryWindow) []privateCarryWindow { a[2].End--; return a }},
		{"late release", "exact closing cue", func(a []privateCarryWindow) []privateCarryWindow { a[2].End++; return a }},
		{"not readable", "too short", func(a []privateCarryWindow) []privateCarryWindow { a[2].Start = 132; a[1].End = 132; return a }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := checkRequiredParagraphWindows(&plan, p.Captions, tc.alter(append([]privateCarryWindow(nil), ws...)))
			if got == nil || !strings.Contains(got.Error(), tc.needle) {
				t.Fatalf("expected %q, got %v", tc.needle, got)
			}
		})
	}
	changed := p
	changed.Captions = append([]videoingest.EditingCaption(nil), p.Captions...)
	changed.Captions[3].EndFrame--
	if validateParagraphVisualPlan(plan, changed, rule) == nil {
		t.Fatal("a stale caption clock was accepted")
	}
	if validateParagraphVisualPlan(plan, p, strings.Repeat("c", 64)) == nil {
		t.Fatal("a stale rule was accepted")
	}

	optional := plan
	optional.Beats = []paragraphVisualBeat{{FirstCue: 0, LastCue: 4, Goal: "Leave the optional example to the presenter", Visual: "optional_visual"}}
	if err := validateParagraphVisualPlan(optional, p, rule); err != nil {
		t.Fatal(err)
	}
	if err := checkRequiredParagraphWindows(&optional, p.Captions, nil); err != nil {
		t.Fatalf("optional short card cannot block: %v", err)
	}
}

// Real previous-chip regression is an opt-in test input, not a product rule.
// It proves missing material blocks the productionCarry pre-scene entry;
// older optional-only runs remain compatible.
func TestReviewedChipParagraphBlocksBeforeScenePlanning(t *testing.T) {
	path := os.Getenv("AF_REVIEWED_CHIP_PLAN_FIXTURE")
	if path == "" {
		t.Skip("set the reviewed private editorial plan")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var edit videoingest.EditingPlan
	if err = json.Unmarshal(b, &edit); err != nil {
		t.Fatal(err)
	}
	d, err := captionClockSHA(edit.Captions)
	if err != nil {
		t.Fatal(err)
	}
	if len(edit.Captions) != 18 {
		t.Fatal("wrong chip fixture")
	}
	ruleSHA := "48f0416d8e5bdb07e4a1f95de93e11ad883365fce0aaaa7db59474536e3967ab"
	p := paragraphVisualPlan{Schema: paragraphVisualSchema, SourceSHA: edit.SourceSHA256, CaptionSHA: d, RuleSHA: ruleSHA, Beats: []paragraphVisualBeat{
		{FirstCue: 0, LastCue: 7, Goal: "Introduce the question", Visual: "optional_visual"},
		{FirstCue: 8, LastCue: 12, Goal: "Connect inference, storage demand and high-end flash", Visual: "required_progression", Family: "storage-chain", RevealCues: []int{9, 10, 12}, MinHold: 30},
		{FirstCue: 13, LastCue: 17, Goal: "Explain the reported agreement without endorsing a forecast", Visual: "presenter_ok"},
	}}
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	rule := ruleEvidence{Selection: templaterules.Resolved{Digest: ruleSHA}}
	pr, err := saveJSON(ctx, store, p)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := saveJSON(ctx, store, fineAssetEvidence{Schema: "test-fixture", ParagraphPlan: &pr})
	if err != nil {
		t.Fatal(err)
	}
	r := hfPlanRecord{Plan: edit, AssetEvidence: &pin}
	_, _, err = productionCarry(ctx, store, &r, directorClock{Cues: edit.Captions}, &rule, nil)
	if err == nil || !strings.Contains(err.Error(), "storage-chain") || !strings.Contains(err.Error(), "before scene planning") {
		t.Fatalf("required middle missing: expected pre-scene failure, got %v", err)
	}
	t.Log(err)
}

func TestMandatoryParagraphGateBeforeStoryboardWithoutAssets(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	rule := ruleEvidence{Selection: templaterules.Resolved{Digest: strings.Repeat("a", 64)}}
	cues := []videoingest.EditingCaption{
		{Text: "The intake opens", StartFrame: 0, EndFrame: 46},
		{Text: "The outlet closes", StartFrame: 46, EndFrame: 90},
	}
	p := videoingest.EditingPlan{SourceSHA256: strings.Repeat("b", 64), Captions: cues}
	r := hfPlanRecord{DirectorPolicy: audienceSkillStoryboardPolicy, Plan: p}
	sha, err := captionClockSHA(cues)
	if err != nil {
		t.Fatal(err)
	}
	plan := paragraphVisualPlan{Schema: paragraphVisualSchema, SourceSHA: p.SourceSHA256, CaptionSHA: sha, RuleSHA: rule.Selection.Digest}
	bind := func(beat paragraphVisualBeat) {
		t.Helper()
		plan.Beats = []paragraphVisualBeat{beat}
		ref, e := saveJSON(ctx, store, plan)
		if e != nil {
			t.Fatal(e)
		}
		r.ParagraphEvidence = &ref
	}
	bind(paragraphVisualBeat{FirstCue: 0, LastCue: 1, Goal: "Explain the flow", Visual: "required_progression", Family: "flow", RevealCues: []int{0, 1}, MinHold: 18})
	slots := []sceneSlot{{StartFrame: 0, EndFrame: 90}}
	if _, _, err := productionCarry(ctx, store, &r, directorClock{Cues: cues}, &rule, slots); err == nil || !strings.Contains(err.Error(), "approvals missing") {
		t.Fatalf("missing assets did not stop planning: %v", err)
	}
	required, err := sceneBaseDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	bind(paragraphVisualBeat{FirstCue: 0, LastCue: 1, Goal: "Let the narrator explain", Visual: "presenter_ok"})
	if _, _, err := productionCarry(ctx, store, &r, directorClock{Cues: cues}, &rule, slots); err != nil {
		t.Fatalf("explicit presenter-only must be accepted: %v", err)
	}
	presenter, err := sceneBaseDigest(r)
	if err != nil || required == presenter {
		t.Fatal("scene identity ignored changed paragraph plan", err)
	}
	r.Plan.Captions = append([]videoingest.EditingCaption(nil), cues...)
	r.Plan.Captions[1].Text = "The two lines are closed"
	if _, _, err := productionCarry(ctx, store, &r, directorClock{Cues: r.Plan.Captions}, &rule, slots); err == nil {
		t.Fatal("changed caption clock accepted existing paragraph plan")
	}
}

func TestParagraphStageCannotSkipUnapprovedCaptions(t *testing.T) {
	if err := validateDecisionSpecification(paragraphStageSpecification()); err != nil {
		t.Fatal(err)
	}
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.directorSkill = true
	rule := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 10, MediaType: "application/json"}
	r := productionResources{TemplateRule: &rule, TemplateModel: p}
	if !paragraphStageRequired(r) {
		t.Fatal("director route skipped paragraph node")
	}
	if _, err := prepareParagraphAndAssets(context.Background(), nil, hfPlanRecord{}, r); err == nil || !strings.Contains(err.Error(), "audio-approved captions") {
		t.Fatal("missing caption approval did not stop before requests", err)
	}
	r.ReplicaApproval = &rule
	if paragraphStageRequired(r) {
		t.Fatal("replica comparator must not plan new target content")
	}
}
