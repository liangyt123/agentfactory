package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestWindowReviewRecallsGapAndLongWord(t *testing.T) {
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 6000}
	seg := func(a, b float64, text string) videoingest.SpeechSegment {
		return videoingest.SpeechSegment{Start: a, End: b, Text: text, Words: []videoingest.SpeechWord{{Start: a, End: b, Text: text, Probability: .9}}}
	}
	base := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 6000, Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{seg(0, .5, "开头"), seg(.5, 1, "重复"), seg(2.5, 4, "结尾"), seg(4, 4.5, "保留")}}
	wins, err := suspiciousASRWindows(base, source)
	if err != nil || len(wins) != 1 || wins[0].First != 0 || wins[0].End != 4 {
		t.Fatal(wins, err)
	}
	alt := []asrHypothesis{{Window: wins[0], Alternative: []videoingest.SpeechSegment{seg(0, .5, "开头"), seg(.5, 1, "重复"), seg(1.2, 1.8, "重复"), seg(2.5, 4, "结尾"), seg(4, 4.5, "保留")}}}
	verdict := []asrWindowVerdict{{Window: 0, Choice: "replace", Reason: "missing repeat hypothesis"}}
	revised, err := applyASRWindowReview(base, source, wins, alt, verdict)
	if err != nil || len(revised.Segments) != 5 || len(base.Segments) != 4 {
		t.Fatal(revised, err)
	}
	alt[0].Alternative[0].Start = -.1
	if _, err := applyASRWindowReview(base, source, wins, alt, verdict); err == nil {
		t.Fatal("out of bounds accepted")
	}
	verdict[0].Choice = "uncertain"
	if _, err := applyASRWindowReview(base, source, wins, alt, verdict); err == nil {
		t.Fatal("uncertain passed")
	}
}
