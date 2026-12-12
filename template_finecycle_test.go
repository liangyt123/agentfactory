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
