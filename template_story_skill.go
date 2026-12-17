package main

import (
	_ "embed"
	"sort"

	"github.com/liangyt123/agentfactory/videoingest"
)

//go:embed .agents/skills/agentfactory-video-story/SKILL.md
var editorialStorySkill string

type editorialStoryCue struct {
	Index   int    `json:"cue"`
	Excerpt string `json:"approved_excerpt"`
}

// Keep beginning and ending visible to every planning batch. Excerpts are
// source orientation only, never a substitute for exact local word evidence.
func editorialStoryLandmarks(cues []videoingest.EditingCaption) []editorialStoryCue {
	const limit = 16
	var indexes []int
	if len(cues) <= limit {
		for i := range cues {
			indexes = append(indexes, i)
		}
	} else {
		indexes = []int{0, 1, len(cues) - 2, len(cues) - 1}
		for n := 1; n <= limit-4; n++ {
			indexes = append(indexes, n*(len(cues)-1)/(limit-3))
		}
		sort.Ints(indexes)
	}
	out := make([]editorialStoryCue, 0, len(indexes))
	for _, i := range indexes {
		if len(out) != 0 && i == out[len(out)-1].Index {
			continue
		}
		r := []rune(cues[i].Text)
		text := string(r[:min(len(r), 120)])
		out = append(out, editorialStoryCue{Index: i, Excerpt: text})
	}
	return out
}

type editorialStoryIntent struct {
	OpeningGoal string `json:"opening_goal"`
	OpeningCue  int    `json:"opening_cue"`
	PayoffGoal  string `json:"payoff_goal"`
	PayoffCue   int    `json:"payoff_cue"`
}

// Reuse the approved plan, never ask downstream models to invent a new arc.
// These goals guide choices and review, but authorize no words or images.
func editorialStoryIntentFor(plan *paragraphVisualPlan) *editorialStoryIntent {
	if plan == nil || len(plan.Beats) == 0 {
		return nil
	}
	first, last := plan.Beats[0], plan.Beats[len(plan.Beats)-1]
	return &editorialStoryIntent{OpeningGoal: first.Goal, OpeningCue: first.FirstCue,
		PayoffGoal: last.Goal, PayoffCue: last.LastCue}
}
