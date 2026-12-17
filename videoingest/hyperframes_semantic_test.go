package videoingest

import "testing"

func TestSemanticEditingCardReconstruction(t *testing.T) {
	p := EditingPlan{Frames: 300, Layout: "explain-semantic", Captions: []EditingCaption{{StartFrame: 30, EndFrame: 70, Text: "因此风险需要关注"}}}
	cards, err := semanticEditingCards(p)
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	p.Cards = cards
	if !validateSemanticEditingCards(p) {
		t.Fatal("valid card rejected")
	}
	p.Cards[0].StartFrame++
	if validateSemanticEditingCards(p) {
		t.Fatal("changed timing accepted")
	}
}
