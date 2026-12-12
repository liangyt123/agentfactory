package main

import (
	"reflect"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestCaptionHypothesesPreserveSourceWordIdentity(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 30, Text: "闪迪"}, {StartFrame: 30, EndFrame: 60, Text: "台积"}, {StartFrame: 60, EndFrame: 90, Text: "正确"}}
	words := []videoingest.CutToken{{StartMS: 100, EndMS: 500, Text: "闪迪"}, {StartMS: 900, EndMS: 1400, Text: "抬起"}, {StartMS: 2100, EndMS: 2500, Text: "正确"}}
	got, unassigned, err := alignCaptionHypotheses(cues, words, []int{4, 7, 11})
	if err != nil || len(got) != 3 || len(unassigned) != 0 || got[0].Classification != "asr_agrees_not_audio_verified" || got[1].Classification != "asr_disagrees" || !got[1].CrossesEdge || got[2].Classification != "asr_agrees_not_audio_verified" || !reflect.DeepEqual(got[1].SourceWords, []int{7}) || got[1].Original != "抬起" {
		t.Fatal(got, err)
	}
}
