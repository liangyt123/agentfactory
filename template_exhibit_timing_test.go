package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestMeasuredExhibitEndMustBeSameParagraphAndApproved(t *testing.T) {
	caps := []videoingest.EditingCaption{{Text: "库容先提升", StartFrame: 0, EndFrame: 50}, {Text: "继续说同一组容量", StartFrame: 50, EndFrame: 120}, {Text: "现在转向另一件事", StartFrame: 120, EndFrame: 200}}
	p := videoingest.EditingPlan{Frames: 200, Captions: caps, Assets: []fineassets.Placement{{Query: fineassets.Query{Start: 0, End: 50, Text: caps[0].Text}, SHA: strings.Repeat("a", 64)}}}
	rule := &templaterules.ExhibitTiming{Evidence: templaterules.Ref{SHA256: strings.Repeat("a", 64), Size: 128, MediaType: "application/json"}, Dwell: 91, Enter: 4, Stable: 182, Dissolve: 17}
	through := 1
	b := paragraphVisualBeat{FirstCue: 0, LastCue: 1, Visual: "required_images", ImageSlots: []paragraphImageSlot{{Cue: 0, HoldThrough: &through, MinHold: 32, Presentation: exhibitDissolve}}}
	recipe := paragraphVisualPlan{Beats: []paragraphVisualBeat{b}}
	got, err := compileEditorialWindows(recipe, p, nil, map[int]int64{1: 26}, exhibitScope{rule: rule, holds: map[int]int{1: 1}})
	if err != nil || len(got) != 1 || got[0].Start != 26 || got[0].End != 120 || got[0].Timing.Enter != 4 || got[0].Timing.Exit != 17 {
		t.Fatalf("approved same-topic exhibit did not fit: %+v %v", got, err)
	}
	for _, bad := range []exhibitScope{{rule: rule}, {rule: rule, holds: map[int]int{1: 2}}, {holds: map[int]int{1: 1}}} {
		if _, err := compileEditorialWindows(recipe, p, nil, map[int]int64{1: 26}, bad); err == nil {
			t.Fatal("absent approval or measurement allowed an exhibit")
		}
	}
	through = 2
	if _, err := compileEditorialWindows(recipe, p, nil, map[int]int64{1: 26}, exhibitScope{rule: rule, holds: map[int]int{1: 2}}); err == nil {
		t.Fatal("matching approval alone crossed the declared topic boundary")
	}
}
