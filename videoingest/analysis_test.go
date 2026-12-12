package videoingest

import "testing"

func TestTemplateEvaluationRejectsTrainingSourceAndDetectsDrift(t *testing.T) {
	base := Template{SourceSHA256: "a", Provider: "fixture", Samples: 4, MedianShotMS: 3000,
		Layouts: []LayoutFrequency{{Layout: "presenter", Count: 2}, {Layout: "chart", Count: 2}}}
	held := base
	if _, err := CompareTemplates(base, held); err == nil {
		t.Fatal("same-source evaluation accepted")
	}
	held.SourceSHA256 = "b"
	out, err := CompareTemplates(base, held)
	if err != nil || out.Status != "candidate_structure_match" {
		t.Fatalf("matching candidate structure: %+v %v", out, err)
	}
	held.Layouts = []LayoutFrequency{{Layout: "animation", Count: 4}}
	out, err = CompareTemplates(base, held)
	if err != nil || out.Status != "failed" {
		t.Fatalf("layout drift not detected: %+v %v", out, err)
	}
}

func TestVisionRejectsUnsupportedLayout(t *testing.T) {
	if validateVision(VisionResult{Layout: "invented"}) == nil {
		t.Fatal("unknown layout accepted")
	}
	if validateVision(VisionResult{Layout: "unknown"}) != nil {
		t.Fatal("explicit unknown should be preserved")
	}
}
