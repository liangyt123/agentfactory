package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestTemplateRepairTargetsLocalizePixelIssue(t *testing.T) {
	p := videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 150}, {StartFrame: 150, EndFrame: 300}}}
	r := finevisual.Rhythm{Samples: 100, LowPermille: 100, LongestLowMS: 250}
	a := templateFineAttempt{Rhythm: r, Visual: finevisual.Report{Observations: []finevisual.Observation{{Sample: finevisual.Sample{Frame: 160}, Issues: []string{"caption_missing"}}}}}
	got := templateRepairTargets(p, a, r, cadenceGate)
	if len(got) != 1 || !got[1] {
		t.Fatal(got)
	}
}

func TestTemplateObjectiveFailuresDoNotPassEditorial(t *testing.T) {
	ref := finevisual.Rhythm{Samples: 100, LowPermille: 100, LongestLowMS: 250}
	a := templateFineAttempt{Rhythm: ref, Visual: finevisual.Report{Passed: true}}
	cases, skipped := a.screenCases(ref, 1, cadenceGate)
	if skipped || !cases[0].Passed || !cases[1].Passed || cases[2].Passed {
		t.Fatal("passing objective measures must not satisfy the unobserved editorial gate", cases, skipped)
	}
	a.Visual.Passed = false
	cases, skipped = a.screenCases(ref, 1, cadenceGate)
	if !skipped || cases[1].Passed || cases[2].Passed {
		t.Fatal("failed pixel check must short-circuit expensive editorial review", cases, skipped)
	}
	a.Visual.Passed = true
	a.Rhythm.LowPermille = 900
	cases, skipped = a.screenCases(ref, 1, cadenceGate)
	if !skipped || cases[0].Passed || cases[2].Passed {
		t.Fatal("failed rhythm check must short-circuit expensive editorial review", cases, skipped)
	}
}

func TestFixedRuleCadenceReportsMeasuredMismatchButRequiresReview(t *testing.T) {
	referenceSHA, videoSHA := strings.Repeat("a", 64), strings.Repeat("b", 64)
	ref := finevisual.Rhythm{SourceSHA: referenceSHA, Samples: 100, LowPermille: 182, LongestLowMS: 250}
	a := templateFineAttempt{Rhythm: finevisual.Rhythm{SourceSHA: videoSHA, Samples: 100, LowPermille: 422, LongestLowMS: 4500}, Visual: finevisual.Report{Passed: true, VideoSHA: videoSHA}}
	if finevisual.RhythmScreen(ref, a.Rhythm) {
		t.Fatal("fixture must still miss the unchanged numeric band")
	}
	cases, skipped := a.screenCases(ref, 1, cadenceDiagnostic)
	if skipped || cases[0].ID != "rhythm_evidence" || !cases[0].Passed || !cases[1].Passed || cases[2].Passed {
		t.Fatal("numeric difference either blocked review or was incorrectly accepted as a verdict", cases, skipped)
	}
	v := cadencePassSceneFixture()
	a.Editorial = []sceneVisualVerdict{v}
	cases, skipped = a.screenCases(ref, 1, cadenceDiagnostic)
	if skipped || !cases[2].Passed {
		t.Fatal("actual editorial pass should not be overruled by a number", cases, skipped)
	}
	a.Editorial[0].Continuity = "repair"
	if cases, _ = a.screenCases(ref, 1, cadenceDiagnostic); cases[2].Passed {
		t.Fatal("continuity rejection was bypassed")
	}
	a.Editorial[0] = v
	a.Editorial[0].Samples = nil
	if cases, _ = a.screenCases(ref, 1, cadenceDiagnostic); cases[2].Passed {
		t.Fatal("unbound reviewer verdict was accepted")
	}
	a.Editorial[0] = v
	a.Visual.Passed = false
	if cases, skipped = a.screenCases(ref, 1, cadenceDiagnostic); !skipped || cases[1].Passed || cases[2].Passed {
		t.Fatal("failed objective visibility should still block")
	}
	a.Visual.Passed = true
	a.Rhythm.SourceSHA = referenceSHA
	if cases, skipped = a.screenCases(ref, 1, cadenceDiagnostic); !skipped || cases[0].Passed || cases[2].Passed {
		t.Fatal("measurement from the wrong media was accepted")
	}
	a.Rhythm.SourceSHA = videoSHA
	a.Rhythm.Windows = []finevisual.RhythmWindow{{StartMS: 0, EndMS: 5000, LowPermille: 900}}
	if targets := templateRepairTargets(videoingest.SceneProgram{Scenes: []videoingest.Scene{{EndFrame: 150}}}, a, ref, cadenceDiagnostic); len(targets) != 0 {
		t.Fatalf("numeric difference alone scheduled a repair: %v", targets)
	}
}

func cadencePassSceneFixture() sceneVisualVerdict {
	return sceneVisualVerdict{Scene: 0, Samples: []string{strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64)},
		Composition: "pass", Relevance: "pass", Legibility: "pass", Style: "pass", Motion: "pass", Sound: "pass", Continuity: "pass", Reason: "Checked the actual scene and original narration."}
}

func TestFixedSceneReviewPreservesScopedStillAndWAVFallback(t *testing.T) {
	items := []sceneVisualVerdict{cadencePassSceneFixture(), cadencePassSceneFixture()}
	items[1].Scene = 1
	scenes := []videoingest.Scene{{EndFrame: 60}, {StartFrame: 60, EndFrame: 120,
		Layers: []videoingest.SceneLayer{{Kind: "shape", Box: videoingest.SceneBox{Entry: 8}}}}}
	limitFixedSceneReviewEvidence(items, scenes, false)
	if !cadenceDiagnostic.editorialPassed(items[:1], 1) || items[1].Motion != "uncertain" ||
		items[1].Continuity != "uncertain" || items[1].Sound != "pass" {
		t.Fatalf("scoped fallback must neither invent inter-frame motion nor reject adequate audio/still evidence: %+v", items)
	}
	items[1].Motion = "repair"
	limitFixedSceneReviewEvidence(items, scenes, false)
	if items[1].Motion != "repair" {
		t.Fatal("an observed editor rejection became an unadjudicated fallback")
	}
}
