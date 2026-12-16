package main

import (
	"reflect"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestASRFocusPlanGroupsAllFlaggedWithoutDroppingWords(t *testing.T) {
	var words []videoingest.SpeechWord
	for i := 0; i < 7; i++ {
		a := float64(i*3 + 1)
		words = append(words, videoingest.SpeechWord{Start: a, End: a + 0.5, Text: "词", Probability: .5})
	}
	segs := []videoingest.SpeechSegment{{Start: 0, End: 24, Words: words}}
	plans := rankedASRFocusPlans(segs)
	if len(plans) != 2 || plans[0].ID != "priority" || len(plans[0].Targets) != 4 ||
		plans[1].ID != "all_flagged" || plans[1].Batches != 2 || !reflect.DeepEqual(plans[1].Targets, []int{0, 1, 2, 3, 4, 5, 6}) {
		t.Fatalf("unexpected host plans: %+v", plans)
	}
	picked, err := asrChoiceWithFocus(asrWindowChoice{Choice: "uncertain", Focus: "all_flagged"}, plans)
	if err != nil {
		t.Fatal(err)
	}
	base := videoingest.Speech{Segments: segs}
	win := asrWindow{First: 0, End: 1, StartMS: 0, EndMS: 24000}
	probes, err := groupedFocusASRWindows(base, win, picked.FocusWords)
	if err != nil || len(probes) <= maxASRFocusProbes || len(probes) > maxASRFocusProbes*2 {
		t.Fatalf("expected two bounded groups, got %d: %v", len(probes), err)
	}
	if _, err := asrChoiceWithFocus(asrWindowChoice{Choice: "uncertain", Focus: "invented"}, plans); err == nil {
		t.Fatal("accepted a focus plan not provided by the host")
	}
	if err := decodeDecision([]byte(`{"window":0,"choice":"uncertain","reason":"test","focus_plan":["priority","all_flagged"]}`), &asrWindowChoice{}); err == nil {
		t.Fatal("accepted multiple focus selections")
	}
}

func TestASRFocusPlanDoesNotDropCompulsoryLongWords(t *testing.T) {
	var words []videoingest.SpeechWord
	for i := 0; i < 5; i++ {
		a := float64(i * 3)
		words = append(words, videoingest.SpeechWord{Start: a, End: a + 1.25, Text: "词", Probability: .99})
	}
	plans := rankedASRFocusPlans([]videoingest.SpeechSegment{{Words: words}})
	if len(plans) == 0 || len(plans[0].Targets) != 5 || plans[0].Batches != 2 {
		t.Fatalf("compulsory long words were dropped: %+v", plans)
	}
}
