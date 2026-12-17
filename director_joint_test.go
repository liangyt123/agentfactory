package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestJointSelectionRejectsCaptionRegression(t *testing.T) {
	all := map[string][]jointObservation{}
	for _, arm := range jointArms {
		a, b := jointObservation{ID: "1", Passed: true, Loss: 100, VideoSHA: strings.Repeat("a", 64), Frames: 10}, jointObservation{ID: "2", Passed: true, Loss: 100, VideoSHA: strings.Repeat("b", 64), Frames: 10}
		switch arm {
		case "curve-post":
			a.Loss, b.Loss = 30, 40
		case "smooth-pre":
			a.Loss, b.Loss = 1, 1
			a.Passed = false
		case "curve-pre":
			a.Loss, b.Loss = 0, 0
			b.Passed = false
		}
		all[arm] = []jointObservation{a, b}
	}
	raw, _ := json.Marshal(all)
	got, e := jointSelect(raw, []int{1, 2})
	if e != nil || got != "curve-post" {
		t.Fatal(got, e)
	}
	if _, e = jointSelect(raw, []int{2, 1}); e == nil {
		t.Fatal("wrong sample identities accepted")
	}
	all["curve-post"][1].Loss = 101
	raw, _ = json.Marshal(all)
	got, e = jointSelect(raw, []int{1, 2})
	if e != nil || got != jointBaseline {
		t.Fatal(got, e)
	}
}
