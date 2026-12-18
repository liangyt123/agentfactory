package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func automaticCaptionFixture(t *testing.T, text string) (hfPlanRecord, captionHypotheses, captionResolution) {
	t.Helper()
	s := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 3000}
	sp := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: s.SHA256, DurationMS: 3000, Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{{Start: 1, End: 2, Text: text, Words: []videoingest.SpeechWord{{Start: 1, End: 2, Text: text, Probability: 1}}}}}
	p, err := videoingest.BuildEditingPlan(s, sp, 90, "", "full")
	if err != nil || len(p.Captions) != 1 {
		t.Fatalf("caption fixture: %v %v", p.Captions, err)
	}
	raw := p.Captions[0].Text
	return hfPlanRecord{SchemaVersion: "agentfactory.hyperframes-plan/v1", Plan: p}, captionHypotheses{Items: []captionHypothesis{{Cue: 0, Actual: raw, Original: raw, SourceWords: []int{0}}}},
		captionResolution{Verdicts: []captionVerdict{{Cue: 0, Before: raw, After: raw, Status: captionStatusRetain, Reason: "fixture text"}}}
}

func automaticFixtureProbe(w asrWindow, words ...videoingest.SpeechWord) asrHypothesis {
	return asrHypothesis{Window: w, Alternative: []videoingest.SpeechSegment{{Start: float64(w.StartMS) / 1000, End: float64(w.EndMS) / 1000, Words: words}}}
}

func TestAutomaticCaptionUsesAlignedClockAndDoesNotNeedListening(t *testing.T) {
	b, h, r := automaticCaptionFixture(t, "中芯国际营收30亿美元")
	v, err := chooseAutomatedCaptions(b.Plan, h, captionPreflight{}, r, nil)
	if err != nil || len(v) != 1 || v[0].Status != "retain" || v[0].After != "中芯国际营收30亿美元" {
		t.Fatalf("aligned positive: %v %v", v, err)
	}
}

func TestAutomaticCaptionRejectsWrongNumberUnitPolarityAndEntity(t *testing.T) {
	for _, tc := range []struct{ after, why string }{
		{"中芯国际营收300亿美元", "numeric_value_changed"},
		{"中芯国际营收30亿元", "unit_polarity_metric_or_entity_conflict"},
		{"中芯国际营收不是30亿美元", "unit_polarity_metric_or_entity_conflict"},
		{"闪迪集团营收30亿美元", "focused_asr_did_not_confirm_selected_text"},
	} {
		t.Run(tc.after, func(t *testing.T) {
			b, h, r := automaticCaptionFixture(t, "中芯国际营收30亿美元")
			r.Verdicts[0].After, r.Verdicts[0].Status = tc.after, captionStatusCorrect
			w, err := captionAutomationWindows(b.Plan, h, captionPreflight{}, r)
			if err != nil || len(w) != 1 {
				t.Fatalf("suspect wording wasn't sent to focused ASR: %v %v", w, err)
			}
			p := automaticFixtureProbe(w[0], videoingest.SpeechWord{Start: 1, End: 1.9, Text: r.Verdicts[0].Before},
				videoingest.SpeechWord{Start: 2.3, End: 2.7, Text: tc.after})
			_, err = chooseAutomatedCaptions(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p})
			var conflict *automatedCaptionUnresolved
			if !errors.As(err, &conflict) || len(conflict.Conflicts) != 1 || conflict.Conflicts[0] != (automatedCaptionConflict{0, tc.why}) {
				t.Fatalf("bad outcome: %v", err)
			}
		})
	}
}

func TestAutomaticCaptionFocusIsBoundToCueClock(t *testing.T) {
	b, h, r := automaticCaptionFixture(t, "数据中芯采用固态硬盘")
	r.Verdicts[0].After, r.Verdicts[0].Status = "数据中心采用固态硬盘", captionStatusCorrect
	w, err := captionAutomationWindows(b.Plan, h, captionPreflight{}, r)
	if err != nil || len(w) != 1 {
		t.Fatalf("missing focus %v %v", w, err)
	}
	p := automaticFixtureProbe(w[0], videoingest.SpeechWord{Start: 1, End: 1.9, Text: r.Verdicts[0].After})
	v, err := chooseAutomatedCaptions(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p})
	if err != nil || len(v) != 1 || v[0].After != r.Verdicts[0].After {
		t.Fatalf("positive focus %v %v", v, err)
	}
	digest1, _ := captionBaseDigest(b)
	b.Plan.Captions[0].StartFrame += 3
	digest2, _ := captionBaseDigest(b)
	if digest1 == digest2 {
		t.Fatal("caption clock drift had no effect on immutable receipt base")
	}
	if _, err := chooseAutomatedCaptions(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p}); err == nil {
		t.Fatal("accepted focused evidence for a moved cue")
	}
}

func TestAutomaticCaptionCanClarifyMissingButNotReplaceKnownPeriod(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		pass bool
	}{
		{"还比提升了17.5%", true},
		{"同比提升了17.5%", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			b, h, r := automaticCaptionFixture(t, tc.raw)
			r.Verdicts[0].After, r.Verdicts[0].Status = "环比提升了17.5%", captionStatusCorrect
			w, err := captionAutomationWindows(b.Plan, h, captionPreflight{}, r)
			if err != nil || len(w) != 1 {
				t.Fatalf("period change must use focused ASR: %v %v", w, err)
			}
			p := automaticFixtureProbe(w[0], videoingest.SpeechWord{Start: 1, End: 1.9, Text: "环比提升了17.5%"})
			v, err := chooseAutomatedCaptions(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p})
			if tc.pass && (err != nil || len(v) != 1 || v[0].After != r.Verdicts[0].After) {
				t.Fatalf("exact cue recognition should clarify unspecified period: %v %v", v, err)
			}
			if !tc.pass && err == nil {
				t.Fatal("new recognition must not silently replace an already recognized comparison period")
			}
		})
	}
}
