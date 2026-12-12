package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestTemplateSlotsCoverTimeline(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 505, Captions: []videoingest.EditingCaption{{StartFrame: 140, EndFrame: 210, Text: "a"}}}
	slots := templateSlots(p, 150)
	var end int64
	for _, slot := range slots {
		if slot.StartFrame != end || slot.EndFrame <= end {
			t.Fatal("gap or invalid slot", slots)
		}
		end = slot.EndFrame
	}
	if end != p.Frames || slots[0].EndFrame != 210 {
		t.Fatal("coverage or caption boundary mismatch", slots)
	}
}
