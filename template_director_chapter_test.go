package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestDirectorChapterHoldBindsAdjacentCues(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 250, Captions: []videoingest.EditingCaption{{StartFrame: 12, EndFrame: 42}, {StartFrame: 45, EndFrame: 85}, {StartFrame: 90, EndFrame: 126}, {StartFrame: 130, EndFrame: 158}, {StartFrame: 162, EndFrame: 230}}}
	w := []privateCarryWindow{{Family: "table", Start: 20, End: 49, Cue: 0}, {Family: "table", Start: 49, End: 85, Cue: 1}}
	if first, last, end, err := chapterFrameScope(p, w, chapterDirectorChoice{Family: "table", Composition: "exhibit-primary", Qualifiers: []int{2, 3}}); err != nil || first != 0 || last != 1 || end != 158 {
		t.Fatalf("wanted exact two-cue hold, got %d..%d end=%d err=%v", first, last, end, err)
	}
	for _, q := range []chapterDirectorChoice{
		{Family: "table", Composition: "exhibit-primary", Qualifiers: []int{3}},
		{Family: "table", Composition: "small-card", Qualifiers: []int{}},
		{Family: "unapproved", Composition: "exhibit-primary", Qualifiers: []int{}},
		{Family: "table", Composition: "exhibit-primary", Qualifiers: []int{2, 3, 4}},
	} {
		if _, _, _, err := chapterFrameScope(p, w, q); err == nil {
			t.Fatalf("unsafe chapter approved: %+v", q)
		}
	}
	w = append(w, privateCarryWindow{Family: "unrelated", Start: 120, End: 150, Cue: 2})
	if _, _, _, err := chapterFrameScope(p, w, chapterDirectorChoice{Family: "table", Composition: "exhibit-primary", Qualifiers: []int{2}}); err == nil {
		t.Fatal("chapter swallowed another approved visual")
	}
}
