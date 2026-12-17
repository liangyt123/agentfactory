package productioncycle

import "testing"

func TestRuntimePairsFailClosedAndRollback(t *testing.T) {
	pairs := []RuntimePair{{ID: "a", BaselinePassed: true, CandidatePassed: true, BaselineLoss: 1}, {ID: "b", BaselinePassed: true, CandidatePassed: true}}
	if got := DecideRuntimePairs(pairs, 2, false); got != "promote" {
		t.Fatal(got)
	}
	pairs[1].CandidatePassed = false
	if got := DecideRuntimePairs(pairs, 2, true); got != "rollback" {
		t.Fatal(got)
	}
	pairs[1].ID = "a"
	if got := DecideRuntimePairs(pairs, 2, true); got != "incomplete" {
		t.Fatal(got)
	}
}
