package main

import "testing"

func TestMechanismExpansionPolicy(t *testing.T) {
	fit := evolutionObservation{Passed: true, Error: 149}
	reg := evolutionObservation{Passed: true, Error: 38}
	a := mechanismPair{Fit: evolutionObservation{Passed: true, Error: 120}, Regression: reg}
	b := mechanismPair{Fit: evolutionObservation{Passed: true, Error: 80}, Regression: evolutionObservation{Passed: true, Error: 50}}
	if !mechanismSafe(a, fit, reg) || mechanismSafe(b, fit, reg) || mechanismNext(a, b, fit, reg) != 5 {
		t.Fatal("unsafe combination")
	}
	b.Regression = reg
	if mechanismNext(a, b, fit, reg) != 3 {
		t.Fatal("no joint experiment")
	}
	a.Fit.Passed = false
	b.Fit.Passed = false
	if mechanismNext(a, b, fit, reg) != 4 {
		t.Fatal("no bounded alternative")
	}
}
