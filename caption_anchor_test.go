package main

import (
	"errors"
	"github.com/liangyt123/agentfactory/videoingest"
	"testing"
)

func TestCaptionFinancialValuesRemainDistinct(t *testing.T) {
	for _, p := range [][2]string{{"40.17万亿美元", "40.1億7萬億美元"}, {"40.17万亿美元", "4017万亿美元"}, {"2026年二季度", "2026年三季度"}, {"32.4万亿", "32.4亿元"}, {"17.5%", "17.5"}, {"1和23", "12和3"}, {"-30美元", "30美元"}} {
		if amountsAgree(automationText(p[0]), automationText(p[1])) {
			t.Errorf("collapsed material quantity %q %q", p[0], p[1])
		}
	}
	if !amountsAgree("适量回事", "是两回事") {
		t.Fatal("ordinary unquantified expression misclassified as financial amount")
	}
	if automationText("國內新聞") != automationText("国内新闻") {
		t.Fatal("one-to-one orthographic variants not unified")
	}
	if automationText("位积") == automationText("危机") {
		t.Fatal("phonetic equivalence is not verified wording")
	}
}
func anchorWords(text string, start, delta float64) []videoingest.SpeechWord {
	var w []videoingest.SpeechWord
	for _, r := range text {
		w = append(w, videoingest.SpeechWord{Start: start, End: start + delta, Text: string(r), Probability: .95})
		start += delta
	}
	return w
}
func TestCaptionUsesDisputedWordAtCorrectTime(t *testing.T) {
	c := videoingest.EditingCaption{StartFrame: 30, EndFrame: 90}
	seg := func(x string) []videoingest.SpeechSegment {
		return []videoingest.SpeechSegment{{Start: 1, End: 3, Words: anchorWords(x, 1, .15)}}
	}
	raw, selected := "现在由公中持有", "现在由公众持有"
	clock := captionLetters(c, seg(raw))
	check := func(raw, original, selected, focus string, want bool) {
		t.Helper()
		if got := confirmedByCaptionProbe(c, raw, original, selected, asrHypothesis{Alternative: seg(focus)}, clock); got != want {
			t.Errorf("raw=%s original=%s candidate=%s focus=%s: %v", raw, original, selected, focus, got)
		}
	}
	check(raw, raw, selected, "嗯现由公众持有", true) // filler off; subject in the actual disputed time span
	check(raw, selected, selected, "嗯现由公众持有", true)
	check(raw, raw, selected, "嗯现由公中持有", false)
	wrong := seg("嗯现由公众持有")
	for i := range wrong[0].Words {
		wrong[0].Words[i].Start += 1.2
		wrong[0].Words[i].End += 1.2
	}
	if confirmedByCaptionProbe(c, raw, raw, selected, asrHypothesis{Alternative: wrong}, clock) {
		t.Fatal("word heard later authorized this correction")
	}
	check(raw, raw, selected, "嗯现不由公众持有", false)
	check("债务约40.17万亿美元", "债务约40.17万亿美元", "债务约40.17万亿美元", "债务约40.1亿7万亿美元", false)
}
func TestCaptionRetryIsAutomaticButBound(t *testing.T) {
	b, h, r := automaticCaptionFixture(t, "国债由公中持有")
	r.Verdicts[0].After = "国债由公众持有"
	r.Verdicts[0].Status = captionStatusCorrect
	w, err := captionAutomationWindows(b.Plan, h, captionPreflight{}, r)
	if err != nil {
		t.Fatal(err)
	}
	p := automaticFixtureProbe(w[0], videoingest.SpeechWord{Start: 1, End: 1.8, Text: "国债由公中持有"})
	_, err = chooseCaptionEvidence(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p}, nil, videoingest.Speech{})
	var e *automatedCaptionUnresolved
	if !errors.As(err, &e) {
		t.Fatalf("expected typed conflict %v", err)
	}
	inner := captionRecoveryWindows(b.Plan, e)
	if len(inner) != 1 || inner[0] == w[0] {
		t.Fatal("must make a distinct actual audio probe")
	}
	rr := automaticFixtureProbe(inner[0], videoingest.SpeechWord{Start: 1, End: 1.8, Text: r.Verdicts[0].After})
	if _, err = chooseCaptionEvidence(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p}, []asrHypothesis{rr}, videoingest.Speech{}); err != nil {
		t.Fatalf("real retry confirms word: %v", err)
	}
	rr.Window.StartMS++
	if _, err = chooseCaptionEvidence(b.Plan, h, captionPreflight{}, r, []asrHypothesis{p}, []asrHypothesis{rr}, videoingest.Speech{}); err == nil {
		t.Fatal("forged retry window accepted")
	}
}

func TestChangedWordNeedsCredibleInWindowEvidence(t *testing.T) {
	c := videoingest.EditingCaption{StartFrame: 30, EndFrame: 90}
	raw, target := "公中持有", "公众持有"
	seg := func(s string) []videoingest.SpeechSegment {
		return []videoingest.SpeechSegment{{Start: 1, End: 3, Words: anchorWords(s, 1, .2)}}
	}
	base := captionLetters(c, seg(raw))
	probe := seg("公众持有啊")
	probe[0].Words[1].Probability = .01
	if confirmedByCaptionProbe(c, raw, raw, target, asrHypothesis{Alternative: probe}, base) {
		t.Fatal("near-zero disputed word accepted")
	}
	probe[0].Words[1].Probability = .94
	if !confirmedByCaptionProbe(c, raw, raw, target, asrHypothesis{Alternative: probe}, base) {
		t.Fatal("credible changed word at proper time rejected")
	}
}
func TestDropOnlyNewUnheardFillerAfterIndependentCompleteConfirmation(t *testing.T) {
	c := videoingest.EditingCaption{StartFrame: 30, EndFrame: 90}
	p := asrHypothesis{Alternative: []videoingest.SpeechSegment{{Start: 1, End: 3, Words: anchorWords("值得重視", 1, .2)}}}
	if got, ok := focusWithoutAddedFiller(c, "值得重闪", "值得重视啊", "值得重视啊。", p); !ok || got != "值得重视。" {
		t.Fatalf("wrong filler outcome: %q %v", got, ok)
	}
	if _, ok := focusWithoutAddedFiller(c, "值得重闪", "值得重视吗", "值得重视吗？", p); ok {
		t.Fatal("question is not filler")
	}
	if _, ok := focusWithoutAddedFiller(c, "值得重闪啊", "值得重视啊", "值得重视啊", p); ok {
		t.Fatal("cannot trim recorded filler")
	}
}
func TestMoneyCanSurviveAdjacentNoiseOnlyIfEveryEditIsHeard(t *testing.T) {
	c := videoingest.EditingCaption{StartFrame: 30, EndFrame: 160}
	seg := func(s string) []videoingest.SpeechSegment {
		return []videoingest.SpeechSegment{{Start: 1, End: 5, Words: anchorWords(s, 1, .12)}}
	}
	raw, target := "目前40.17万亿美元由公中持有", "目前40.17万亿美元由公众持有"
	clock := captionLetters(c, seg(raw))
	for _, tc := range []struct {
		s  string
		ok bool
	}{{"嗯前40.17万亿美元由公众持有", true}, {"嗯前40.1亿7万亿美元由公众持有", false}, {"嗯前40.17万亿港元由公众持有", false}, {"嗯前40.17万亿美元由公中持有", false}} {
		if got := confirmedByCaptionProbe(c, raw, raw, target, asrHypothesis{Alternative: seg(tc.s)}, clock); got != tc.ok {
			t.Errorf("%s got %v want %v", tc.s, got, tc.ok)
		}
	}
}
