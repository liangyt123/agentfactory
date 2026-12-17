package finevisual

import "testing"

func TestRhythmScreenRejectsLongStaticIntervals(t *testing.T) {
	ref := Rhythm{Samples: 100, LowPermille: 200, LongestLowMS: 1000}
	if RhythmScreen(ref, Rhythm{Samples: 100, LowPermille: 700, LongestLowMS: 9000}) {
		t.Fatal("static output passed")
	}
	if !RhythmScreen(ref, Rhythm{Samples: 100, LowPermille: 300, LongestLowMS: 2000}) {
		t.Fatal("matching screening envelope failed")
	}
}
