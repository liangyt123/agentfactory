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

func TestTemplateSlotsUseLocalCadenceAndKeepCaptionBoundaries(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 450, Captions: []videoingest.EditingCaption{{StartFrame: 80, EndFrame: 110, Text: "a"}}}
	slots := templateSlotsWithCadence(p, 150, []int64{90, 90, 210, 210})
	if slots[0].EndFrame != 110 || slots[1].EndFrame != 200 || slots[2].EndFrame != 290 || slots[3].EndFrame != 450 {
		t.Fatalf("expected measured local cadence, got %#v", slots)
	}
	if slots[0].EndFrame < 110 {
		t.Fatalf("caption boundary was not preserved: %#v", slots[0])
	}
}

func TestSmoothShotCadenceBoundsAndRemovesIsolatedSpikes(t *testing.T) {
	got := smoothShotCadence([]int64{90, 96, 900, 102, 108, 2})
	want := []int64{96, 96, 102, 108, 102, 108}
	if len(got) != len(want) {
		t.Fatalf("cadence length %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cadence[%d]=%d, want %d (%v)", i, got[i], want[i], got)
		}
	}
}

func TestTemplateSlotsFallBackWithoutCadenceEvidence(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 500}
	want := templateSlots(p, 120)
	got := templateSlotsWithCadence(p, 120, nil)
	if len(got) != len(want) {
		t.Fatal("fallback slot count changed")
	}
	for i := range want {
		if got[i].StartFrame != want[i].StartFrame || got[i].EndFrame != want[i].EndFrame {
			t.Fatalf("fallback differs at %d: %#v vs %#v", i, got[i], want[i])
		}
	}
}
