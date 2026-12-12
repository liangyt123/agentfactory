package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRuntimePromotionAndRegression(t *testing.T) {
	base, child := artifact.Ref{SHA256: "base"}, artifact.Ref{SHA256: "child"}
	receipt := &videoingest.RoughCutReceipt{}
	speech := &videoingest.RoughCutSpeechReview{}
	ref := &artifact.Ref{}
	makeCase := func(source string, policy artifact.Ref, missed int) cutRuntimeCaseResult {
		return cutRuntimeCaseResult{SourceSHA256: source, Policy: policy, Passed: true,
			Score: cutPreferenceScore{FalseNegative: missed}, Render: receipt, Speech: speech, Transcript: ref,
			Seams: []videoingest.SeamObservation{}}
	}
	report := cutRuntimeComparison{Baseline: base, Candidate: child,
		BaselineRuns:  []cutRuntimeCaseResult{makeCase("a", base, 2), makeCase("b", base, 1)},
		CandidateRuns: []cutRuntimeCaseResult{makeCase("a", child, 1), makeCase("b", child, 0)}}
	if got := decideRuntimeComparison(report, 2, false); got != "promote" {
		t.Fatal(got)
	}
	report.CandidateRuns[1].Score.FalsePositive = 1
	if got := decideRuntimeComparison(report, 2, false); got != "retain_active" {
		t.Fatal("unsafe candidate promoted", got)
	}
	if got := decideRuntimeComparison(report, 2, true); got != "rollback" {
		t.Fatal("active regression not rolled back", got)
	}
	report.CandidateRuns[1].Speech = nil
	if got := decideRuntimeComparison(report, 2, true); got != "incomplete" {
		t.Fatal("incomplete observation changed active policy", got)
	}
	report.CandidateRuns[1].Failure = "edl_rejected"
	report.CandidateRuns[1].Passed = false
	if got := decideRuntimeComparison(report, 2, true); got != "rollback" {
		t.Fatal("observed invalid EDL must roll back when parent passes", got)
	}
}

func TestRuntimePolicyFitsOnlyUnanimousKinds(t *testing.T) {
	samples := []cutPreferenceSample{
		{source: "a", labels: map[string][]bool{"pause": {true, true, true}, "retake": {true, true, true}}},
		{source: "b", labels: map[string][]bool{"pause": {true, true}, "retake": {true, true, false}}},
	}
	kinds, err := fitRuntimeKinds(samples)
	if err != nil || len(kinds) != 1 || kinds[0] != "pause" {
		t.Fatal(kinds, err)
	}
	plan := videoingest.RoughCutPlan{Candidates: []videoingest.CutCandidate{{ID: "one", Kind: "pause"}, {ID: "two", Kind: "retake"}}}
	ids := selectRuntimeCuts(plan, cutRuntimePolicy{Kinds: kinds})
	if len(ids) != 1 || ids[0] != "one" {
		t.Fatal(ids)
	}
}
