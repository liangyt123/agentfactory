package main

import (
	"github.com/liangyt123/agentfactory/videoingest"
	"testing"
)

func TestChapterDisplaySplitKeepsApprovedCueClock(t *testing.T) {
	left, right := "This long approved ", "caption remains unchanged."
	q := videoingest.EditingCaption{StartFrame: 10, EndFrame: 100, Text: left + right}
	target := narrativeTarget{ClockBasis: "reviewed-caption-clock", Cues: []videoingest.EditingCaption{q}, Words: []narrativeWord{{At: 10, Text: q.Text}}}
	a := chapterDisplayApproval{Cue: narrativePresentationCue{Cue: 0, Quote: q.Text}, Parts: []videoingest.EditingCaption{{StartFrame: 10, EndFrame: 65, Text: left}, {StartFrame: 68, EndFrame: 100, Text: right}}}
	if c, err := chapterDisplayCaptions(target, []chapterDisplayApproval{a}); err != nil || len(c) != 2 || target.Cues[0] != q {
		t.Fatalf("display split changes semantics or fails: %v", err)
	}
	a.Parts[1].Text = "Substitute"
	if _, err := chapterDisplayCaptions(target, []chapterDisplayApproval{a}); err == nil {
		t.Fatal("accepted fake display text")
	}
	a.Parts[1].Text = right
	a.Parts[0].StartFrame = 11
	if _, err := chapterDisplayCaptions(target, []chapterDisplayApproval{a}); err == nil {
		t.Fatal("accepted changed clock")
	}
}
