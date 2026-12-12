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
	v := sceneVisualVerdict{Scene: 0, Samples: []string{"hash1", "hash2"}, Composition: "pass", Relevance: "pass", Legibility: "pass", Style: "uncertain", Reason: "unknown"}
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
