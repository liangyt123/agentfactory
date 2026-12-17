package videoingest

import (
	"strings"
	"testing"
)

func TestCaptionRevisionPreservesTimingAndAcceptsLLMNumberCorrection(t *testing.T) {
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 2000, Frames: 60, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "陕迪80%"}}}
	corrected, err := ApplyCaptionText(p, []string{"闪迪80%"})
	if err != nil || corrected.Captions[0].StartFrame != p.Captions[0].StartFrame || corrected.Captions[0].EndFrame != p.Captions[0].EndFrame || p.Captions[0].Text != "陕迪80%" {
		t.Fatal(corrected, err)
	}
	corrected, err = ApplyCaptionText(p, []string{"闪迪18%"})
	if err != nil || corrected.Captions[0].Text != "闪迪18%" {
		t.Fatal("LLM numeric correction was blocked", corrected, err)
	}
}
