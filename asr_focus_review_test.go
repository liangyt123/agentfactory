package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestFocusFusesMeasuredRetakeAndPreservesSurroundings(t *testing.T) {
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 8000}
	word := func(a, b float64, text string) videoingest.SpeechWord {
		return videoingest.SpeechWord{Start: a, End: b, Text: text, Probability: .9}
	}
	seg := func(ws ...videoingest.SpeechWord) videoingest.SpeechSegment {
		var text strings.Builder
		for _, w := range ws {
			text.WriteString(w.Text)
		}
		return videoingest.SpeechSegment{Start: ws[0].Start, End: ws[len(ws)-1].End, Text: text.String(), Words: ws}
	}
	base := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 8000, Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{seg(word(0, .5, "前文"), word(2, 3.8, "公司"), word(4, 4.3, "产能"), word(4.3, 4.6, "增长"))}}
	w := asrWindow{First: 0, End: 1, StartMS: 0, EndMS: 4600}
	windows, err := focusASRWindows(base, w)
	if err != nil || len(windows) != 4 {
		t.Fatal(windows, err)
	}
	probes := []asrHypothesis{}
	for _, window := range windows {
		probes = append(probes, asrHypothesis{Window: window})
	}
	probes[0].Alternative = []videoingest.SpeechSegment{seg(word(2, 2.3, "公"), word(2.3, 2.5, "司"))}
	probes[1].Alternative = []videoingest.SpeechSegment{seg(word(3.2, 3.5, "公"), word(3.5, 3.8, "司"))}
	d := asrFocusDecision{Status: "resolved", Reason: "two measured takes", Patches: []asrFocusPatch{{First: 1, End: 2, Parts: []asrFocusSpan{{Probe: 0, First: 0, End: 2}, {Probe: 1, First: 0, End: 2}}}}}
	got, err := fuseASRFocus(base, source, w, probes, d)
	if err != nil {
		t.Fatal(err)
	}
	want := append(append(append([]videoingest.SpeechWord{}, base.Segments[0].Words[:1]...), probes[0].Alternative[0].Words...), probes[1].Alternative[0].Words...)
	want = append(want, base.Segments[0].Words[2:]...)
	if !reflect.DeepEqual(speechWords(got), want) {
		t.Fatal(got)
	}
	d.Patches[0].Parts[1].Probe = 0
	if _, err := fuseASRFocus(base, source, w, probes, d); err == nil {
		t.Fatal("duplicate overlapping speech accepted")
	}
	d.Patches[0].Parts[1].Probe = 1
	probes[1].Alternative[0].Words[0].Start = 1
	if _, err := fuseASRFocus(base, source, w, probes, d); err == nil {
		t.Fatal("word outside measured probe accepted")
	}
	d.Status = "uncertain"
	if _, err := fuseASRFocus(base, source, w, probes, d); err == nil {
		t.Fatal("uncertain fusion accepted")
	}
}
