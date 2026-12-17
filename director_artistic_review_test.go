package main

import "testing"

func TestArtisticFeedbackEvidence(t *testing.T) {
	v := sceneVisualVerdict{Scene: 0, Samples: []string{"a", "b", "c"}, Composition: "repair", Relevance: "pass", Legibility: "repair", Style: "repair", Motion: "uncertain", Sound: "uncertain", Continuity: "uncertain", Reason: "visible static evidence only"}
	expected := map[int][]string{0: {"a", "b", "c"}}
	a := artisticAnswer{Access: "stills_only", Items: []sceneVisualVerdict{v}}
	if e := validateArtisticAnswer(a, expected); e != nil {
		t.Fatal(e)
	}
	b := artisticBinding{Shots: []artisticShot{{ID: "shot-005"}}}
	if gaps := artisticGaps(a, b); len(gaps) != 6 {
		t.Fatalf("missing gap: %v", gaps)
	}
	a.Items[0].Sound = "pass"
	if validateArtisticAnswer(a, expected) == nil {
		t.Fatal("stills allowed to certify audio")
	}
	a.Items[0] = v
	a.Items[0].Samples = []string{"wrong", "b", "c"}
	if validateArtisticAnswer(a, expected) == nil {
		t.Fatal("unbound samples accepted")
	}
}
