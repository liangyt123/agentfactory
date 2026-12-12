package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestCaptionVerdictBindsOriginalText(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "陕迪"}}
	items := []captionVerdict{{Cue: 4, Before: "陕迪", After: "闪迪", Status: "correct", Reason: "homophone"}}
	if err := validateCaptionVerdicts(cues, 4, items); err != nil {
		t.Fatal(err)
	}
	items[0].Before = "other"
	if validateCaptionVerdicts(cues, 4, items) == nil {
		t.Fatal("unbound correction accepted")
	}
}
