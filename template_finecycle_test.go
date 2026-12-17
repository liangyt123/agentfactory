package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestTemplateRepairTargetsLocalizePixelIssue(t *testing.T) {
	p := videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 150}, {StartFrame: 150, EndFrame: 300}}}
	r := finevisual.Rhythm{Samples: 100, LowPermille: 100, LongestLowMS: 250}
	a := templateFineAttempt{Rhythm: r, Visual: finevisual.Report{Observations: []finevisual.Observation{{Sample: finevisual.Sample{Frame: 160}, Issues: []string{"caption_missing"}}}}}
	got := templateRepairTargets(p, a, r)
	if len(got) != 1 || !got[1] {
		t.Fatal(got)
	}
}

func TestTemplateObjectiveFailuresDoNotPassEditorial(t *testing.T) {
	ref := finevisual.Rhythm{Samples: 100, LowPermille: 100, LongestLowMS: 250}
	a := templateFineAttempt{Rhythm: ref, Visual: finevisual.Report{Passed: true}}
	cases, skipped := a.screenCases(ref, 1)
	if skipped || !cases[0].Passed || !cases[1].Passed || cases[2].Passed {
		t.Fatal("passing objective measures must not satisfy the unobserved editorial gate", cases, skipped)
	}
	a.Visual.Passed = false
	cases, skipped = a.screenCases(ref, 1)
	if !skipped || cases[1].Passed || cases[2].Passed {
		t.Fatal("failed pixel check must short-circuit expensive editorial review", cases, skipped)
	}
	a.Visual.Passed = true
	a.Rhythm.LowPermille = 900
	cases, skipped = a.screenCases(ref, 1)
	if !skipped || cases[0].Passed || cases[2].Passed {
		t.Fatal("failed rhythm check must short-circuit expensive editorial review", cases, skipped)
	}
}
