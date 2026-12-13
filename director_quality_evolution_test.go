package main

import (
	"reflect"
	"testing"
)

func TestQualityContinuationPolicy(t *testing.T) {
	b := qualityPair{Value: 0, Fit: qualityProbe{Passed: true, Errors: qualityDistance{Tone: 30, Edge: 120}, Motion: 90}, Regression: qualityProbe{Passed: true, Errors: qualityDistance{Tone: 60, Edge: 110}, Motion: 19}}
	better := b
	better.Value = 500
	better.Fit.Errors.Tone = 20
	better.Regression.Errors.Edge = 90
	if !qualitySafe(better, b) || qualityScore(better) >= qualityScore(b) {
		t.Fatal("safe paired improvement rejected")
	}
	regress := better
	regress.Regression.Errors.Tone = 61
	if qualitySafe(regress, b) {
		t.Fatal("single-component regression accepted")
	}
	motion := better
	motion.Fit.Motion = 111
	if qualitySafe(motion, b) {
		t.Fatal("motion guard bypassed")
	}
	hard := better
	hard.Regression.Passed = false
	if qualitySafe(hard, b) {
		t.Fatal("hard-gate failure accepted")
	}
	tried := map[int]bool{0: true}
	if got := qualityNext(0, tried, true); !reflect.DeepEqual(got, []int{500, 1000}) {
		t.Fatalf("unexpected first search: %v", got)
	}
	if got := qualityNext(500, tried, true); !reflect.DeepEqual(got, []int{250, 750}) {
		t.Fatalf("unexpected next search: %v", got)
	}
	if got := qualityNext(500, tried, true); len(got) != 0 {
		t.Fatalf("repeated search: %v", got)
	}
	if got := qualityNext(500, map[int]bool{}, false); len(got) != 0 {
		t.Fatal("generated without a measured gap")
	}
}
