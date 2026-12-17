package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestRoughCutReviewCannotInventCandidates(t *testing.T) {
	input := []roughCutReviewInput{{Candidate: videoingest.CutCandidate{ID: "cut-0001"}}}
	out := roughCutReviewBatch{Items: []roughCutReviewItem{{ID: "cut-0001", Decision: "suggest_delete", Reason: "earlier take superseded"}}}
	if err := validateRoughCutReview(input, out); err != nil {
		t.Fatal(err)
	}
	out.Items[0].ID = "invented"
	if validateRoughCutReview(input, out) == nil {
		t.Fatal("model invented a candidate")
	}
	out.Items[0].ID, out.Items[0].Decision = "cut-0001", "approved"
	if validateRoughCutReview(input, out) == nil {
		t.Fatal("model granted execution approval")
	}
}
