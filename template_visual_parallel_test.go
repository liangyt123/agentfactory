package main

import "testing"

func TestOrderedSceneReviewsRejectIncompleteOrRepeatedResults(t *testing.T) {
	valid := [][]sceneVisualVerdict{{{Scene: 2}, {Scene: 0}}, {{Scene: 1}}}
	got, err := orderedSceneReviews(valid, 3)
	if err != nil || len(got) != 3 || got[0].Scene != 0 || got[2].Scene != 2 {
		t.Fatalf("scene IDs were not normalized to source order: %v, %v", got, err)
	}
	for _, items := range [][][]sceneVisualVerdict{
		{{{Scene: 0}}, {{Scene: 2}}}, {{{Scene: 0}, {Scene: 1}}, {{Scene: 1}}},
		{{{Scene: 0}, {Scene: 1}, {Scene: 3}}},
	} {
		if _, err := orderedSceneReviews(items, 3); err == nil {
			t.Fatalf("accepted incomplete or repeated scene results: %v", items)
		}
	}
}
