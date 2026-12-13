package main

import "testing"

func TestRouteEvolutionFeedbackAndNovelty(t *testing.T) {
	rows := []routeEvolutionRow{{Candidate: routeCandidate{ID: "layered"}, Render: routeProbeReceipt{VideoSHA: "sha"}}}
	v := routeReview{Access: "stills_only", Items: []routeVerdict{{ID: "layered", SHA: "sha", Composition: "repair", Causality: "repair", Style: "uncertain", Motion: "uncertain", Sound: "uncertain", Continuity: "uncertain", Reason: "Unexplained relation"}}}
	if err := routeReviewValid(v, rows); err != nil {
		t.Fatal(err)
	}
	knowledge := map[string]bool{"cue_level_timing": true, "motion_metric_regression": true, "persistent_anchor_layers": true}
	next := routeNext(v, map[string]bool{}, knowledge)
	if len(next) != 2 || next[0].Program.Layout == next[1].Program.Layout {
		t.Fatal("missing competing scene programs")
	}
	if len(routeNext(v, map[string]bool{next[0].ID: true, next[1].ID: true}, knowledge)) != 0 {
		t.Fatal("repeated exhausted mechanism")
	}
	v.Items[0].Sound = "pass"
	if routeReviewValid(v, rows) == nil {
		t.Fatal("stills certified sound")
	}
	v.Items[0].Sound = "uncertain"
	v.Items[0].SHA = "wrong"
	if routeReviewValid(v, rows) == nil {
		t.Fatal("wrong video binding accepted")
	}
	v.Items[0].SHA = "sha"
	delete(knowledge, "persistent_anchor_layers")
	if len(routeNext(v, map[string]bool{}, knowledge)) != 1 {
		t.Fatal("unretrieved mechanism was proposed")
	}
	delete(knowledge, "cue_level_timing")
	if len(routeNext(v, map[string]bool{}, knowledge)) != 0 {
		t.Fatal("missing cue knowledge ignored")
	}
	knowledge["cue_level_timing"] = true
	v.Items[0].Style = "repair"
	if len(routeNext(v, map[string]bool{}, knowledge)) != 0 {
		t.Fatal("failed material route kept tuning")
	}
}
