package main

import "testing"

func TestResourceWinnerRequiresNoRegressionAndImprovement(t *testing.T) {
	b := evolutionObservation{Passed: true, Error: 149}
	r := evolutionObservation{Passed: true, Error: 38}
	p := func(id, a, c int, pass bool) mechanismPair {
		return mechanismPair{ID: id, Fit: evolutionObservation{Passed: pass, Error: a}, Regression: evolutionObservation{Passed: pass, Error: c}}
	}
	for _, tc := range []struct {
		name  string
		pairs []mechanismPair
		want  int
	}{
		{"safe", []mechanismPair{p(11000, 90, 19, true), p(1350, 140, 30, true)}, 11000},
		{"regression", []mechanismPair{p(11000, 1, 39, true)}, 0},
		{"trivial", []mechanismPair{p(11000, 148, 38, true)}, 0},
		{"failed gate", []mechanismPair{p(11000, 1, 1, false)}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resourceWinner(tc.pairs, b, r); got != tc.want {
				t.Fatalf("winner %d, want %d", got, tc.want)
			}
		})
	}
}
func TestResourceProposalStrictBounds(t *testing.T) {
	var p resourceProposal
	p.ID = 1350
	p.Mechanism = "persistent_anchor_layers"
	p.Parameters.Packet = 1350
	if !validResourceProposal(p) {
		t.Fatal("valid declaration rejected")
	}
	p.Parameters.Packet = 1351
	if validResourceProposal(p) {
		t.Fatal("off-grid parameter admitted")
	}
	p.Parameters.Packet = 1350
	p.Mechanism = "arbitrary_shell"
	if validResourceProposal(p) {
		t.Fatal("unknown mechanism admitted")
	}
}
