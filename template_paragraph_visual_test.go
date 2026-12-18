package main

import (
	"context"
	"errors"
	"slices"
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
	plan := paragraphVisualPlan{Schema: paragraphEditorialSchema, SourceSHA: p.SourceSHA256, CaptionSHA: stamp, RuleSHA: rule, Beats: []paragraphVisualBeat{
		{FirstCue: 0, LastCue: 0, Goal: "Frame the question", Reason: "Hold the question", Visual: "presenter"},
		{FirstCue: 1, LastCue: 3, Goal: "Show the path on one diagram", Reason: "Follow the same diagram", Visual: "required_progression", Family: "filter-path", RevealCues: []int{1, 2, 3}, MinHold: 24},
		{FirstCue: 4, LastCue: 4, Goal: "Switch to cost", Reason: "Introduce the next topic", Visual: "presenter"},
	}, Joins: []paragraphJoin{{NextCue: 1, Kind: "reveal_exhibit", Reason: "Start the diagram"}, {NextCue: 4, Kind: "cut", Reason: "Return to the speaker"}}}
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
		missing      []int
		alter        func([]privateCarryWindow) []privateCarryWindow
	}{
		{"no staged exhibit", "", []int{1, 2, 3}, func(_ []privateCarryWindow) []privateCarryWindow { return nil }},
		{"only two states", "", []int{3}, func(a []privateCarryWindow) []privateCarryWindow { return a[:2] }},
		{"one frame hole", "continuous exhibit", nil, func(a []privateCarryWindow) []privateCarryWindow { a[0].End--; return a }},
		{"unrelated exhibit", "", []int{2}, func(a []privateCarryWindow) []privateCarryWindow { a[1].Family = "different"; return a }},
		{"premature release", "exact closing cue", nil, func(a []privateCarryWindow) []privateCarryWindow { a[2].End--; return a }},
		{"late release", "exact closing cue", nil, func(a []privateCarryWindow) []privateCarryWindow { a[2].End++; return a }},
		{"not readable", "too short", nil, func(a []privateCarryWindow) []privateCarryWindow { a[2].Start = 132; a[1].End = 132; return a }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := checkRequiredParagraphWindows(&plan, p.Captions, tc.alter(append([]privateCarryWindow(nil), ws...)))
			var pending *missingEditorialAssets
			if tc.missing != nil {
				if !errors.As(got, &pending) || !slices.Equal(pending.cues, tc.missing) {
					t.Fatalf("expected precisely the remaining cues %v, got %v", tc.missing, got)
				}
			} else if got == nil || errors.As(got, &pending) || !strings.Contains(got.Error(), tc.needle) {
				t.Fatalf("expected hard rejection %q, got %v", tc.needle, got)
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
	plan := paragraphVisualPlan{Schema: paragraphEditorialSchema, SourceSHA: p.SourceSHA256, CaptionSHA: sha, RuleSHA: rule.Selection.Digest}
	bind := func(beat paragraphVisualBeat) {
		t.Helper()
		plan.Beats = []paragraphVisualBeat{beat}
		ref, e := saveJSON(ctx, store, plan)
		if e != nil {
			t.Fatal(e)
		}
		r.ParagraphEvidence = &ref
	}
	bind(paragraphVisualBeat{FirstCue: 0, LastCue: 1, Goal: "Explain the flow", Reason: "Show consecutive flow states", Visual: "required_progression", Family: "flow", RevealCues: []int{0, 1}, MinHold: 24})
	slots := []sceneSlot{{StartFrame: 0, EndFrame: 90}}
	var pending *missingEditorialAssets
	if _, _, err := productionCarry(ctx, store, &r, directorClock{Cues: cues}, &rule, slots); !errors.As(err, &pending) || !slices.Equal(pending.cues, []int{0, 1}) {
		t.Fatalf("missing assets did not stop planning: %v", err)
	}
	required, err := sceneBaseDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	bind(paragraphVisualBeat{FirstCue: 0, LastCue: 1, Goal: "Let the narrator explain", Reason: "Use presenter for setup", Visual: "presenter"})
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

func TestCurrentEditorialInputsRejectOldRecords(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	edit := videoingest.EditingPlan{SourceSHA256: strings.Repeat("a", 64),
		Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 42, Text: "The gate closes."}}}
	stamp, err := captionClockSHA(edit.Captions)
	if err != nil {
		t.Fatal(err)
	}
	rule := ruleEvidence{Selection: templaterules.Resolved{Digest: strings.Repeat("b", 64)}}
	record := hfPlanRecord{Plan: edit, DirectorPolicy: audienceSkillStoryboardPolicy}
	if _, err := readParagraphVisualPlan(ctx, store, record, &rule); err == nil {
		t.Fatal("director replay treated a missing current plan as optional")
	}
	p := paragraphVisualPlan{Schema: paragraphEditorialSchema, SourceSHA: edit.SourceSHA256, CaptionSHA: stamp,
		RuleSHA: rule.Selection.Digest, Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 0, Goal: "Introduce the gate", Reason: "Keep an uncluttered presenter", Visual: "presenter"}}}
	if err := validateParagraphVisualPlan(p, edit, rule.Selection.Digest); err != nil {
		t.Fatal(err)
	}
	p.Schema = "agentfactory.paragraph-visual-plan/v1"
	ref, err := saveJSON(ctx, store, p)
	if err != nil {
		t.Fatal(err)
	}
	record.ParagraphEvidence = &ref
	if _, err := readParagraphVisualPlan(ctx, store, record, &rule); err == nil {
		t.Fatal("old plan was accepted through the same reader as new runs")
	}
	legacy, err := saveJSON(ctx, store, map[string]any{"schema": "asset/v1", "paragraph_visual_plan": ref})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readFineAssetEvidence(ctx, store, legacy); err == nil || !strings.Contains(err.Error(), "paragraph_visual_plan") {
		t.Fatalf("old asset receipt must not silently discard the legacy plan field: %v", err)
	}
}
