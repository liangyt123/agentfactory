package videoingest

import (
	"encoding/binary"
	"testing"
)

func TestRoughCutFuzzyAndFillerCandidates(t *testing.T) {
	tokens := []CutToken{
		{Index: 0, Segment: 0, StartMS: 100, EndMS: 1800, Text: "今天我们讨论市场价格"},
		{Index: 1, Segment: 1, StartMS: 2100, EndMS: 2400, Text: "嗯"},
		{Index: 2, Segment: 2, StartMS: 3000, EndMS: 4700, Text: "今天我们讨论市场价值"},
		{Index: 3, Segment: 3, StartMS: 5000, EndMS: 6000, Text: "但是"},
	}
	candidates, err := RoughCutCandidates(tokens, nil, DefaultRoughCutPolicy(), 12000)
	if err != nil || len(candidates) != 2 || candidates[0].Kind != "retake" || candidates[1].Kind != "filler" {
		t.Fatalf("unexpected candidates: %+v %v", candidates, err)
	}
	plan := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{DurationMS: 12000}, Tokens: tokens, Candidates: candidates}
	edl, err := BuildRoughCutEDL(plan, []string{candidates[1].ID})
	if err != nil || len(edl.DeletedWords) != 1 || edl.DeletedWords[0] != 1 {
		t.Fatalf("filler approval deleted unrelated content: %+v %v", edl, err)
	}
}

func TestQuietRefinementOnlyShrinks(t *testing.T) {
	pcm := make([]byte, 32000*3)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:i+2], 500)
	}
	for _, ms := range []int{1100, 1890} {
		for i := ms * 32; i < (ms+10)*32; i++ {
			pcm[i] = 0
		}
	}
	cs := []CutCandidate{{Kind: "pause", Range: CutRange{1000, 2000}}}
	refineQuietCandidates(pcm, cs, nil, DefaultRoughCutPolicy())
	if cs[0].Range != (CutRange{1100, 1900}) {
		t.Fatalf("unexpected refined range: %+v", cs[0].Range)
	}
}

func TestOutputSpeechReviewBlocksMissingOrAddedContent(t *testing.T) {
	plan := RoughCutPlan{Tokens: []CutToken{{Text: "今天"}, {Text: "嗯"}, {Text: "讨论市场"}}}
	edl := RoughCutEDL{DeletedWords: []int{1}}
	speech := Speech{Provider: "fixture", Model: "fixture", Segments: []SpeechSegment{{Text: "今天讨论市场。"}}}
	out := compareRetainedSpeech(plan, edl, speech)
	if out.Status != "retained_text_agrees_with_output_asr" || out.FirstDifference != -1 {
		t.Fatal(out)
	}
	speech.Segments[0].Text = "今天讨论"
	out = compareRetainedSpeech(plan, edl, speech)
	if out.Status != "transcript_mismatch" || out.FirstDifference != 4 {
		t.Fatal(out)
	}
	speech.Segments[0].Text = "今天嗯讨论市场"
	if compareRetainedSpeech(plan, edl, speech).Status != "transcript_mismatch" {
		t.Fatal("unexpected retained filler accepted")
	}
}
