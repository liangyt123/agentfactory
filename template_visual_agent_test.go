package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecisionAttachmentCannotBeChanged(t *testing.T) {
	dir := t.TempDir()
	a, err := stageDecisionMedia(dir, []decisionMedia{{Bytes: []byte("fixture"), Type: "image/jpeg", Role: "test"}})
	if err != nil || checkDecisionMedia(dir, a) != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, a[0].Name), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if checkDecisionMedia(dir, a) == nil {
		t.Fatal("changed image accepted")
	}
}

func TestVisualReviewRequiresAllSceneEvidence(t *testing.T) {
	want := map[int][]string{0: {"hash1", "hash2"}}
	v := sceneVisualVerdict{Scene: 0, Samples: []string{"hash1", "hash2"}, Composition: "pass", Relevance: "pass", Legibility: "pass", Style: "uncertain", Motion: "pass", Sound: "pass", Continuity: "pass", Reason: "unknown"}
	if err := validateSceneVerdicts([]sceneVisualVerdict{v}, want); err != nil || v.passed() {
		t.Fatal(err)
	}
	v.Samples[0] = "different"
	if validateSceneVerdicts([]sceneVisualVerdict{v}, want) == nil {
		t.Fatal("unbound image accepted")
	}
}

func TestReferenceResearchCoverage(t *testing.T) {
	if validateVisualFindings([]visualFinding{{Samples: []int{0}, Observation: "object", Transfer: "layer"}}, 2) == nil {
		t.Fatal("missing reference sample accepted")
	}
}

func TestVisualResearchRequiresBoundedCandidateConclusion(t *testing.T) {
	findings := []visualFinding{
		{Samples: []int{0}, Observation: "A clear lower caption band is visible.", Transfer: "Keep critical graphics above the lower caption band",
			Applicability: []string{"presenter-led"}, Predictions: []string{"the graphic remains legible during speech"},
			Falsifiers: []string{"the graphic overlaps a caption"}},
		{Samples: []int{1}, Observation: "A chart occupies the center.", Transfer: "Keep the chart centered",
			Applicability: []string{"full-screen-graphic"}, Predictions: []string{"the chart remains the dominant element"},
			Falsifiers: []string{"a competing element dominates the chart"}},
	}
	if err := validateVisualFindings(findings, 2); err != nil {
		t.Fatalf("source-bound candidate conclusions should validate: %v", err)
	}
	findings[0].Transfer = ""
	if validateVisualFindings(findings, 2) == nil {
		t.Fatal("empty candidate conclusion was accepted")
	}
}

func TestEditorialGateRejectsUnheardAudio(t *testing.T) {
	v := sceneVisualVerdict{Scene: 0, Samples: []string{"image", "clip"}, Composition: "pass", Relevance: "pass", Legibility: "pass", Style: "pass", Motion: "pass", Sound: "uncertain", Continuity: "pass", Reason: "audio not inspected"}
	if v.passed() || visualVerdictsPassed([]sceneVisualVerdict{v}, 1) {
		t.Fatal("unheard audio passed")
	}
	if validateSceneVerdicts([]sceneVisualVerdict{v}, map[int][]string{0: {"image", "clip"}}) != nil {
		t.Fatal("uncertainty must be a valid failing verdict")
	}
}
