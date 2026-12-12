package videoingest

import "testing"

func TestAlignmentReviewMeasuresIndependentWordAnchors(t *testing.T) {
	source := Source{SHA256: "source", DurationMS: 4000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: "source", DurationMS: 4000, Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 0, End: 3, Text: "one two three", Words: []SpeechWord{
			{Start: 0, End: 0.5, Text: "one", Probability: 0.9},
			{Start: 1, End: 1.5, Text: "two", Probability: 0.9},
			{Start: 2, End: 2.5, Text: "three", Probability: 0.9},
		}}}}
	ref := AlignmentReference{SourceSHA256: "source", Reviewer: "fixture", Method: "independent waveform marks", Anchors: []AlignmentAnchor{
		{Segment: 0, Word: 0, Text: "one", StartMS: 0, EndMS: 520},
		{Segment: 0, Word: 1, Text: "two", StartMS: 1020, EndMS: 1500},
		{Segment: 0, Word: 2, Text: "three", StartMS: 2000, EndMS: 2500},
	}}
	out, err := ReviewAlignment(source, speech, ref, 100)
	if err != nil || out.Status != "supplied_anchors_within_tolerance" || out.MaxErrorMS != 20 {
		t.Fatalf("unexpected alignment review: %+v %v", out, err)
	}
	ref.Anchors[2].StartMS = 2200
	out, err = ReviewAlignment(source, speech, ref, 100)
	if err != nil || out.Status != "anchor_mismatch" || len(out.Failed) != 1 {
		t.Fatalf("timing drift not detected: %+v %v", out, err)
	}
	ref.Anchors[2] = ref.Anchors[0]
	if _, err := ReviewAlignment(source, speech, ref, 100); err == nil {
		t.Fatal("duplicate anchor accepted")
	}
}
