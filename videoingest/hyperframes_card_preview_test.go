package videoingest

import (
	"strings"
	"testing"
)

func TestHostCardDoesNotChangeCaptionOrAudioClock(t *testing.T) {
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 5000, Frames: 150, FPS: 30, Width: 720, Height: 1280, Layout: "full",
		Captions: []EditingCaption{{StartFrame: 29, EndFrame: 91, Text: "Caption remains"}}, DataCardPreview: &DataCardPreview{Start: 30, End: 90}}
	h, e := CompileHyperFrames(p)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{
		"opacity:0},1.000000)", "opacity:0.2},1.133333)", "opacity:1.0},1.266666)", "opacity:1},3.000000)",
		`data-start="0.966667" data-duration="2.066667"`, "Caption remains", "不含数值",
	} {
		if !strings.Contains(h, s) {
			t.Fatal("host card gate changed:", s)
		}
	}
	if strings.Count(h, `data-has-audio="true"`) != 1 {
		t.Fatal("non-unique audio")
	}
	p.SceneProgram = &SceneProgram{}
	if _, e := CompileHyperFrames(p); e == nil {
		t.Fatal("model and host both own card")
	}
}
