package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestDirectorBriefRejectsActuallyRushedThirdDiagram(t *testing.T) {
	cues := []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 75, Text: "产生大量数据"},
		{StartFrame: 75, EndFrame: 135, Text: "不是普通硬盘"},
		{StartFrame: 135, EndFrame: 180, Text: "而是高端闪存"},
	}
	b := paragraphVisualBeat{FirstCue: 0, LastCue: 2, Visual: "required_progression", RevealCues: []int{0, 1, 2},
		Audience: &paragraphAudience{Before: "观众还不知道关系", Insight: "新需求不是普通硬盘", Keep: "沿原图捎到最后一句",
			Moments: []audienceMoment{{Cue: 0, Anchor: "数据", Treatment: "diagram", Readable: "大量数据"}, {Cue: 1, Anchor: "不是", Treatment: "diagram", Readable: "普通硬盘"}, {Cue: 2, Anchor: "高端闪存", Treatment: "diagram", Readable: "高端闪存"}}}}
	if err := validateParagraphAudience(true, b, cues); err != nil {
		t.Fatal("caption duration alone can look sufficient:", err)
	}
	windows := []privateCarryWindow{
		{Cue: 0, Start: 15, End: 90, Timing: &videoingest.PrivateExhibitTiming{Enter: 4}},
		{Cue: 1, Start: 90, End: 156, BaseEnd: 135},
		{Cue: 2, Start: 156, End: 180},
	}
	p := &paragraphVisualPlan{Beats: []paragraphVisualBeat{b}}
	if err := validateRenderedBriefWindows(p, cues, windows); err == nil || !strings.Contains(err.Error(), "24 frames") {
		t.Fatalf("the actual 24-frame reveal needs a new edit: %v", err)
	}
	b.RevealCues = []int{0, 1}
	b.Audience.Moments[2].Treatment, b.Audience.Moments[2].Readable = "caption_tail", ""
	windows = windows[:2]
	windows[1].End = 180
	windows[1].CaptionTail = &documentaryField{Cue: 2, Excerpt: "高端闪存"}
	b.MinHold, b.Family = 42, "test-family"
	for i := range windows {
		windows[i].Family = b.Family
	}
	p.Beats[0] = b
	if err := validateParagraphAudience(true, b, cues); err != nil {
		t.Fatal(err)
	}
	if err := checkRequiredParagraphWindows(p, cues, windows); err != nil {
		t.Fatal(err)
	}
	if err := validateRenderedBriefWindows(p, cues, windows); err != nil {
		t.Fatal(err)
	}
	windows[1].CaptionTail.Excerpt = "另一个名词"
	if err := checkRequiredParagraphWindows(p, cues, windows); err == nil {
		t.Fatal("unrelated phrase cannot authorize duration")
	}
}

func TestDirectorBriefCountsOnlyStableFramesAndLockedReadingText(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "这是未来目标"}}
	m := audienceMoment{Cue: 0, Anchor: "未来", Treatment: "evidence", Readable: "约 80%"}
	plan := &paragraphVisualPlan{EvidenceStudy: &artifact.Ref{}, Beats: []paragraphVisualBeat{{Audience: &paragraphAudience{Moments: []audienceMoment{m}}}}}
	w := privateCarryWindow{Cue: 0, Start: 12, End: 60, Timing: &videoingest.PrivateExhibitTiming{Enter: 4, Exit: 13},
		SourceEvidence: &videoingest.SourceEvidenceScene{Job: videoingest.EvidenceForward, Value: "约 80%"}}
	if err := validateRenderedBriefWindows(plan, cues, []privateCarryWindow{w}); err == nil || !strings.Contains(err.Error(), "31 frames") {
		t.Fatalf("entry and exit cannot count as reading: %v", err)
	}
	w.Timing.Exit = 12
	if err := validateRenderedBriefWindows(plan, cues, []privateCarryWindow{w}); err != nil {
		t.Fatal(err)
	}
	w.SourceEvidence.Value = "约 90%"
	if err := validateRenderedBriefWindows(plan, cues, []privateCarryWindow{w}); err == nil || !strings.Contains(err.Error(), "locked evidence") {
		t.Fatalf("unbound reading requirement unexpectedly passes: %v", err)
	}
	if err := validateParagraphAudience(true, paragraphVisualBeat{}, cues); err == nil {
		t.Fatal("legacy paragraph without deliberate audience plan unexpectedly passes")
	}
}
