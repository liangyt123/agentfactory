package main

import (
	"context"
	"strconv"
	"testing"
)

func TestSemanticPlanningLinksDistantEvidence(t *testing.T) {
	inv := Inventory{}
	for i := 0; i <= semanticWindowObjects; i++ {
		inv.Objects = append(inv.Objects, Object{ID: strconv.Itoa(i + 1), Text: "original"})
	}
	local := func(_ context.Context, window Inventory) (semanticWindowPlan, error) {
		p := semanticWindowPlan{Units: []semanticRange{{1, 1, "movement", "product"}}}
		if len(window.Objects) > 1 {
			p.Units = append(p.Units, semanticRange{2, len(window.Objects), "other", "instruction"})
		}
		return p, nil
	}
	global := func(_ context.Context, units []semanticUnit) (semanticTopicPlan, error) {
		if len(units) != 3 {
			t.Fatalf("unexpected units: %d", len(units))
		}
		return semanticTopicPlan{Topics: []semanticTopic{{"movement", []int{3, 1}, []int{2}}, {"other", []int{2}, nil}}}, nil
	}
	p, chunks, err := planSemantics(context.Background(), inv, local, global)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Topics) != 2 || len(chunks[0].Objects) != 2 || !sameObject(chunks[0].Objects[0], inv.Objects[0]) || !sameObject(chunks[0].Objects[1], inv.Objects[semanticWindowObjects]) {
		t.Fatal("distant evidence was not grouped in source order")
	}
	if err := validateAnalysisChunks(inv, chunks); err != nil {
		t.Fatal(err)
	}
	chunks[0].Objects[0].Text = "altered"
	if err := validateAnalysisChunks(inv, chunks); err == nil {
		t.Fatal("altered evidence accepted")
	}
}

func TestSemanticPlanRejectsCoverageAndLinkErrors(t *testing.T) {
	for _, ranges := range [][]semanticRange{
		{{1, 1, "topic", "product"}},
		{{1, 2, "topic", "product"}, {2, 2, "topic", "instruction"}},
		{{1, 2, "topic", "fabricated-kind"}},
	} {
		if validateWindowPlan(semanticWindowPlan{ranges}, 2) == nil {
			t.Fatal("invalid semantic ranges accepted", ranges)
		}
	}
	for _, topics := range [][]semanticTopic{
		{{"topic", []int{1}, nil}},
		{{"topic", []int{1, 1, 2}, nil}},
		{{"topic", []int{1, 2}, []int{2}}},
	} {
		if validateTopicPlan(semanticTopicPlan{topics}, 2) == nil {
			t.Fatal("invalid topic plan accepted", topics)
		}
	}
}
