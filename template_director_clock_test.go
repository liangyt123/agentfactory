package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestDirectorRejectsUnsupportedOrMisTimedLabels(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 180, SourceSHA256: strings.Repeat("e", 64), SourceDurationMS: 6000, Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 90, Text: "先解释来源"}, {StartFrame: 90, EndFrame: 180, Text: "稍后确认上涨超过17%"}}}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: p.SourceSHA256, DurationMS: 6000, Provider: "test", Model: "test", Language: "zh", Segments: []videoingest.SpeechSegment{{Start: 3, End: 6, Text: p.Captions[1].Text, Words: []videoingest.SpeechWord{{Start: 3, End: 3.4, Text: "稍后确认"}, {Start: 3.4, End: 4, Text: "上涨"}, {Start: 4, End: 4.6, Text: "超过"}, {Start: 4.59, End: 5.2, Text: "17%"}}}}}
	clock, err := newDirectorClock(p, speech)
	if err != nil {
		t.Fatal(err)
	}
	s := videoingest.Scene{StartFrame: 90, EndFrame: 180, Layers: []videoingest.SceneLayer{{Text: "超过17%", Delay: 48}}}
	if err := clock.check(s); err != nil {
		t.Fatal("exact number onset should pass", err)
	}
	for _, variant := range []struct {
		text  string
		start int
	}{{"超过17%", 47}, {"超过17%", 55}, {"17%", 48}, {"超过19%", 48}, {"来源", 48}} {
		s.Layers[0].Text = variant.text
		s.Layers[0].Delay = variant.start
		if clock.check(s) == nil {
			t.Fatalf("unsafe label accepted %v", variant)
		}
	}
	s.Layers = nil
	if err := clock.check(s); err != nil {
		t.Fatal("presenter fallback rejected", err)
	}
	speech.SourceSHA256 = strings.Repeat("f", 64)
	if _, err := newDirectorClock(p, speech); err == nil {
		t.Fatal("wrong source ledger accepted")
	}
}
