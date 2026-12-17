package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestSkillOptJoinsExactApprovedSpeechAndRenderedParagraph(t *testing.T) {
	p := paragraphVisualPlan{Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 1, Visual: "presenter"}}}
	record := hfPlanRecord{Plan: videoingest.EditingPlan{
		Captions: []videoingest.EditingCaption{
			{StartFrame: 0, EndFrame: 20, Text: "Earlier context"},
			{StartFrame: 20, EndFrame: 65, Text: "Liquid enters the filter."},
		},
		SceneProgram: &videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 25, EndFrame: 60}}},
	}}
	a := templateFineAttempt{Visual: finevisual.Report{Passed: true}, Editorial: []sceneVisualVerdict{{
		Scene: 0, Samples: []string{"measured-frame"}, Relevance: "repair", Sound: "pass",
	}}}
	check := func(want bool) {
		t.Helper()
		gaps := skillOptGaps(record, p, a)
		if !want && len(gaps) != 0 {
			t.Fatalf("should not train from %+v", gaps)
		}
		if want && (len(gaps) != 1 || len(gaps[0].CueExcerpt) != 1 || gaps[0].CueExcerpt[0] != "Liquid enters the filter.") {
			t.Fatalf("expected only the spoken cue in the measured scene: %+v", gaps)
		}
	}
	check(true)
	p.Beats[0].Visual = "required_images"
	check(false)
	p.Beats[0].Visual = "presenter"
	record.Plan.SceneProgram.Scenes[0].Layers = []videoingest.SceneLayer{{Kind: "image"}}
	check(false)
	record.Plan.SceneProgram.Scenes[0].Layers = nil
	a.Editorial[0].Relevance = "uncertain"
	check(false)
}

func TestSkillOptIgnoresStaleAttemptAndRhythmOnlyFailure(t *testing.T) {
	dev, current := artifact.Ref{SHA256: "dev"}, artifact.Ref{SHA256: "current"}
	latest := productioncycle.Verification{Suite: dev, Candidate: current, Cases: []productioncycle.CaseResult{
		{ID: "rhythm_screen", Passed: true}, {ID: "sampled_visual", Passed: true}, {ID: "editorial_av"},
	}}
	report := productioncycle.Report{Development: dev, Current: current, Attempts: []productioncycle.Verification{latest}}
	if _, ok := latestEditorialFailure(report); !ok {
		t.Fatal("development editorial failure should be eligible for diagnosis")
	}
	report.Attempts[0].Cases[0].Passed = false
	if _, ok := latestEditorialFailure(report); ok {
		t.Fatal("rhythm-only rejection, with editorial review skipped, is not a diagnosis")
	}
	report.Attempts[0].Cases[0].Passed = true
	report.Current = artifact.Ref{SHA256: "unreviewed-repair"}
	if _, ok := latestEditorialFailure(report); ok {
		t.Fatal("a superseded attempt must not teach the current Skill")
	}
}
