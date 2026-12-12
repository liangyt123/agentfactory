package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/productioncycle"
)

func TestFineVisualScore(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    fineVisual
		pass bool
		loss int
		bad  bool
	}{
		{"clean", fineVisual{"hash", []string{}}, true, 0, false},
		{"style", fineVisual{"hash", []string{"style_mismatch"}}, true, 1, false},
		{"unreadable", fineVisual{"hash", []string{"caption_unreadable"}}, false, 1, false},
		{"occluded", fineVisual{"hash", []string{"subject_occluded"}}, false, 1, false},
		{"missing", fineVisual{"hash", nil}, false, 0, true},
		{"wrong output", fineVisual{"other", []string{}}, false, 0, true},
		{"duplicate", fineVisual{"hash", []string{"style_mismatch", "style_mismatch"}}, false, 0, true},
		{"unknown", fineVisual{"hash", []string{"invented"}}, false, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pass, loss, err := fineVisualScore(tc.v, "hash")
			if (err != nil) != tc.bad || pass != tc.pass || loss != tc.loss {
				t.Fatal(pass, loss, err)
			}
		})
	}
}

func TestFineRuntimeDecision(t *testing.T) {
	p := []productioncycle.RuntimePair{
		{ID: "one", BaselinePassed: true, CandidatePassed: true, BaselineLoss: 1},
		{ID: "two", BaselinePassed: true, CandidatePassed: true},
	}
	if got := productioncycle.DecideRuntimePairs(p, 2, false); got != "promote" {
		t.Fatal(got)
	}
	p[1].CandidatePassed = false
	if got := productioncycle.DecideRuntimePairs(p, 2, false); got != "retain_active" {
		t.Fatal(got)
	}
	if got := productioncycle.DecideRuntimePairs(p, 2, true); got != "rollback" {
		t.Fatal(got)
	}
	p[0].BaselinePassed = false
	if got := productioncycle.DecideRuntimePairs(p, 2, true); got != "retain_active" {
		t.Fatal(got)
	}
	if got := productioncycle.DecideRuntimePairs(p[:1], 2, true); got != "incomplete" {
		t.Fatal(got)
	}
}

func TestFineTrainingChoice(t *testing.T) {
	if got := fineNeighbors("explain"); len(got) != 3 || got[0] != "explain-large-caption" || got[1] != "full" || got[2] != "explain-semantic" {
		t.Fatal(got)
	}
	if got := fineNeighbors("panel-large-caption"); len(got) != 2 || got[0] != "panel" || got[1] != "explain-large-caption" {
		t.Fatal(got)
	}
	trial := fineTrainingTrial{Layout: "panel", Pairs: make([]finePair, 2), Decision: "promote", Metrics: []fineTrainingMetric{{Pair: productioncycle.RuntimePair{ID: "a", BaselinePassed: false, CandidatePassed: true, BaselineLoss: 1}}, {Pair: productioncycle.RuntimePair{ID: "b", BaselinePassed: true, CandidatePassed: true}}}}
	if got := fineTrainingChoice([]fineTrainingTrial{trial}); got != "panel" {
		t.Fatal(got)
	}
	trial.Metrics[1].Pair.CandidatePassed = false
	if got := fineTrainingChoice([]fineTrainingTrial{trial}); got != "" {
		t.Fatal("regression accepted", got)
	}
}

func TestFineSemanticNeighbors(t *testing.T) {
	got := fineNeighbors("explain-semantic-large-caption")
	if len(got) != 2 || got[0] != "explain-semantic" || got[1] != "explain-large-caption" {
		t.Fatal(got)
	}
}
