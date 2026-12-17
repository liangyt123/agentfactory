package videoingest

import (
	"strings"

	"github.com/liangyt123/agentfactory/fineedit"
)

func editingSemantic(layout string) bool {
	return strings.TrimSuffix(layout, "-large-caption") == "explain-semantic"
}
func editingCaptionCues(p EditingPlan) []fineedit.Cue {
	out := make([]fineedit.Cue, 0, len(p.Captions))
	for _, c := range p.Captions {
		out = append(out, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	return out
}
func semanticEditingCards(p EditingPlan) ([]EditingCard, error) {
	cards, err := fineedit.Plan(p.Frames, editingCaptionCues(p))
	if err != nil {
		return nil, err
	}
	out := make([]EditingCard, 0, len(cards))
	for _, c := range cards {
		out = append(out, EditingCard{StartFrame: c.Start, EndFrame: c.End, Text: c.Text})
	}
	return out, nil
}

// EditingDiscourseAssessment is scoped to explanatory layouts. It measures
// lexical opportunities and reading time, not factual accuracy or aesthetics.
func EditingDiscourseAssessment(p EditingPlan) (fineedit.Assessment, error) {
	cards := make([]fineedit.Cue, 0, len(p.Cards))
	for _, c := range p.Cards {
		cards = append(cards, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	return fineedit.Assess(p.Frames, editingCaptionCues(p), cards)
}

// Reconstruct semantic cards on every validation, including HTML compilation.
// This prevents editing plan JSON from substituting an invented excerpt or time.
func validateSemanticEditingCards(p EditingPlan) bool {
	want, err := semanticEditingCards(p)
	if err != nil || len(want) != len(p.Cards) {
		return false
	}
	for i, c := range want {
		if c != p.Cards[i] {
			return false
		}
	}
	return true
}
